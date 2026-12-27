package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// What a run does with notes: it starts with some, searches for more, proposes one and says which helped.

// How a run came to a note.
const (
	givenAtStart  = "start"
	givenByRecall = "recall"
)

// dreamAuthor is the author of what the nightly tidying proposes.
const dreamAuthor = "dream"

// SetMemories gives runs notes. Without it no run gets any.
func (s *RunService) SetMemories(store memoryStore) { s.memories = store }

// startMemories is the block of notes the run starts with, "" for none. The notes are recorded before the run gets
// them, and a start tried again uses those of the first try. A failure leaves the notes out: a run works without them.
func (s *RunService) startMemories(ctx context.Context, at AgentType, run Run, access *EffectiveAccess) string {
	if s.memories == nil {
		return ""
	}
	block, err := s.pickMemories(ctx, at, run, access)
	if err != nil {
		s.logger.Warn(ctx, "the run starts without memories",
			logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "error", Value: err.Error()})
		return ""
	}
	return block
}

func (s *RunService) pickMemories(ctx context.Context, at AgentType, run Run, access *EffectiveAccess) (string, error) {
	before, err := s.memories.GivenMemories(ctx, run.ID)
	if err != nil {
		return "", err
	}
	if len(before) > 0 {
		var notes []Memory
		for _, g := range before {
			if g.Given == givenAtStart {
				notes = append(notes, Memory{ID: g.ID, MemoryOwner: g.MemoryOwner, MemoryBody: g.MemoryBody, Version: g.Version})
			}
		}
		return renderMemories(notes, 0), nil
	}
	usable, err := s.memories.UsableMemories(ctx, at.TenantID, at.ID, s.memoryRepositories(ctx, at, run, access))
	if err != nil {
		return "", err
	}
	chosen, left := chooseMemories(usable)
	if len(chosen) == 0 {
		return "", nil
	}
	if err = s.memories.GiveMemories(ctx, run.ID, givenAtStart, chosen); err != nil {
		return "", err
	}
	return renderMemories(chosen, left), nil
}

// memoryRepositories are the repositories whose notes the run may have, host/owner/name: those it knows from its start
// and whose contents its agent may read through a connection. A delegated run gets none, since nothing here checks what
// the person it works for may read.
func (s *RunService) memoryRepositories(ctx context.Context, at AgentType, run Run, access *EffectiveAccess) []string {
	if s.repositories == nil || at.IsDelegated() {
		return nil
	}
	refs := s.knownRepositories(ctx, run)
	if len(refs) == 0 {
		return nil
	}
	s.setIntegrations(ctx, at.TenantID, access, refs)
	var out []string
	for _, r := range refs {
		if r.Integration != "" {
			out = append(out, s.repositories.host+"/"+r.Owner+"/"+r.Repo)
		}
	}
	return out
}

// callingRun loads the run of an agent's callback with its agent and the repositories whose notes it may have now.
func (s *RunService) callingRun(ctx context.Context, runID string) (*Run, *AgentType, []string, error) {
	if s.memories == nil {
		return nil, nil, nil, ErrNotFound
	}
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return nil, nil, nil, err
	}
	at, err := s.atRepo.GetAgentType(ctx, run.AgentTypeID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("get agent type: %w", err)
	}
	return run, at, s.memoryRepositories(ctx, *at, *run, s.briefAccess(ctx, *at, run.ID)), nil
}

// RecalledMemory is a note as a run finds it.
type RecalledMemory struct {
	ID         string   `json:"id"`
	Text       string   `json:"text"`
	Reason     string   `json:"reason,omitempty"`
	Sources    []string `json:"sources,omitempty"`
	Repository string   `json:"repository,omitempty"`
}

// Recall searches the notes in use that the run may have, and records those it gets. The caller is authorized by the
// handler.
func (s *RunService) Recall(ctx context.Context, runID, query string) ([]RecalledMemory, error) {
	run, at, repositories, err := s.callingRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	usable, err := s.memories.UsableMemories(ctx, run.TenantID, at.ID, repositories)
	if err != nil {
		return nil, err
	}
	found := searchMemories(usable, query)
	out := []RecalledMemory{}
	if len(found) == 0 {
		return out, nil
	}
	if err = s.memories.GiveMemories(ctx, run.ID, givenByRecall, found); err != nil {
		return nil, err
	}
	for _, m := range found {
		out = append(out, RecalledMemory{ID: m.ID, Text: m.Text, Reason: m.Reason, Sources: m.Sources, Repository: m.Repository})
	}
	return out, nil
}

// MemoryProposal is what a run proposes. Repository is empty for a note about the agent's own work.
type MemoryProposal struct {
	MemoryBody
	Repository string `json:"repository"`
}

// What became of a proposal.
const (
	proposalWaiting = "proposed"
	proposalKnown   = "known"
)

var (
	errProposalDelegated  = errors.New("this agent works with a person's access, so only a person writes its memories")
	errProposalRepository = errors.New("this run did not start with that repository, or its agent cannot read it through a connection")
	errProposalReason     = errors.New("say in reason how you found this out")
	// errTrialMemories is returned to the run of a comparison. Its agent is in no list, so nobody would see what it says.
	errTrialMemories = errors.New("nothing about memories is kept from this run, so go on without it")
)

// Remember stores what a run proposes, for a person to accept. The owner, the run and the trust come from the run and
// never from the agent.
func (s *RunService) Remember(ctx context.Context, runID string, p MemoryProposal) (string, error) {
	run, at, repositories, err := s.callingRun(ctx, runID)
	if err != nil {
		return "", err
	}
	switch {
	case at.TrialOf != "":
		return "", errTrialMemories
	case at.IsDelegated():
		return "", errProposalDelegated
	}
	owner, err := s.proposalOwner(at.ID, p.Repository, repositories)
	if err != nil {
		return "", err
	}
	body, err := p.clean()
	if err != nil {
		return "", err
	}
	if body.Reason == "" {
		return "", errProposalReason
	}
	trust, err := s.trustOf(ctx, *run)
	if err != nil {
		return "", err
	}
	end, err := memoryEnd(time.Now(), 0)
	if err != nil {
		return "", err
	}
	_, created, err := s.memories.CreateMemory(ctx, Memory{ID: newMemoryID(), TenantID: run.TenantID, MemoryOwner: owner, MemoryBody: body,
		State: MemoryProposed, Trust: trust, RunID: run.ID, Author: token.AgentPrincipalID(run.TenantID, at.Slug), ExpiresAt: end})
	switch {
	case err != nil:
		return "", err
	case created:
		return proposalWaiting, nil
	}
	return proposalKnown, nil
}

// proposalOwner is the agent, or one of the repositories whose notes the run may have.
func (s *RunService) proposalOwner(agentTypeID, repository string, repositories []string) (MemoryOwner, error) {
	if repository == "" {
		return MemoryOwner{AgentTypeID: agentTypeID}, nil
	}
	host := gitHubHost("")
	if s.repositories != nil {
		host = s.repositories.host
	}
	o, err := cleanOwner(MemoryOwner{Repository: repository}, host)
	if err == nil {
		err = o.reachesRuns(host)
	}
	if err == nil && !slices.Contains(repositories, o.Repository) {
		err = errProposalRepository
	}
	return o, err
}

// trustOf is how far the cause of a run is known. A run that another agent handed on takes the trust of the latest run
// before it that none did. Who caused a run says nothing about what the run read.
func (s *RunService) trustOf(ctx context.Context, run Run) (MemoryTrust, error) {
	if run.StartedBy.handedOver() {
		if run.LinkChainID == "" {
			return TrustOutside, nil
		}
		before, found, err := s.memories.CauseBefore(ctx, run)
		if err != nil || !found {
			return TrustOutside, err
		}
		run = before
	}
	switch by := run.StartedBy; {
	case by == nil:
		// An agent that starts a run through the management tools passes on what it read.
		if strings.HasPrefix(run.CreatedBy, "agent:") || run.CreatedBy == "" {
			return TrustOutside, nil
		}
		return TrustAgent, nil
	case by.Sender != nil && by.Sender.Match != senderMatchNone:
		return TrustAgent, nil
	case by.Sender == nil && by.TriggerKind == triggerKindSchedule:
		return TrustAgent, nil
	}
	return TrustOutside, nil
}

// triggerKindSchedule is the kind of a trigger that runs at set times.
const triggerKindSchedule = "scheduled"

// MemoryFeedbackBody is what a run says about a note.
type MemoryFeedbackBody struct {
	Memory   string         `json:"memory"`
	Feedback MemoryFeedback `json:"feedback"`
	Reason   string         `json:"reason"`
}

// MemoryFeedback records what a run says about a note it got.
func (s *RunService) MemoryFeedback(ctx context.Context, runID string, f MemoryFeedbackBody) error {
	if s.memories == nil {
		return ErrNotFound
	}
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	f.Reason = strings.TrimSpace(f.Reason)
	switch {
	case f.Feedback != FeedbackHelped && f.Feedback != FeedbackWrong:
		return fmt.Errorf("%w: feedback must be helped or wrong", ErrInvalidMemory)
	case f.Feedback == FeedbackWrong && f.Reason == "":
		return fmt.Errorf("%w: say in reason what you found instead", ErrInvalidMemory)
	}
	body, err := MemoryBody{Text: "-", Reason: f.Reason}.clean()
	if err != nil {
		return err
	}
	trust, err := s.trustOf(ctx, *run)
	if err != nil {
		return err
	}
	return s.memories.PutFeedback(ctx, runID, strings.Trim(strings.TrimSpace(f.Memory), "[]"), f.Feedback, body.Reason, trust == TrustOutside)
}

// RunMemoryList is the answer of the notes of one run.
type RunMemoryList struct {
	Memories []GivenMemory `json:"memories"`
	// Proposal is the note the run proposed, nil when it did not.
	Proposal *Memory `json:"proposal"`
}

// RunMemories returns the notes a run got and the one it proposed. The notes of an agent need the right to read it, and
// those of repositories the scope for them, so a reader of the run alone sees neither.
func (s *RunService) RunMemories(ctx context.Context, runID string) (*RunMemoryList, error) {
	run, at, err := s.loadRunForAction(ctx, runID, "read")
	if err != nil {
		return nil, err
	}
	out := &RunMemoryList{Memories: []GivenMemory{}}
	if s.memories == nil {
		return out, nil
	}
	ownNotes, err := allowed(s.authz.checkAgentType(ctx, *at))
	if err != nil {
		return nil, err
	}
	repositoryNotes, err := allowed(s.authz.checkMemories(ctx, false))
	if err != nil {
		return nil, err
	}
	sees := func(o MemoryOwner) bool {
		return o.AgentTypeID != "" && ownNotes || o.Repository != "" && repositoryNotes
	}
	given, err := s.memories.GivenMemories(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	for _, g := range given {
		if sees(g.MemoryOwner) {
			out.Memories = append(out.Memories, g)
		}
	}
	proposal, err := s.memories.ProposalOf(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	if proposal != nil && sees(proposal.owner()) {
		proposal.Author, proposal.DecidedBy, proposal.Wrongs = at.Name, "", []string{}
		out.Proposal = proposal
	}
	return out, nil
}

// allowed turns a refusal into false.
func allowed(err error) (bool, error) {
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}
