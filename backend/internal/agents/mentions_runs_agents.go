package agents

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

// runMentions are earlier runs the caller can read. A run's id is its run id.
type runMentions struct {
	runs  *RunService
	store mentionStore
}

// runLabelRunes keeps a run's tag short.
const runLabelRunes = 60

func runLabel(r Run) string {
	var summary string
	if r.Summary != nil {
		summary = sessionmanager.CleanField(*r.Summary)
	}
	if summary == "" {
		return "run " + r.ID[:min(8, len(r.ID))]
	}
	if runes := []rune(summary); len(runes) > runLabelRunes {
		summary = strings.TrimSpace(string(runes[:runLabelRunes]))
	}
	return summary
}

func (m *runMentions) resolve(ctx context.Context, q *mentionQuery, id string) (taggedThing, error) {
	if _, err := uuid.Parse(id); err != nil {
		return taggedThing{}, errMentionNotFound
	}
	run, _, err := m.runs.loadRunForAction(ctx, id, "read")
	if errors.Is(err, ErrNotFound) {
		return taggedThing{}, errMentionNotFound
	}
	if err != nil {
		return taggedThing{}, err
	}
	if run.DeletedAt != nil {
		return taggedThing{}, errMentionNotFound
	}
	first, deleted, err := m.store.FirstRunMessage(ctx, run.ID)
	if err != nil {
		return taggedThing{}, err
	}
	data := &taggedRun{id: run.ID, firstMessage: first, recordDeleted: deleted, outcome: string(run.State)}
	if run.Summary != nil {
		data.summary = *run.Summary
	}
	for _, s := range run.Sources {
		if s.Object != nil {
			data.objects = append(data.objects, s)
		}
	}
	return taggedThing{run: data}, nil
}

func (m *runMentions) list(ctx context.Context, q *mentionQuery, text string) ([]Mentionable, string, error) {
	tenantID := q.at.TenantID
	scope, err := m.runs.readableRunScope(ctx, tenantID)
	if err != nil {
		return nil, "", err
	}
	// One more than a group, since the run of the message itself is left out.
	runs, err := m.runs.repo.ListRuns(ctx, tenantID, RunListQuery{Scope: scope, Search: text, Limit: mentionGroupLimit + 1})
	if err != nil {
		return nil, "", err
	}
	var out []Mentionable
	for _, r := range runs {
		if q.run != nil && r.ID == q.run.ID {
			continue
		}
		detail := sessionmanager.CleanField(r.AgentName) + ", " + string(r.State) + ", " + r.CreatedAt.UTC().Format("2006-01-02")
		out = append(out, Mentionable{Kind: MentionRun, ID: r.ID, Label: runLabel(r), Detail: detail})
	}
	return out, "", nil
}

// agentMentions are the agents the caller can see. An agent's id is its agent type id.
type agentMentions struct {
	runs *RunService
}

// mayStartRunsOf reports why an agent with the scopes of from may not start runs of to, "" when it may.
func mayStartRunsOf(from, to AgentType) string {
	// Only a person may start a run of a delegated agent.
	if to.IsDelegated() {
		return "Only a person can start a run of this agent"
	}
	if slices.Contains(from.GrantScopes, "agents:runs:write") || slices.Contains(from.GrantScopes, "agents:runs:"+to.Slug+":write") {
		return ""
	}
	return "This agent may not start runs of that agent"
}

func (m *agentMentions) resolve(ctx context.Context, q *mentionQuery, id string) (taggedThing, error) {
	if _, err := uuid.Parse(id); err != nil {
		return taggedThing{}, errMentionNotFound
	}
	at, err := m.runs.atRepo.GetAgentType(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return taggedThing{}, errMentionNotFound
	}
	if err != nil {
		return taggedThing{}, err
	}
	if at.TenantID != q.at.TenantID || at.IsDeleted() {
		return taggedThing{}, errMentionNotFound
	}
	if err = m.runs.authz.checkAgentType(ctx, *at); err != nil {
		if errors.Is(err, ErrForbidden) {
			return taggedThing{}, errMentionNotFound
		}
		return taggedThing{}, err
	}
	return taggedThing{name: at.Name, slug: at.Slug, description: at.Description, unavailable: mayStartRunsOf(q.at, *at)}, nil
}

func (m *agentMentions) list(ctx context.Context, q *mentionQuery, text string) ([]Mentionable, string, error) {
	all, err := m.runs.atRepo.ListAgentTypes(ctx, q.at.TenantID)
	if err != nil {
		return nil, "", err
	}
	all = slices.DeleteFunc(all, func(at AgentType) bool {
		return at.ID == q.at.ID || at.IsDeleted() || at.State == AgentTypeStateDeleting || !matches(text, at.Name, at.Slug, at.Description)
	})
	if all, err = m.runs.authz.filterAgentTypes(ctx, all); err != nil {
		return nil, "", err
	}
	out := make([]Mentionable, 0, len(all))
	for _, at := range all {
		out = append(out, Mentionable{
			Kind: MentionAgent, ID: at.ID, Label: sessionmanager.CleanField(at.Name), Detail: at.Slug,
			Unavailable: mayStartRunsOf(q.at, at),
		})
	}
	// Those the agent can start come first.
	slices.SortStableFunc(out, func(a, b Mentionable) int { return min(len(a.Unavailable), 1) - min(len(b.Unavailable), 1) })
	return out, "", nil
}
