package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// Mentions are the things a message of the composer tags. See docs/adr/2026-12-23-chat-composer.md,
// Decisions 1 to 3. A mention grants nothing: it is checked against what the agent and the caller already have.

// MentionKind is what a mention names.
type MentionKind string

// The kinds of a mention, in the order their groups are listed.
const (
	MentionSkill      MentionKind = "skill"
	MentionCommand    MentionKind = "command"
	MentionSubagent   MentionKind = "subagent"
	MentionTool       MentionKind = "tool"
	MentionRepository MentionKind = "repository"
	MentionObject     MentionKind = "object"
	MentionRun        MentionKind = "run"
	MentionAgent      MentionKind = "agent"
	MentionFile       MentionKind = "file"
)

var mentionKinds = []MentionKind{MentionSkill, MentionCommand, MentionSubagent, MentionTool, MentionRepository, MentionObject, MentionRun, MentionAgent, MentionFile}

const (
	maxMentions          = 20
	maxMentionLabelRunes = sessionmanager.MaxFieldRunes
	maxMentionIDBytes    = 2048
)

// Mention is one tag of a message. The text of the message holds "@" and the label.
type Mention struct {
	Kind  MentionKind `json:"kind"`
	ID    string      `json:"id"`
	Label string      `json:"label"`
	// URL is the address of the thing, when it has one outside the platform. It is set by the platform, on the
	// recorded message only, and a request's value is ignored.
	URL string `json:"url,omitempty"`
}

var (
	// ErrMentionsRefused is returned when anyone but a person sends mentions.
	ErrMentionsRefused = errors.New("only a person may send mentions")
	// ErrInvalidMentions is returned for a list of mentions that is not well formed.
	ErrInvalidMentions = errors.New("invalid mentions")
	// ErrMentionLookup is returned when what a mention names cannot be looked up now.
	ErrMentionLookup = errors.New("mentions cannot be checked right now")

	errMentionNotFound = errors.New("not found")
)

// MentionError refuses a mention that does not resolve. Something the caller may not read is "not found".
type MentionError struct {
	Mention Mention
	Reason  string
}

func (e *MentionError) Error() string {
	return fmt.Sprintf("mention %s %q: %s", e.Mention.Kind, e.Mention.Label, e.Reason)
}

// checkMentions validates the mentions of a request and merges duplicates. Only a person may send them.
func checkMentions(ctx context.Context, mentions []Mention) ([]Mention, error) {
	if len(mentions) == 0 {
		return nil, nil
	}
	if !callerIsPerson(ctx) {
		return nil, ErrMentionsRefused
	}
	if len(mentions) > maxMentions {
		return nil, fmt.Errorf("%w: at most %d", ErrInvalidMentions, maxMentions)
	}
	out := make([]Mention, 0, len(mentions))
	for _, m := range mentions {
		m.URL = ""
		switch {
		case !slices.Contains(mentionKinds, m.Kind):
			return nil, fmt.Errorf("%w: unknown kind", ErrInvalidMentions)
		case m.ID == "" || len(m.ID) > maxMentionIDBytes:
			return nil, fmt.Errorf("%w: an id has 1 to %d bytes", ErrInvalidMentions, maxMentionIDBytes)
		case sessionmanager.CleanField(m.Label) == "" || utf8.RuneCountInString(m.Label) > maxMentionLabelRunes:
			return nil, fmt.Errorf("%w: a label has 1 to %d characters", ErrInvalidMentions, maxMentionLabelRunes)
		}
		if !slices.ContainsFunc(out, func(o Mention) bool { return o.Kind == m.Kind && o.ID == m.ID }) {
			out = append(out, m)
		}
	}
	return out, nil
}

func callerIsPerson(ctx context.Context) bool {
	claims, ok := token.ClaimsFromContext(ctx)
	return ok && claims != nil &&
		(claims.Keelgate.PrincipalType == token.PrincipalTypeHuman || claims.Keelgate.PrincipalType == token.PrincipalTypePAT)
}

// Mentionable is one item of the list of what a message can tag.
type Mentionable struct {
	Kind   MentionKind `json:"kind"`
	ID     string      `json:"id"`
	Label  string      `json:"label"`
	Detail string      `json:"detail,omitempty"`
	URL    string      `json:"url,omitempty"`
	// Unavailable is why the agent cannot use the item, empty when it can.
	Unavailable string `json:"unavailable,omitempty"`
}

// MentionGroup is the items of one kind. Notice says why the group may be missing items.
type MentionGroup struct {
	Kind   MentionKind   `json:"kind"`
	Items  []Mentionable `json:"items"`
	Notice string        `json:"notice,omitempty"`
}

// mentionResolver serves one kind. resolve answers with the thing, with a thing whose unavailable says why the
// agent cannot use it, or with errMentionNotFound, which also covers what the caller may not read.
type mentionResolver interface {
	resolve(ctx context.Context, q *mentionQuery, id string) (taggedThing, error)
	list(ctx context.Context, q *mentionQuery, text string) ([]Mentionable, string, error)
}

// mentionQuery is what one request's resolvers share: the agent, and the run when it has started.
type mentionQuery struct {
	at  AgentType
	run *Run

	accessOnce sync.Once
	access     *EffectiveAccess
	accessErr  error
	resolver   *ScopeResolver
}

func (q *mentionQuery) effectiveAccess(ctx context.Context) (*EffectiveAccess, error) {
	q.accessOnce.Do(func() {
		if q.resolver == nil {
			q.accessErr = errors.New("no scope resolver")
			return
		}
		q.access, q.accessErr = q.resolver.EffectiveAccess(ctx, q.at)
	})
	return q.access, q.accessErr
}

// runFileSearcher searches the workspace of a run on its instance. The session-manager client implements it.
type runFileSearcher interface {
	SearchFiles(ctx context.Context, target sessionmanager.Target, runID, query string) (sessionmanager.Files, error)
	HasFile(ctx context.Context, target sessionmanager.Target, runID, path string) (bool, error)
}

// connectionResourceLister lists a connection's resources with the caller's token. The egress gateway client
// implements it.
type connectionResourceLister interface {
	ListConnectionResources(ctx context.Context, callerToken, connection string) ([]string, error)
}

// mentionStore reads what mentions need from the database.
type mentionStore interface {
	ListMentionObjects(ctx context.Context, tenantID string, scope RunScope, f mentionObjectFilter) ([]mentionObject, error)
	FirstRunMessage(ctx context.Context, runID string) (string, error)
}

// MentionService lists and resolves what a message can tag.
type MentionService struct {
	runs      *RunService
	logger    logging.Logger
	resolvers map[MentionKind]mentionResolver
}

// MentionSources is where the MentionService reads, beside what the run service has.
type MentionSources struct {
	// Connections is the connection catalog of connections.json.
	Connections *ConnectionCatalog
	// IntegrationsPath is integrations.json.
	IntegrationsPath string
	// Repositories lists repositories of a connection; nil lists none.
	Repositories connectionResourceLister
	// Store reads objects and messages of runs.
	Store mentionStore
	// Files searches a run's workspace; nil lists none.
	Files runFileSearcher
}

// NewMentionService creates the service and lets runs accept mentions.
func NewMentionService(runs *RunService, src MentionSources, logger logging.Logger) *MentionService {
	s := &MentionService{runs: runs, logger: logger}
	repos := &repositorySource{
		connections: src.Connections, integrationsPath: src.IntegrationsPath, lister: src.Repositories,
		cache: newTTLCache[[]string](repositoryCacheTTL),
	}
	skills := &skillMentions{runs: runs, cache: newTTLCache[skillsclient.RunSkills](skillCacheTTL)}
	s.resolvers = map[MentionKind]mentionResolver{
		MentionSkill:      skills,
		MentionCommand:    &pluginMentions{skills: skills, kind: skillsclient.KindCommand},
		MentionSubagent:   &pluginMentions{skills: skills, kind: skillsclient.KindAgent},
		MentionTool:       &toolMentions{connections: src.Connections},
		MentionRepository: &repositoryMentions{repos: repos},
		MentionObject:     &objectMentions{runs: runs, store: src.Store, repos: repos},
		MentionRun:        &runMentions{runs: runs, store: src.Store},
		MentionAgent:      &agentMentions{runs: runs},
		MentionFile:       &fileMentions{runs: runs, files: src.Files},
	}
	runs.mentions = s
	return s
}

func (s *MentionService) query(at AgentType, run *Run) *mentionQuery {
	return &mentionQuery{at: at, run: run, resolver: s.runs.resolver}
}

// tag resolves the mentions of a message to run of at, nil before the run exists. It returns the block the agent
// reads and the mentions the message's event holds. A mention that does not resolve refuses them all.
func (s *MentionService) tag(ctx context.Context, at AgentType, run *Run, mentions []Mention) (string, []Mention, error) {
	q := s.query(at, run)
	things := make([]taggedThing, len(mentions))
	for i, m := range mentions {
		thing, err := s.resolvers[m.Kind].resolve(ctx, q, m.ID)
		switch {
		case errors.Is(err, errMentionNotFound):
			return "", nil, &MentionError{Mention: m, Reason: errMentionNotFound.Error()}
		case err != nil:
			return "", nil, fmt.Errorf("%w: %s %q: %w", ErrMentionLookup, m.Kind, m.Label, err)
		case thing.unavailable != "":
			return "", nil, &MentionError{Mention: m, Reason: thing.unavailable}
		}
		thing.kind, thing.label = m.Kind, m.Label
		things[i] = thing
		mentions[i].URL = thing.url
	}
	return renderTagged(things), mentions, nil
}

// tagMessage is tag for a request: it validates the mentions first. A run service with no MentionService refuses
// them.
func (s *RunService) tagMessage(ctx context.Context, at AgentType, run *Run, mentions []Mention) (string, []Mention, error) {
	mentions, err := checkMentions(ctx, mentions)
	if err != nil || len(mentions) == 0 {
		return "", nil, err
	}
	if s.mentions == nil {
		return "", nil, ErrMentionLookup
	}
	return s.mentions.tag(ctx, at, run, mentions)
}

// List returns the groups of what a message to the agent can tag, or to the run when runID is set. kind narrows to
// one group. It needs the permission to start runs of the agent, and with a run the permission to message it.
func (s *MentionService) List(ctx context.Context, agentTypeID, runID string, kind MentionKind, text string) ([]MentionGroup, error) {
	if kind != "" && !slices.Contains(mentionKinds, kind) {
		return nil, fmt.Errorf("%w: unknown kind", ErrInvalidMentions)
	}
	if !callerIsPerson(ctx) {
		return nil, ErrMentionsRefused
	}
	ctx, span := agentsTracer.Start(ctx, "agents.ListMentionables")
	defer span.End()
	at, err := s.runs.authorizeStart(ctx, span, StartRunRequest{AgentTypeID: agentTypeID}, tenantFromContext(ctx))
	if err != nil {
		return nil, err
	}
	run, err := s.messagedRun(ctx, at.ID, runID)
	if err != nil {
		return nil, err
	}
	q := s.query(*at, run)
	text = strings.TrimSpace(text)

	groups := make([]MentionGroup, len(mentionKinds))
	var wg sync.WaitGroup
	for i, k := range mentionKinds {
		if kind != "" && kind != k {
			continue
		}
		wg.Go(func() {
			items, notice, err := s.resolvers[k].list(ctx, q, text)
			if err != nil {
				s.logger.Warn(ctx, "a group of mentionables could not be listed",
					logging.Field{Key: "kind", Value: string(k)}, logging.Field{Key: "error", Value: err.Error()})
				items, notice = nil, "This list cannot be read right now"
			}
			if len(items) > mentionGroupLimit {
				items = items[:mentionGroupLimit]
			}
			groups[i] = MentionGroup{Kind: k, Items: items, Notice: notice}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return slices.DeleteFunc(groups, func(g MentionGroup) bool { return len(g.Items) == 0 && g.Notice == "" }), nil
}

// messagedRun is the run a message with mentions goes to, nil when runID is empty. It must be a run of the
// agent that the caller may message.
func (s *MentionService) messagedRun(ctx context.Context, agentTypeID, runID string) (*Run, error) {
	if runID == "" {
		return nil, nil
	}
	run, runAgent, err := s.runs.loadRunForAction(ctx, runID, "write")
	if err != nil {
		return nil, err
	}
	if run.AgentTypeID != agentTypeID {
		return nil, ErrNotFound
	}
	if err = checkDelegatedRunSteer(ctx, runAgent, run); err != nil {
		return nil, err
	}
	return run, nil
}

// mentionGroupLimit is the most items of one group.
const mentionGroupLimit = 8

// matches reports that one of fields holds text, ignoring case. Empty text matches all.
func matches(text string, fields ...string) bool {
	text = strings.ToLower(text)
	return text == "" || slices.ContainsFunc(fields, func(f string) bool { return strings.Contains(strings.ToLower(f), text) })
}

// ttlCache keeps answers of a slow source for a short time.
type ttlCache[T any] struct {
	ttl time.Duration

	mu      sync.Mutex
	entries map[string]ttlEntry[T]
}

type ttlEntry[T any] struct {
	value   T
	expires time.Time
}

// maxCacheEntries bounds a cache. A full cache of live entries is emptied.
const maxCacheEntries = 1000

func newTTLCache[T any](ttl time.Duration) *ttlCache[T] {
	return &ttlCache[T]{ttl: ttl, entries: map[string]ttlEntry[T]{}}
}

func (c *ttlCache[T]) get(key string) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || time.Now().After(e.expires) {
		var zero T
		return zero, false
	}
	return e.value, true
}

func (c *ttlCache[T]) put(key string, value T) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if len(c.entries) >= maxCacheEntries {
		for k, e := range c.entries {
			if now.After(e.expires) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= maxCacheEntries {
			clear(c.entries)
		}
	}
	c.entries[key] = ttlEntry[T]{value: value, expires: now.Add(c.ttl)}
}

// decodeRunSkills reads the skills recorded on a run. A run without a record has none.
func decodeRunSkills(raw json.RawMessage) (skillsclient.RunSkills, error) {
	var out skillsclient.RunSkills
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("decode run skills: %w", err)
	}
	return out, nil
}
