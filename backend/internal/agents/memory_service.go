package agents

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// memoryStore is the storage of notes. *PostgresRepository implements it.
type memoryStore interface {
	ListedMemories(ctx context.Context, tenantID string, o MemoryOwner) ([]Memory, error)
	WaitingProposals(ctx context.Context, tenantID string) ([]WaitingOwner, []AgentType, error)
	Memory(ctx context.Context, tenantID, id string) (*Memory, error)
	MemoryRepositories(ctx context.Context, tenantID string) ([]MemoryRepository, error)
	CreateMemory(ctx context.Context, m Memory) (saved *Memory, created bool, err error)
	ChangeMemory(ctx context.Context, tenantID, id string, version int, by string, change func(*Memory) error) (*Memory, error)

	UsableMemories(ctx context.Context, tenantID, agentTypeID string, repositories []string) ([]Memory, error)
	GiveMemories(ctx context.Context, runID, given string, notes []Memory) error
	GivenMemories(ctx context.Context, runID string) ([]GivenMemory, error)
	PutFeedback(ctx context.Context, runID, memoryID string, f MemoryFeedback, reason string, outside bool) error
	ProposalOf(ctx context.Context, runID string) (*Memory, error)
	CauseBefore(ctx context.Context, run Run) (cause Run, found bool, err error)
	OutsiderJoined(ctx context.Context, cause, run Run) (bool, error)
}

// MemoryRepository is a repository with notes.
type MemoryRepository struct {
	Repository string `json:"repository"`
	Active     int    `json:"active"`
	Waiting    int    `json:"waiting"`
}

// WaitingOwner is an agent or a repository with proposals that wait for a person.
type WaitingOwner struct {
	MemoryOwner
	// AgentSlug and AgentName are empty for a repository.
	AgentSlug string `json:"agent_slug,omitempty"`
	AgentName string `json:"agent_name,omitempty"`
	Waiting   int    `json:"waiting"`
	// OldestAt is when the one that waits longest was proposed.
	OldestAt time.Time `json:"oldest_at"`
	// CanDecide is true when the caller may accept and reject them.
	CanDecide bool `json:"can_decide"`
}

// WaitingMemories is what waits for a decision, as far as the caller may read it.
type WaitingMemories struct {
	// Owners are maxWaitingOwners at most, the one that waits longest first. Total counts all of them.
	Owners []WaitingOwner `json:"owners"`
	Total  int            `json:"total"`
	// ToDecide is how many proposals the caller may decide on, of all owners.
	ToDecide int `json:"to_decide"`
}

// GivenMemory is a note as a run got it.
type GivenMemory struct {
	ID string `json:"id"`
	MemoryOwner
	MemoryBody
	Version int `json:"version"`
	// ChangedSince is true when the note has a newer version, and State is where it stands now.
	ChangedSince bool        `json:"changed_since"`
	State        MemoryState `json:"state"`
	Trust        MemoryTrust `json:"trust"`
	// Given is start for a note the run started with, and recall for one it searched for.
	Given          string         `json:"given"`
	GivenAt        time.Time      `json:"given_at"`
	Feedback       MemoryFeedback `json:"feedback"`
	FeedbackReason string         `json:"feedback_reason"`
}

// OwnerMemoryList is the answer of the list of one owner.
type OwnerMemoryList struct {
	Memories []Memory `json:"memories"`
	CanWrite bool     `json:"can_write"`
	// The limits, so that a form can say them.
	MaxText   int `json:"max_text"`
	MaxActive int `json:"max_active"`
	// MaxStart is how many notes one run starts with, those of its agent and of its repositories together, and
	// KeptForRepositories how many of the places the notes of repositories take first.
	MaxStart            int `json:"max_start"`
	KeptForRepositories int `json:"kept_for_repositories"`
	// ReachesRuns is false for a repository on a host that runs know no repositories of. Its notes can only be retired.
	ReachesRuns bool `json:"reaches_runs"`
}

// Dreams returns the settings of the nightly tidying and its latest nights.
func (s *MemoryService) Dreams(ctx context.Context) (*DreamOverview, error) {
	if err := s.authz.checkMemories(ctx, false); err != nil {
		return nil, err
	}
	tenantID := tenantFromContext(ctx)
	settings, err := s.dreams.DreamSettings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	nights, err := s.dreams.Dreams(ctx, tenantID, listedDreams)
	if err != nil {
		return nil, err
	}
	return &DreamOverview{Settings: settings, Dreams: append([]Dream{}, nights...), CanWrite: isPerson(ctx) && s.authz.checkMemories(ctx, true) == nil}, nil
}

// SetDreams changes the settings of the nightly tidying. It reads the notes of every agent and repository of the tenant.
func (s *MemoryService) SetDreams(ctx context.Context, d DreamSettings) error {
	if !isPerson(ctx) {
		return ErrMemoryNeedsPerson
	}
	if err := s.authz.checkMemories(ctx, true); err != nil {
		return err
	}
	d.Model = strings.TrimSpace(d.Model)
	switch {
	case d.Hour < 0 || d.Hour > 23:
		return fmt.Errorf("%w: hour must be 0 to 23", ErrInvalidMemory)
	case d.LimitUSD <= 0 || d.LimitUSD > maxDreamUSD:
		return fmt.Errorf("%w: limit_usd must be more than 0 and at most %d", ErrInvalidMemory, maxDreamUSD)
	case d.Enabled && strings.Count(d.Model, "/") != 1:
		return fmt.Errorf("%w: model must be a model id, family/name", ErrInvalidMemory)
	}
	tenantID := tenantFromContext(ctx)
	if d.Enabled {
		// Whoever has the platform call a model must hold the right to call it.
		if err := s.types.mayUseModel(ctx, d.Model); err != nil {
			return err
		}
	}
	if err := s.dreams.SetDreamSettings(ctx, tenantID, d, callerSubject(ctx)); err != nil {
		return err
	}
	return s.types.syncModelGrant(ctx, tenantID)
}

// MemoryService manages notes for people. What a run does with them is in RunService.
type MemoryService struct {
	store  memoryStore
	dreams dreamStore
	types  *AgentTypeService
	authz  *Authz
	names  personNames
	logger logging.Logger
	now    func() time.Time
	// gitHubHost is the host whose repositories have notes that reach runs.
	gitHubHost string
}

// NewMemoryService builds the service.
func NewMemoryService(store memoryStore, types *AgentTypeService, authz *Authz, names personNames, logger logging.Logger) *MemoryService {
	return &MemoryService{store: store, types: types, authz: authz, names: names, logger: logger, now: time.Now, gitHubHost: gitHubHost("")}
}

// SetGitHubWebURL names GitHub's web address when it is not github.com.
func (s *MemoryService) SetGitHubWebURL(webURL string) { s.gitHubHost = gitHubHost(webURL) }

// SetDreamStore lets people turn the nightly tidying on.
func (s *MemoryService) SetDreamStore(d dreamStore) { s.dreams = d }

// newMemoryID is short, since runs read and repeat it.
func newMemoryID() string {
	id := uuid.New()
	return "mem-" + hex.EncodeToString(id[:6])
}

// checkMemories returns nil when the caller may read, or write, the notes of repositories.
func (a *Authz) checkMemories(ctx context.Context, write bool) error {
	action := "read"
	if write {
		action = "write"
	}
	r, err := a.eval.Check(ctx, policy.CheckInput{
		Claims: claimsFromContext(ctx), Delegation: policy.DelegationFromContext(ctx),
		ResourceType: "agents", PathSegments: []string{"memories"}, Action: action,
	})
	if err != nil {
		return fmt.Errorf("authz check memories: %w", err)
	}
	if !r.Allow {
		return fmt.Errorf("%w: the memories of repositories need the agents:memories:%s scope", ErrForbidden, action)
	}
	return nil
}

// checkOwner holds a caller to the owner of the notes. Those of an agent follow the agent: who may read it reads them,
// and who may change it writes them, since a note changes how it works.
func (s *MemoryService) checkOwner(ctx context.Context, o MemoryOwner, write bool) error {
	if o.AgentTypeID == "" {
		return s.authz.checkMemories(ctx, write)
	}
	at, err := s.types.GetAgentType(ctx, o.AgentTypeID)
	if err != nil || !write {
		return err
	}
	return s.authz.checkAgentWrite(ctx, *at)
}

// cleanOwner checks that o names one owner and brings a repository into its stored form. A name without a host is one on
// gitHubHost.
func cleanOwner(o MemoryOwner, gitHubHost string) (MemoryOwner, error) {
	if (o.AgentTypeID == "") == (o.Repository == "") {
		return o, fmt.Errorf("%w: name an agent_type_id or a repository", ErrInvalidMemory)
	}
	if o.Repository == "" {
		return o, nil
	}
	name := strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimPrefix(strings.TrimSpace(o.Repository), "https://"), "/"), ".git"))
	parts := strings.Split(name, "/")
	if len(parts) == 2 {
		parts = append([]string{gitHubHost}, parts...)
	}
	if len(parts) != 3 || parts[0] == "" || !validRepoPath(parts[1:]) {
		return o, fmt.Errorf("%w: repository must be owner/name or host/owner/name", ErrInvalidMemory)
	}
	o.Repository = strings.Join(parts, "/")
	return o, nil
}

// reachesRuns refuses the repository of an owner on another host than gitHubHost: runs know no other repositories.
func (o MemoryOwner) reachesRuns(gitHubHost string) error {
	if o.Repository == "" || strings.HasPrefix(o.Repository, gitHubHost+"/") {
		return nil
	}
	return fmt.Errorf("%w: runs get the memories of repositories on %s alone, so this one would reach no run", ErrInvalidMemory, gitHubHost)
}

// List returns the notes of one owner.
func (s *MemoryService) List(ctx context.Context, o MemoryOwner) (*OwnerMemoryList, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.ListMemories")
	defer span.End()

	o, err := cleanOwner(o, s.gitHubHost)
	if err != nil {
		return nil, err
	}
	if err = s.checkOwner(ctx, o, false); err != nil {
		return nil, err
	}
	notes, err := s.store.ListedMemories(ctx, tenantFromContext(ctx), o)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for i := range notes {
		s.show(ctx, &notes[i], names)
	}
	markLeftOut(notes)
	return &OwnerMemoryList{Memories: notes, CanWrite: isPerson(ctx) && s.checkOwner(ctx, o, true) == nil,
		MaxText: maxMemoryText, MaxActive: maxActiveMemories, MaxStart: maxRunMemories, KeptForRepositories: keptRunMemories,
		ReachesRuns: o.reachesRuns(s.gitHubHost) == nil}, nil
}

// markLeftOut marks the notes in use of one owner that no run starts with, not even one with no other notes.
func markLeftOut(notes []Memory) {
	var usable []Memory
	for _, m := range notes {
		if m.State == MemoryActive && !m.Expired {
			usable = append(usable, m)
		}
	}
	chosen, _ := chooseMemories(usable)
	for i, m := range notes {
		notes[i].LeftOut = m.State == MemoryActive && !m.Expired &&
			!slices.ContainsFunc(chosen, func(c Memory) bool { return c.ID == m.ID })
	}
}

// show puts the names of people in place of their ids. names keeps those that were read.
func (s *MemoryService) show(ctx context.Context, m *Memory, names map[string]string) {
	for _, who := range []*string{&m.Author, &m.DecidedBy} {
		if *who == "" || strings.HasPrefix(*who, "agent:") || *who == dreamAuthor || *who == retiredForRoom || *who == retiredWrong || s.names == nil {
			continue
		}
		name, known := names[*who]
		if !known {
			var err error
			if name, err = s.names.PersonName(ctx, m.TenantID, *who); err != nil {
				s.logger.Warn(ctx, "read the name of a memory's author", logging.Field{Key: "error", Value: err.Error()})
			}
			names[*who] = name
		}
		if *who = name; name == "" {
			*who = "A person"
		}
	}
	if m.Sources == nil {
		m.Sources = []string{}
	}
	if m.Wrongs == nil {
		m.Wrongs = []string{}
	}
}

// Repositories lists the repositories that have notes.
func (s *MemoryService) Repositories(ctx context.Context) ([]MemoryRepository, error) {
	if err := s.authz.checkMemories(ctx, false); err != nil {
		return nil, err
	}
	return s.store.MemoryRepositories(ctx, tenantFromContext(ctx))
}

// Waiting lists the agents and repositories with proposals that wait for a person. Each needs the right that its own list
// needs, and an owner that the caller may not read is in no figure either.
func (s *MemoryService) Waiting(ctx context.Context) (*WaitingMemories, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.ListWaitingMemories")
	defer span.End()

	owners, agents, err := s.store.WaitingProposals(ctx, tenantFromContext(ctx))
	if err != nil {
		return nil, err
	}
	rights, err := s.waitingRights(ctx, agents)
	if err != nil {
		return nil, err
	}
	out := &WaitingMemories{Owners: []WaitingOwner{}}
	for _, o := range owners {
		right, readable := rights[o.AgentTypeID]
		if !readable {
			continue
		}
		o.AgentSlug, o.AgentName, o.CanDecide = right.slug, right.name, right.decide
		out.Total++
		if o.CanDecide {
			out.ToDecide += o.Waiting
		}
		if len(out.Owners) < maxWaitingOwners {
			out.Owners = append(out.Owners, o)
		}
	}
	return out, nil
}

// waitingRight is what the caller may do with the proposals of an owner that they may read.
type waitingRight struct {
	slug, name string
	decide     bool
}

// waitingRights are those of agents by their ids, and those of repositories under "". They are the checks of checkOwner,
// with one question for all agents and one for each kind of agent a person writes.
func (s *MemoryService) waitingRights(ctx context.Context, agents []AgentType) (map[string]waitingRight, error) {
	person, rights := isPerson(ctx), map[string]waitingRight{}
	reads, err := allowed(s.authz.checkMemories(ctx, false))
	if err != nil {
		return nil, err
	}
	if reads {
		writes, writeErr := allowed(s.authz.checkMemories(ctx, true))
		if writeErr != nil {
			return nil, writeErr
		}
		rights[""] = waitingRight{decide: person && writes}
	}
	if agents, err = s.authz.filterAgentTypes(ctx, agents); err != nil {
		return nil, err
	}
	type kind struct {
		mode    IdentityMode
		factory string
	}
	writes := map[kind]bool{}
	for _, at := range agents {
		of := kind{at.IdentityMode.OrDefault(), at.FactoryID}
		write, known := writes[of]
		if !known {
			if write, err = allowed(s.authz.checkAgentWrite(ctx, at)); err != nil {
				return nil, err
			}
			writes[of] = write
		}
		rights[at.ID] = waitingRight{slug: at.Slug, name: at.Name, decide: person && write}
	}
	return rights, nil
}

// Create stores a note that a person wrote. It is in use at once.
func (s *MemoryService) Create(ctx context.Context, w MemoryWrite) (*Memory, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.CreateMemory")
	defer span.End()

	if !isPerson(ctx) {
		return nil, ErrMemoryNeedsPerson
	}
	o, err := cleanOwner(w.MemoryOwner, s.gitHubHost)
	if err != nil {
		return nil, err
	}
	if err = s.checkOwner(ctx, o, true); err != nil {
		return nil, err
	}
	if err = o.reachesRuns(s.gitHubHost); err != nil {
		return nil, err
	}
	body, err := w.clean()
	if err != nil {
		return nil, err
	}
	end, err := memoryEnd(s.now(), w.ExpiresInDays)
	if err != nil {
		return nil, err
	}
	m, created, err := s.store.CreateMemory(ctx, Memory{ID: newMemoryID(), TenantID: tenantFromContext(ctx), MemoryOwner: o, MemoryBody: body,
		State: MemoryActive, Trust: TrustPerson, Author: callerSubject(ctx), ExpiresAt: end})
	if err != nil {
		return nil, err
	}
	if !created {
		return nil, ErrMemoryKnown
	}
	s.show(ctx, m, map[string]string{})
	return m, nil
}

// Change edits a note or decides on it. Whoever edits the text of a note vouches for it: its trust becomes a person's.
func (s *MemoryService) Change(ctx context.Context, id string, c MemoryChange) (*Memory, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.ChangeMemory")
	defer span.End()

	if !isPerson(ctx) {
		return nil, ErrMemoryNeedsPerson
	}
	tenantID := tenantFromContext(ctx)
	before, err := s.store.Memory(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if err = s.checkOwner(ctx, before.owner(), false); errors.Is(err, ErrForbidden) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if err = s.checkOwner(ctx, before.owner(), true); err != nil {
		return nil, err
	}
	m, err := s.store.ChangeMemory(ctx, tenantID, id, c.Version, callerSubject(ctx), func(m *Memory) error {
		if applyErr := c.apply(m, s.now()); applyErr != nil || m.State != MemoryActive {
			return applyErr
		}
		return m.reachesRuns(s.gitHubHost)
	})
	if err != nil {
		return nil, err
	}
	s.show(ctx, m, map[string]string{})
	return m, nil
}

// decisions maps each decision to the states it starts from and the one it leads to.
var decisions = map[string]struct {
	from []MemoryState
	to   MemoryState
}{
	"accept":  {[]MemoryState{MemoryProposed}, MemoryActive},
	"reject":  {[]MemoryState{MemoryProposed}, MemoryRejected},
	"retire":  {[]MemoryState{MemoryActive}, MemoryRetired},
	"restore": {[]MemoryState{MemoryRetired, MemoryRejected}, MemoryActive},
}

func (c MemoryChange) apply(m *Memory, now time.Time) error {
	if c.Decision == "" && c.Text == nil && c.Reason == nil && c.Sources == nil && c.ExpiresInDays == 0 {
		return fmt.Errorf("%w: give a decision, text, reason, sources or expires_in_days", ErrInvalidMemory)
	}
	if err := c.edit(m); err != nil {
		return err
	}
	if err := c.decide(m, now); err != nil {
		return err
	}
	// A note that comes into use lasts its full time from then on, and so does one whose days are given.
	if c.ExpiresInDays == 0 && (c.Decision == "" || m.State != MemoryActive) {
		return nil
	}
	end, err := memoryEnd(now, c.ExpiresInDays)
	if err != nil {
		return err
	}
	m.ExpiresAt = end
	return nil
}

func (c MemoryChange) decide(m *Memory, now time.Time) error {
	if c.Decision == "" {
		return nil
	}
	d, ok := decisions[c.Decision]
	switch {
	case !ok:
		return fmt.Errorf("%w: decision must be accept, reject, retire or restore", ErrInvalidMemory)
	case !slices.Contains(d.from, m.State):
		return ErrMemoryChanged
	case c.Decision == "accept" && m.undecidedAt(now):
		return ErrMemoryUndecided
	}
	m.State = d.to
	return nil
}

// edit puts the fields of c that are given into m.
func (c MemoryChange) edit(m *Memory) error {
	if c.Text == nil && c.Reason == nil && c.Sources == nil {
		return nil
	}
	if c.Decision != "restore" && (m.State == MemoryRetired || m.State == MemoryRejected) {
		// Somebody took it out of use since the caller read it.
		return ErrMemoryChanged
	}
	before := m.Text
	if c.Text != nil {
		m.Text = *c.Text
	}
	if c.Reason != nil {
		m.Reason = *c.Reason
	}
	if c.Sources != nil {
		m.Sources = *c.Sources
	}
	body, err := m.clean()
	if err != nil {
		return err
	}
	if m.MemoryBody = body; m.Text != before {
		m.Trust = TrustPerson
	}
	return nil
}
