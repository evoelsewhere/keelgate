package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// Imports from a repository.
//
// A repository holds agents, environments and triggers, and keelgate.yml at its root says where. A person imports them
// through a GitHub connection. An import that follows its branch applies each change of those files by itself, removals
// included, so whoever can merge into the branch can change what these agents may do. What bounds them is the ceiling:
// the scopes that the person who approved the import held then. No item may confer another one.

const (
	importTimeout = 2 * time.Minute
	// importCheckEvery is how often an import that follows its branch looks at it, and importTick how often the worker
	// looks for imports that are due.
	importCheckEvery = time.Minute
	importTick       = 15 * time.Second
	importsAtOnce    = 4
	// importLease is how long one writer may hold an import: the time to read a repository, to apply it and to spare. A
	// writer that dies leaves the import to the next one then.
	importLease = 2*importTimeout + time.Minute
	// importRounds is how often one apply goes through the items while some wait, such as a trigger for its new agent.
	importRounds = 5
	// importTries is how often an agent that keelgate removes while it is set up is created. A grant that is refused
	// removes it, and so does a service that is down for a moment.
	importTries = 3
)

// importRoundWait is the wait between two rounds, and importBusyWait how long a person waits for a sync that is running.
// Tests shorten them.
var (
	importRoundWait = 2 * time.Second
	importBusyWait  = 10 * time.Second
)

var (
	errRepositoryImported = errors.New("this repository is imported already")
	errBranchMoved        = errors.New("the branch changed since you looked at it. Look at the changes again")
	errTakeOverNeeded     = errors.New("items with these names exist already. Agree to take them over, or rename them")
	errImportBusy         = errors.New("a sync of this repository is running. Try again in a moment")
	errImportScopes       = errors.New("you may not import this")
	errImportConnection   = errors.New("choose the GitHub connection to read the repository through")
)

// What a preview says about an item.
const (
	importCreate    = "create"
	importUpdate    = "update"
	importUnchanged = "unchanged"
	importTakeOver  = "take_over"
	importConflict  = "conflict"
	importDelete    = "delete"
)

// importFailed is the outcome of an item that could not be applied for a reason of keelgate's own. The others are the
// outcomes of declarative.Result.
const importFailed = "Failed"

// ImportItem is one item of an import and what the last apply did with it.
type ImportItem struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	ID         string `json:"id,omitempty"`
	Generation int64  `json:"generation,string"`
	Outcome    string `json:"outcome"`
	Message    string `json:"message,omitempty"`
	Ready      bool   `json:"ready"`
	// IdentityMode is that of an agent.
	IdentityMode IdentityMode `json:"identity_mode,omitempty"`
	// TakeOver says that the person agreed to let the item take the place of the one that has its name. It holds until the
	// item is applied, which may take longer than the first try.
	TakeOver bool `json:"take_over,omitempty"`
	// TakeOverID is the one it may take the place of, and TakeOverState how that was when an export wrote it into the
	// repository, as declarative.TakeOver has them.
	TakeOverID    string `json:"take_over_id,omitempty"`
	TakeOverState string `json:"take_over_state,omitempty"`
	// Applied is the generation that holds here while a later one is refused or waits, 0 for none.
	Applied int64 `json:"applied,string,omitempty"`
	// Replaceable says that the item which has the name was built in the console, so a person may agree to replace it.
	Replaceable bool `json:"replaceable,omitempty"`
	// Tries counts how often keelgate removed the agent while it was set up.
	Tries int `json:"tries,omitempty"`

	// tried marks an agent that was removed in this apply. The next one tries it again.
	tried bool
}

func (i ImportItem) key() string { return repoimport.Key(i.Kind, i.Name) }

// applied is the generation of the item as it is here, 0 for one that was never applied.
func (i ImportItem) applied() int64 {
	if i.Outcome == declarative.OutcomeProjected {
		return i.Generation
	}
	return i.Applied
}

// mayReplace lets the item take the place of the one that over names, nil for none.
func (i *ImportItem) mayReplace(over *declarative.TakeOver) {
	i.TakeOver, i.TakeOverID, i.TakeOverState = over != nil, "", ""
	if over != nil {
		i.TakeOverID, i.TakeOverState = over.ID, over.State
	}
}

// replaces is what mayReplace noted.
func (i ImportItem) replaces() *declarative.TakeOver {
	if !i.TakeOver {
		return nil
	}
	return &declarative.TakeOver{ID: i.TakeOverID, State: i.TakeOverState}
}

func newImportItem(item repoimport.Item) ImportItem {
	out := ImportItem{Kind: item.Kind, Name: item.Resource.Name, Generation: item.Resource.Generation()}
	if a, ok := item.Resource.Typed.(*v1.Agent); ok {
		out.IdentityMode = IdentityMode(a.Spec.IdentityMode).OrDefault()
	}
	return out
}

// ImportApprover is the person whose scopes bound an import.
type ImportApprover struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RepositoryImport is a repository a tenant imports from.
type RepositoryImport struct {
	ID       string `json:"id"`
	TenantID string `json:"-"`
	Name     string `json:"name"`
	// Description and Flow are what keelgate.yml says about the import for people, "" and nil when it does not.
	Description string           `json:"description,omitempty"`
	Flow        *repoimport.Flow `json:"flow,omitempty"`
	Connection  string           `json:"connection"`
	// Repository is owner/name on github.com, and Branch the branch, "" for the default one.
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
	// Follow applies each change of the branch by itself.
	Follow bool `json:"follow"`
	// StartDisabled creates new triggers turned off.
	StartDisabled bool           `json:"start_disabled"`
	ApprovedBy    ImportApprover `json:"approved_by"`
	ApprovedAt    time.Time      `json:"approved_at"`
	// Commit is the last commit that was applied, or that changed nothing.
	Commit string `json:"commit"`
	// Settled reports that nothing is left to try again.
	Settled bool         `json:"settled"`
	Items   []ImportItem `json:"items"`
	// Error says why the repository could not be read. The items stay as they were.
	Error     string     `json:"error,omitempty"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	AppliedAt *time.Time `json:"applied_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`

	ceiling     []string
	fingerprint string
	version     int64
}

// PlannedItem is one line of a preview.
type PlannedItem struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Action string `json:"action"`
	// Problem says what the item names that is not there yet. It is applied once that is.
	Problem string `json:"problem,omitempty"`
}

// ImportPreview is what an import would do. It changes nothing.
type ImportPreview struct {
	Name       string `json:"name"`
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
	// ImportID is the import of this repository that exists already, or "".
	ImportID string        `json:"import_id,omitempty"`
	Items    []PlannedItem `json:"items"`
}

// RepositoryImportRequest names a repository, and for a create how to import it.
type RepositoryImportRequest struct {
	Connection string `json:"connection"`
	Repository string `json:"repository"`
	Branch     string `json:"branch,omitempty"`
	// Commit is the one that was previewed.
	Commit string `json:"commit,omitempty"`
	Follow bool   `json:"follow,omitempty"`
	// TakeOver names the items the person agreed to let take the place of one built in the console, as "agents/po".
	TakeOver []string `json:"take_over,omitempty"`
	// StartTriggers creates new triggers turned on.
	StartTriggers bool `json:"start_triggers,omitempty"`
}

// repositoryImportStore keeps the imports. One writer holds an import at a time: the one that inserted, locked or claimed
// it, until it unlocks it or its lease ends. Its version then changed, so a late write is ErrConflict.
type repositoryImportStore interface {
	InsertRepositoryImport(ctx context.Context, i RepositoryImport, lease time.Duration) error
	// LockRepositoryImport returns the import as it is now. It is errImportBusy while another writer holds it.
	LockRepositoryImport(ctx context.Context, tenantID, id string, lease time.Duration) (*RepositoryImport, error)
	UnlockRepositoryImport(ctx context.Context, i *RepositoryImport) error
	GetRepositoryImport(ctx context.Context, tenantID, id string) (*RepositoryImport, error)
	ListRepositoryImports(ctx context.Context, tenantID string) ([]RepositoryImport, error)
	SaveRepositoryImport(ctx context.Context, i *RepositoryImport) error
	DeleteRepositoryImport(ctx context.Context, tenantID, id string) error
	// KeepFactory stores the import's factory without the repository.
	KeepFactory(ctx context.Context, i *RepositoryImport) error
	// ClaimDueRepositoryImports locks up to limit imports that are due.
	ClaimDueRepositoryImports(ctx context.Context, every, lease time.Duration, limit int) ([]RepositoryImport, error)
	// FactoryLimit returns the limit of the import's factory, nil for none.
	FactoryLimit(ctx context.Context, tenantID, factoryID string) (*policy.FactoryLimit, error)
}

// importTenants says which tenants may be written. Active is false for a tenant that is suspended or gone.
type importTenants interface {
	authoringSwitch
	Active(tenantID string) bool
}

// RepositoryImportService imports from repositories and keeps the imports that follow their branch in step.
type RepositoryImportService struct {
	store repositoryImportStore
	// factories, exports and writer let a factory go into a repository. They are nil when nothing may be written there.
	factories *FactoryService
	exports   exportStore
	proposals proposalStore
	writer    repositoryWriter
	// repos reads repositories, with the checks of what the person may read.
	repos     *SuggestionService
	appliers  map[string]declarative.ImportApplier
	callers   callerScopeSource
	authoring importTenants
	logger    logging.Logger
	// scopesChanged is called after agents came into the factory of an import or left it, and when that is gone.
	scopesChanged func()

	// read holds what the worker read last of each unfinished import, by its id.
	readMu sync.Mutex
	read   map[string]lastRead
}

// lastRead is what one commit of a repository held. The archive of a commit never changes, so an import that waits for
// something else, or whose files are invalid, needs no second download.
type lastRead struct {
	sha    string
	bundle *repoimport.Bundle
	err    error
}

// maxLastReads bounds the reads that are kept. Without them the archives are read again.
const maxLastReads = 50

// NewRepositoryImportService returns the service. appliers holds one ImportApplier for each kind a repository can hold.
func NewRepositoryImportService(store repositoryImportStore, repos *SuggestionService, appliers map[string]declarative.ImportApplier,
	callers callerScopeSource, authoring importTenants, logger logging.Logger,
) *RepositoryImportService {
	return &RepositoryImportService{store: store, repos: repos, appliers: appliers, callers: callers, authoring: authoring, logger: logger, read: map[string]lastRead{}, scopesChanged: func() {}}
}

// OnScopesChanged installs what publishes the scopes of factories again.
func (s *RepositoryImportService) OnScopesChanged(fn func()) { s.scopesChanged = fn }

// List returns the tenant's imports.
func (s *RepositoryImportService) List(ctx context.Context, tenantID string) ([]RepositoryImport, error) {
	return s.store.ListRepositoryImports(ctx, tenantID)
}

// Get returns one import of the tenant.
func (s *RepositoryImportService) Get(ctx context.Context, tenantID, id string) (*RepositoryImport, error) {
	return s.store.GetRepositoryImport(ctx, tenantID, id)
}

// Preview says what importing the repository would do.
func (s *RepositoryImportService) Preview(ctx context.Context, tenantID string, req RepositoryImportRequest) (*ImportPreview, error) {
	b, sha, repository, err := s.readAsPerson(ctx, tenantID, req)
	if err != nil {
		return nil, err
	}
	if _, err = s.approve(ctx, tenantID, "", b, nil); err != nil {
		return nil, err
	}
	imports, err := s.store.ListRepositoryImports(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := &ImportPreview{Name: importName(b, repository), Repository: repository, Commit: sha}
	var known *RepositoryImport
	if i := slices.IndexFunc(imports, func(i RepositoryImport) bool { return strings.EqualFold(i.Repository, repository) }); i >= 0 {
		known, out.ImportID = &imports[i], imports[i].ID
	}
	out.Items, err = s.plan(ctx, tenantID, known, b)
	return out, err
}

// Create imports a repository as it was previewed.
func (s *RepositoryImportService) Create(ctx context.Context, tenantID string, by ImportApprover, req RepositoryImportRequest) (*RepositoryImport, error) {
	b, sha, repository, err := s.readAsPerson(ctx, tenantID, req)
	if err != nil {
		return nil, err
	}
	if sha != req.Commit {
		return nil, errBranchMoved
	}
	ceiling, err := s.approve(ctx, tenantID, "", b, nil)
	if err != nil {
		return nil, err
	}
	plan, err := s.plan(ctx, tenantID, nil, b)
	if err != nil {
		return nil, err
	}
	var items []ImportItem
	for i, p := range plan {
		if p.Action != importTakeOver {
			continue
		}
		if !slices.Contains(req.TakeOver, repoimport.Key(p.Kind, p.Name)) {
			return nil, errTakeOverNeeded
		}
		// The plan has the order of the bundle, which has nothing to delete yet.
		item := newImportItem(b.Items[i])
		item.Outcome = declarative.OutcomePending
		if err = s.agree(ctx, tenantID, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	imp := &RepositoryImport{
		ID: uuid.NewString(), TenantID: tenantID, Name: importName(b, repository), Connection: req.Connection, Repository: repository,
		Branch: strings.TrimSpace(req.Branch), Follow: req.Follow, StartDisabled: !req.StartTriggers, Items: items,
		ApprovedBy: by, ApprovedAt: time.Now().UTC(), CreatedAt: time.Now().UTC(), ceiling: ceiling, version: 1,
	}
	if err = s.store.InsertRepositoryImport(ctx, *imp, importLease); err != nil {
		return nil, err
	}
	defer s.unlock(ctx, imp)
	return imp, s.applyAndSave(ctx, imp, b, sha)
}

// Apply reads the import's branch again and applies it with the scopes of the person who asks. takeOver names the items
// the person agreed to let take the place of one built in the console.
func (s *RepositoryImportService) Apply(ctx context.Context, tenantID, id string, by ImportApprover, takeOver []string) (*RepositoryImport, error) {
	imp, err := s.lock(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	defer s.unlock(ctx, imp)
	for i := range imp.Items {
		if err = s.agreeAgain(ctx, tenantID, &imp.Items[i], takeOver); err != nil {
			return nil, err
		}
	}
	return imp, s.applyAs(ctx, imp, by)
}

// agree lets the item take the place of what the console holds under its name now, and of nothing that gets the name later.
func (s *RepositoryImportService) agree(ctx context.Context, tenantID string, item *ImportItem) error {
	held, err := s.appliers[item.Kind].Holder(ctx, tenantID, item.Name)
	if err != nil {
		return fmt.Errorf("look up %s %q: %w", item.Kind, item.Name, err)
	}
	item.mayReplace(nil)
	if held.Exists && held.Source == declarative.SourceAPI {
		item.mayReplace(&declarative.TakeOver{ID: held.ID})
	}
	return nil
}

// agreeAgain is agree for an item that takeOver names. For any other it forgets an earlier agreement that came to nothing: the
// name is held by something that may not be replaced, or what an export wrote was deleted here, which is then made again.
func (s *RepositoryImportService) agreeAgain(ctx context.Context, tenantID string, item *ImportItem, takeOver []string) error {
	if slices.Contains(takeOver, item.key()) {
		return s.agree(ctx, tenantID, item)
	}
	if !item.TakeOver {
		return nil
	}
	held, err := s.appliers[item.Kind].Holder(ctx, tenantID, item.Name)
	if err != nil {
		return fmt.Errorf("look up %s %q: %w", item.Kind, item.Name, err)
	}
	if !held.Exists || item.Outcome == declarative.OutcomeNameConflict {
		item.mayReplace(nil)
	}
	return nil
}

func (s *RepositoryImportService) applyAs(ctx context.Context, imp *RepositoryImport, by ImportApprover) error {
	b, sha, _, err := s.readAsPerson(ctx, imp.TenantID, RepositoryImportRequest{Connection: imp.Connection, Repository: imp.Repository, Branch: imp.Branch})
	if err != nil {
		return err
	}
	if imp.ceiling, err = s.approve(ctx, imp.TenantID, imp.ID, b, imp.Items); err != nil {
		return err
	}
	imp.ApprovedBy, imp.ApprovedAt = by, time.Now().UTC()
	return s.applyAndSave(ctx, imp, b, sha)
}

// applyAndSave finishes also when the person who asked has left, so that what was applied is always noted.
func (s *RepositoryImportService) applyAndSave(ctx context.Context, imp *RepositoryImport, b *repoimport.Bundle, sha string) error {
	ctx = context.WithoutCancel(ctx)
	// Until the end is noted the import counts as unfinished: whoever finds it so after a crash applies the commit again, and
	// knows of every item that may exist by then.
	imp.Settled, imp.Commit = false, sha
	for _, item := range b.Items {
		next := newImportItem(item)
		if !slices.ContainsFunc(imp.Items, func(i ImportItem) bool { return i.key() == next.key() }) {
			next.Outcome = declarative.OutcomePending
			imp.Items = append(imp.Items, next)
		}
	}
	if err := s.store.SaveRepositoryImport(ctx, imp); err != nil {
		return err
	}
	applyCtx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	s.apply(applyCtx, imp, b, sha)
	s.scopesChanged()
	return s.store.SaveRepositoryImport(ctx, imp)
}

// lock returns the import for a write of its own, once a sync that is running is done. Only a caller who may write what
// the import holds gets that far, since the lock keeps the sync off.
func (s *RepositoryImportService) lock(ctx context.Context, tenantID, id string) (*RepositoryImport, error) {
	now, err := s.store.GetRepositoryImport(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if _, err = s.approve(ctx, tenantID, id, nil, now.Items); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(importBusyWait)
	for {
		imp, err := s.store.LockRepositoryImport(ctx, tenantID, id, importLease)
		if !errors.Is(err, errImportBusy) || time.Now().After(deadline) {
			return imp, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(importBusyWait / 20):
		}
	}
}

// unlock lets the next writer in. When it fails, the lease ends by itself.
func (s *RepositoryImportService) unlock(ctx context.Context, imp *RepositoryImport) {
	if err := s.store.UnlockRepositoryImport(context.WithoutCancel(ctx), imp); err != nil {
		// Only the trace goes to the log: a person's context carries their token.
		logCtx := trace.ContextWithSpan(context.Background(), trace.SpanFromContext(ctx))
		s.logger.Warn(logCtx, "unlock a repository import failed", logging.Field{Key: "import_id", Value: imp.ID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

// SetFollow turns the sync of an import on or off. Whoever turns it on approves the import with their scopes.
func (s *RepositoryImportService) SetFollow(ctx context.Context, tenantID, id string, follow bool, by ImportApprover) (*RepositoryImport, error) {
	imp, err := s.lock(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	defer s.unlock(ctx, imp)
	if follow {
		imp.Follow = true
		return imp, s.applyAs(ctx, imp, by)
	}
	if _, err := s.approve(ctx, tenantID, imp.ID, nil, imp.Items); err != nil {
		return nil, err
	}
	imp.Follow = false
	return imp, s.store.SaveRepositoryImport(ctx, imp)
}

// Disconnect forgets the import. Its items stay, as items that the console can edit, and so does the factory they are in.
func (s *RepositoryImportService) Disconnect(ctx context.Context, tenantID, id string) error {
	imp, err := s.lock(ctx, tenantID, id)
	if err != nil {
		return err
	}
	defer s.unlock(ctx, imp)
	if _, err = s.approve(ctx, tenantID, imp.ID, nil, imp.Items); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	// When a release fails, no later sync may take the items for those of someone else.
	if imp.Follow || !imp.Settled {
		imp.Follow, imp.Settled = false, true
		if err = s.store.SaveRepositoryImport(ctx, imp); err != nil {
			return err
		}
	}
	// First, so that no agent is without its factory in between.
	if err = s.store.KeepFactory(ctx, imp); err != nil {
		return err
	}
	for _, kind := range importKinds {
		if err = s.appliers[kind].Release(ctx, tenantID, declarative.RepositoryUIDs(imp.ID)); err != nil {
			return fmt.Errorf("release the %s of an import: %w", kind, err)
		}
	}
	s.forgetRead(id)
	defer s.scopesChanged()
	return s.store.DeleteRepositoryImport(ctx, tenantID, id)
}

// importKinds are the kinds of an import in the order to apply them. They are deleted in the opposite order.
var importKinds = []string{declarative.KindEnvironments, declarative.KindAgents, declarative.KindTriggers}

// approve returns the scopes of the caller, which become the ceiling of an import, after it has checked that the caller
// may write what b holds and what the import holds already. An import outlives the request, so an agent that acts for a
// person cannot approve one. importID is the import, "" for a new one: who manages its factory may write the agents and
// triggers that it holds. Environments belong to no factory.
func (s *RepositoryImportService) approve(ctx context.Context, tenantID, importID string, b *repoimport.Bundle, holds []ImportItem) ([]string, error) {
	held, err := s.importerScopes(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	items := slices.Clone(holds)
	if b != nil {
		for _, item := range b.Items {
			items = append(items, newImportItem(item))
		}
	}
	var wanted []string
	for _, item := range items {
		if right := item.factoryRight(); importID == "" || right == "" || !policy.AnyScopeCovers(held, policy.FactoryScope(importID, right)) {
			wanted = append(wanted, item.writeScope())
		}
	}
	manages := importID != "" && policy.AnyScopeCovers(held, policy.FactoryScope(importID, policy.FactoryManage))
	if len(items) == 0 && !manages {
		wanted = []string{"agents:types:write"}
	}
	slices.Sort(wanted)
	if missing := policy.Uncovered(held, slices.Compact(wanted)); len(missing) > 0 {
		return nil, fmt.Errorf("%w: it needs %s", errImportScopes, strings.Join(missing, ", "))
	}
	return held, nil
}

// importWriteScopes are the scopes of which an import needs one at least.
var importWriteScopes = []string{"agents:types:delegated:write", "agents:types:autonomous:write", environmentsWrite, "triggers:write"}

// importerScopes returns the scopes of a caller who may import something. What a repository holds is not known yet, so it
// refuses only a caller who may write none of the kinds.
func (s *RepositoryImportService) importerScopes(ctx context.Context, tenantID string) ([]string, error) {
	if !s.authoring.APIAuthoringEnabled(tenantID) {
		return nil, declarative.ErrAPIAuthoringDisabled
	}
	if policy.DelegationFromContext(ctx) != nil {
		return nil, fmt.Errorf("%w: %w", errImportScopes, errDelegatedCaller)
	}
	held, err := s.callers.CallerEffectiveScopes(ctx, callerBearerFromContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("resolve caller scopes: %w", err)
	}
	inFactory := slices.ContainsFunc(held, func(scope string) bool {
		return strings.HasPrefix(scope, "factories:") && strings.HasSuffix(scope, ":"+policy.FactoryManage)
	})
	if !inFactory && len(policy.Uncovered(held, importWriteScopes)) == len(importWriteScopes) {
		return nil, fmt.Errorf("%w: it needs the right to write agents, environments or triggers", errImportScopes)
	}
	return held, nil
}

// writeScope is the scope that writes the item through the API.
func (i ImportItem) writeScope() string {
	switch i.Kind {
	case declarative.KindAgents:
		return "agents:types:" + string(i.IdentityMode.OrDefault()) + ":write"
	case declarative.KindTriggers:
		return "triggers:write"
	}
	return environmentsWrite
}

// factoryRight is the right in a factory that writes the item there, "" for one that belongs to no factory.
func (i ImportItem) factoryRight() string {
	switch {
	case i.Kind == declarative.KindTriggers:
		return policy.FactoryTriggersWrite
	case i.Kind != declarative.KindAgents:
		return ""
	case i.IdentityMode == IdentityModeDelegated:
		return policy.FactoryDelegatedWrite
	}
	return policy.FactoryAutonomousWrite
}

func importName(b *repoimport.Bundle, repository string) string {
	if b.Name != "" {
		return b.Name
	}
	_, name, _ := strings.Cut(repository, "/")
	return name
}

// readAsPerson reads the branch through the connection, after the checks that the caller may import and may read that
// repository. It shares the limit of the suggestions on repositories that are read at once.
func (s *RepositoryImportService) readAsPerson(ctx context.Context, tenantID string, req RepositoryImportRequest) (b *repoimport.Bundle, sha, repository string, err error) {
	if req.Connection == "" {
		return nil, "", "", errImportConnection
	}
	owner, repo, _, branch, err := parseSuggestionSource(SuggestionRequest{Repository: req.Repository, Branch: req.Branch})
	if err != nil {
		return nil, "", "", err
	}
	if _, err = s.importerScopes(ctx, tenantID); err != nil {
		return nil, "", "", err
	}
	select {
	case s.repos.busy <- struct{}{}:
		defer func() { <-s.repos.busy }()
	default:
		return nil, "", "", errSuggestionsBusy
	}
	ctx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	token, err := s.repos.connectionToken(ctx, tenantID, req.Connection, owner, repo)
	if err != nil {
		return nil, "", "", err
	}
	if sha, err = s.head(ctx, token, owner, repo, branch); err != nil {
		return nil, "", "", err
	}
	b, err = s.bundle(ctx, tenantID, token, owner, repo, sha)
	return b, sha, owner + "/" + repo, err
}

// RepositoryBranches are the branches a person can choose from.
type RepositoryBranches struct {
	Branches []string `json:"branches"`
	// Default is the default branch, "" when another one is at the same commit and GitHub's list does not tell them apart.
	Default string `json:"default,omitempty"`
}

// Branches lists the branches of a repository, after the checks that the caller may read it.
func (s *RepositoryImportService) Branches(ctx context.Context, tenantID, connection, repository string) (*RepositoryBranches, error) {
	if connection == "" {
		return nil, errImportConnection
	}
	owner, repo, ok := parseRepository(repository)
	if !ok {
		return nil, errRepositoryNotFound
	}
	token, err := s.repos.connectionToken(ctx, tenantID, connection, owner, repo)
	if err != nil {
		return nil, err
	}
	refs, err := s.repos.src.Repositories.ListRefs(ctx, token, owner, repo)
	if err != nil {
		return nil, repositoryError(err)
	}
	out := &RepositoryBranches{Branches: []string{}}
	atHead := 0
	for _, ref := range slices.Sorted(maps.Keys(refs)) {
		name, isBranch := strings.CutPrefix(ref, "refs/heads/")
		if !isBranch {
			continue
		}
		out.Branches = append(out.Branches, name)
		if refs[ref] == refs["HEAD"] {
			atHead++
			out.Default = name
		}
	}
	if atHead != 1 {
		out.Default = ""
	}
	return out, nil
}

func (s *RepositoryImportService) head(ctx context.Context, token, owner, repo, branch string) (string, error) {
	refs, err := s.repos.src.Repositories.ListRefs(ctx, token, owner, repo)
	if err != nil {
		return "", repositoryError(err)
	}
	sha := commitOf(refs, branch)
	if sha == "" {
		return "", errNoBranch
	}
	return sha, nil
}

func (s *RepositoryImportService) bundle(ctx context.Context, tenantID, token, owner, repo, sha string) (*repoimport.Bundle, error) {
	b, err := repoimport.Read(func(read func(io.Reader) error) error {
		return s.repos.src.Repositories.GetArchive(ctx, token, owner, repo, sha, read)
	}, tenantID)
	if err != nil {
		return nil, repositoryError(err)
	}
	return b, nil
}

// plan says what applying b would do with each item. known is the repository's import, nil for a new one.
func (s *RepositoryImportService) plan(ctx context.Context, tenantID string, known *RepositoryImport, b *repoimport.Bundle) ([]PlannedItem, error) {
	last := map[string]ImportItem{}
	if known != nil {
		for _, item := range known.Items {
			last[item.key()] = item
		}
	}
	out := make([]PlannedItem, 0, len(b.Items))
	for _, item := range b.Items {
		held, err := s.appliers[item.Kind].Holder(ctx, tenantID, item.Resource.Name)
		if err != nil {
			return nil, fmt.Errorf("look up %s %q: %w", item.Kind, item.Resource.Name, err)
		}
		before, applied := last[item.Kind+"/"+item.Resource.Name]
		label, detail := describeItem(item)
		p := PlannedItem{Kind: item.Kind, Name: item.Resource.Name, Label: label, Detail: detail}
		if p.Problem, err = s.missing(ctx, tenantID, item); err != nil {
			return nil, err
		}
		switch {
		case !held.Exists:
			p.Action = importCreate
		case held.Source != declarative.SourceDeclared:
			p.Action = importTakeOver
		case known == nil || held.UID != declarative.RepositoryUID(known.ID, item.Kind, item.Resource.Name):
			p.Action = importConflict
		case applied && before.Outcome == declarative.OutcomeProjected && before.Generation == item.Resource.Generation():
			p.Action = importUnchanged
		default:
			p.Action = importUpdate
		}
		out = append(out, p)
		delete(last, item.Kind+"/"+item.Resource.Name)
	}
	for _, item := range last {
		if item.ID != "" {
			out = append(out, PlannedItem{Kind: item.Kind, Name: item.Name, Label: item.Name, Action: importDelete})
		}
	}
	slices.SortStableFunc(out, func(a, b PlannedItem) int {
		return slices.Index(importKinds, a.Kind) - slices.Index(importKinds, b.Kind)
	})
	return out, nil
}

// describeItem is the name of an item for people, and the facts that say most about it.
func describeItem(item repoimport.Item) (label, detail string) {
	var facts []string
	switch t := item.Resource.Typed.(type) {
	case *v1.Environment:
		label = t.Spec.DisplayName
		facts = append(facts, t.Spec.SandboxImage)
		if t.Spec.Size.Memory != "" {
			facts = append(facts, t.Spec.Size.CPU+" CPU and "+t.Spec.Size.Memory)
		}
		if n := len(t.Spec.EgressHosts); n > 0 {
			facts = append(facts, fmt.Sprintf("%d hosts", n))
		}
	case *v1.Agent:
		label = t.Spec.DisplayName
		facts = append(facts, t.Spec.Model.Name)
		for _, c := range t.Spec.Connectors {
			var writes []string
			for _, a := range c.Actions {
				if before, ok := strings.CutSuffix(a, ":write"); ok {
					writes = append(writes, before)
				}
			}
			if len(writes) > 0 {
				facts = append(facts, "writes "+strings.Join(writes, " and ")+" of "+c.Connection)
			}
		}
	case *v1.Trigger:
		to := t.Spec.Agent
		if t.Spec.Routing != nil {
			to = "one of " + strings.Join(t.Spec.Routing.Candidates, ", ")
		}
		on := t.Spec.EventType
		if t.Spec.Schedule != nil {
			on = t.Spec.Schedule.CronExpression
		}
		facts = append(facts, on, "starts "+to)
	}
	facts = slices.DeleteFunc(facts, func(f string) bool { return strings.TrimSpace(f) == "" })
	if label == "" {
		label = item.Resource.Name
	}
	return label, strings.Join(facts, ", ")
}

// apply writes b through the services that own its items and notes what became of each. An item that is no longer in b
// is deleted. It goes round again while an item waits for another one.
func (s *RepositoryImportService) apply(ctx context.Context, imp *RepositoryImport, b *repoimport.Bundle, sha string) {
	ctx = observability.WithTenant(ctx, imp.TenantID)
	before := imp.Items
	known := map[string]ImportItem{}
	for _, item := range before {
		known[item.key()] = item
	}
	for round := 1; ; round++ {
		imp.Items, imp.Settled = s.applyRound(ctx, imp, b, known)
		if imp.Settled || round == importRounds || ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(importRoundWait):
		}
	}
	// What a trigger or an agent moves to may have been refused, and what it still uses must stay then.
	complete := imp.Settled && !slices.ContainsFunc(imp.Items, func(i ImportItem) bool { return i.Outcome != declarative.OutcomeProjected })
	removed, settled := s.remove(ctx, imp, before, complete)
	imp.Items = append(imp.Items, removed...)
	imp.Settled = imp.Settled && settled
	now := time.Now().UTC()
	imp.Name, imp.Commit, imp.fingerprint, imp.Error = importName(b, imp.Repository), sha, b.Fingerprint, ""
	imp.Description, imp.Flow = b.Description, b.Flow
	imp.CheckedAt, imp.AppliedAt = &now, &now
}

// applyRound applies each item once. known holds what became of each item before, and is brought up to date.
func (s *RepositoryImportService) applyRound(ctx context.Context, imp *RepositoryImport, b *repoimport.Bundle, known map[string]ImportItem) (items []ImportItem, settled bool) {
	settled = true
	refs := map[string]string{}
	refused := map[string]bool{}
	for _, item := range b.Items {
		out := newImportItem(item)
		s.applyOne(ctx, imp, item, known[out.key()], refs, refused, &out)
		known[out.key()] = out
		switch {
		// An item that was refused a change stays as it was, and what needs it goes on with that.
		case out.ID != "" && item.Kind == declarative.KindEnvironments:
			refs[declarative.RefEnvironment(out.Name)] = out.ID
		case out.ID != "" && item.Kind == declarative.KindAgents:
			refs[declarative.RefAgent(out.Name)] = out.ID
		}
		switch out.Outcome {
		case declarative.OutcomeProjected:
			// A trigger without its source is applied, and no wait changes it.
			settled = settled && (out.Ready || item.Kind != declarative.KindAgents)
		case declarative.OutcomePending, importFailed:
			settled = false
		default:
			refused[out.key()] = out.ID == ""
		}
		items = append(items, out)
	}
	return items, settled
}

// applyOne applies an item and notes in out what became of it. before is what became of it the last time.
func (s *RepositoryImportService) applyOne(ctx context.Context, imp *RepositoryImport, item repoimport.Item, before ImportItem, refs map[string]string, refused map[string]bool, out *ImportItem) {
	out.mayReplace(before.replaces())
	out.Applied = before.applied()
	for _, need := range item.Needs {
		if refused[need] {
			_, name, _ := strings.Cut(need, "/")
			out.ID, out.Outcome, out.Message = before.ID, declarative.OutcomeInvalid, fmt.Sprintf("needs %q, which was not applied", name)
			return
		}
	}
	if item.Kind == declarative.KindAgents && before.Generation == out.Generation && s.wasRemoved(ctx, imp.TenantID, before, out) {
		return
	}
	missing, err := s.missing(ctx, imp.TenantID, item)
	res := declarative.Result{Outcome: declarative.OutcomePending, Message: missing}
	if err == nil && missing == "" {
		res, err = s.applyItem(ctx, imp, item, refs, out.replaces())
	}
	if err != nil {
		s.logger.Error(ctx, "apply an imported item failed", logging.Field{Key: "import_id", Value: imp.ID},
			logging.Field{Key: "kind", Value: item.Kind}, logging.Field{Key: "name", Value: out.Name}, logging.Field{Key: "error", Value: err.Error()})
		res = declarative.Result{Outcome: importFailed, Message: "could not be applied now. The next check tries again"}
	}
	out.ID, out.Outcome, out.Message, out.Ready = res.ID, res.Outcome, res.Message, res.Ready
	switch res.Outcome {
	case declarative.OutcomeProjected:
		out.mayReplace(nil)
		out.Applied = 0
		if out.Ready {
			out.Tries = 0
		}
	case declarative.OutcomeNameConflict:
		held, err := s.appliers[item.Kind].Holder(ctx, imp.TenantID, out.Name)
		out.Replaceable = err == nil && held.Exists && held.Source == declarative.SourceAPI
	default:
		out.ID = before.ID
	}
}

// missing says which connections or sandbox image of the console the item names that do not exist, "" for none. The write
// itself drops a connection it does not find, and the agent would then run without it.
func (s *RepositoryImportService) missing(ctx context.Context, tenantID string, item repoimport.Item) (string, error) {
	var connectors []v1.Connector
	var image string
	switch t := item.Resource.Typed.(type) {
	case *v1.Environment:
		connectors, image = t.Spec.Connectors, t.Spec.SandboxImage
	case *v1.Agent:
		connectors = t.Spec.Connectors
	}
	var out []string
	for _, c := range connectors {
		_, _, ok, err := s.repos.src.Connections.ResolveConnection(ctx, tenantID, c.Connection)
		if err != nil {
			return "", fmt.Errorf("resolve connection %q: %w", c.Connection, err)
		}
		if text := fmt.Sprintf("the connection %q", c.Connection); !ok && !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	if image != "" {
		_, err := s.repos.envs.images.SandboxImage(ctx, tenantID, image)
		if errors.Is(err, ErrNotFound) {
			out = append(out, fmt.Sprintf("the sandbox image %q", image))
		} else if err != nil {
			return "", fmt.Errorf("look up sandbox image %q: %w", image, err)
		}
	}
	if len(out) == 0 {
		return "", nil
	}
	return "needs " + strings.Join(out, " and ") + ", which does not exist here", nil
}

// wasRemoved reports that keelgate removed the agent while it was set up, and notes in out whether it is tried again.
func (s *RepositoryImportService) wasRemoved(ctx context.Context, tenantID string, before ImportItem, out *ImportItem) bool {
	if before.tried {
		*out = before
		return true
	}
	out.Tries = before.Tries
	if before.Outcome != declarative.OutcomeProjected || before.Ready {
		return false
	}
	held, err := s.appliers[out.Kind].Holder(ctx, tenantID, out.Name)
	if err != nil || held.Exists {
		return false
	}
	out.Tries, out.tried = out.Tries+1, true
	out.Outcome, out.Message = importFailed, "The agent was removed while it was set up. The next check tries again."
	if out.Tries >= importTries {
		out.Outcome = declarative.OutcomeInvalid
		out.Message = fmt.Sprintf("The agent was removed while it was set up, %d times. Its model, a scope or a tool it names may not exist.", out.Tries)
	}
	return true
}

func (s *RepositoryImportService) applyItem(ctx context.Context, imp *RepositoryImport, item repoimport.Item, refs map[string]string, takeOver *declarative.TakeOver) (declarative.Result, error) {
	spec, err := item.Resource.SpecJSON()
	if err != nil {
		return declarative.Result{}, fmt.Errorf("encode spec: %w", err)
	}
	limit, err := s.store.FactoryLimit(ctx, imp.TenantID, imp.ID)
	if err != nil {
		return declarative.Result{}, err
	}
	return s.appliers[item.Kind].Apply(ctx, declarative.Item{
		TenantID: imp.TenantID, Namespace: "repository/" + imp.ID, Name: item.Resource.Name,
		UID: declarative.RepositoryUID(imp.ID, item.Kind, item.Resource.Name), Generation: item.Resource.Generation(),
		Spec: spec, Repository: publicHost + "/" + imp.Repository, Refs: refs,
		Import: &declarative.ImportTerms{Ceiling: imp.ceiling, TakeOver: takeOver, StartDisabled: imp.StartDisabled, Limit: limit},
	})
}

// remove deletes the items of before that imp no longer has, the triggers first. One that cannot go yet is returned, so
// that the next apply tries again. Unless the rest is complete, only triggers go.
func (s *RepositoryImportService) remove(ctx context.Context, imp *RepositoryImport, before []ImportItem, complete bool) (left []ImportItem, settled bool) {
	settled = true
	for _, kind := range slices.Backward(importKinds) {
		for _, item := range before {
			if item.Kind != kind || slices.ContainsFunc(imp.Items, func(i ImportItem) bool { return i.key() == item.key() }) {
				continue
			}
			held, err := s.appliers[kind].Holder(ctx, imp.TenantID, item.Name)
			if err == nil && (!held.Exists || held.UID != declarative.RepositoryUID(imp.ID, kind, item.Name)) {
				continue
			}
			if err == nil && !complete && kind != declarative.KindTriggers {
				item.Outcome, item.Message = declarative.OutcomePending, "The repository no longer has this. It is deleted once every other item is applied."
				left = append(left, item)
				continue
			}
			if err == nil {
				err = s.appliers[kind].Delete(ctx, imp.TenantID, item.Name)
			}
			if err == nil {
				continue
			}
			s.logger.Warn(ctx, "delete an item that left its repository failed", logging.Field{Key: "import_id", Value: imp.ID},
				logging.Field{Key: "kind", Value: kind}, logging.Field{Key: "name", Value: item.Name}, logging.Field{Key: "error", Value: err.Error()})
			item.Outcome, item.Message = importFailed, "The repository no longer has this. It could not be deleted yet, and the next check tries again."
			left, settled = append(left, item), false
		}
	}
	return left, settled
}

// Run keeps the imports that follow their branch in step, and finishes the others, until ctx ends.
func (s *RepositoryImportService) Run(ctx context.Context) {
	// A spread start, so replicas do not tick together.
	timer := time.NewTimer(rand.N(importTick)) // #nosec G404 -- jitter is not security-sensitive
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		s.checkExports(ctx)
		s.checkProposals(ctx)
		s.tick(ctx)
		timer.Reset(importTick)
	}
}

func (s *RepositoryImportService) tick(ctx context.Context) {
	for ctx.Err() == nil {
		// No more than run at once, since each is locked from here on.
		due, err := s.store.ClaimDueRepositoryImports(ctx, importCheckEvery, importLease, importsAtOnce)
		if err != nil {
			s.logger.Warn(ctx, "claim the repository imports to check failed", logging.Field{Key: "error", Value: err.Error()})
			return
		}
		var wg sync.WaitGroup
		for i := range due {
			wg.Go(func() {
				defer s.unlock(ctx, &due[i])
				s.sync(observability.WithTenant(ctx, due[i].TenantID), &due[i])
			})
		}
		wg.Wait()
		if len(due) < importsAtOnce {
			return
		}
	}
}

// sync applies the import's branch when it changed, or when something was left to try again. A branch that cannot be
// read leaves every item as it is.
func (s *RepositoryImportService) sync(ctx context.Context, imp *RepositoryImport) {
	if !s.authoring.APIAuthoringEnabled(imp.TenantID) || !s.authoring.Active(imp.TenantID) {
		return
	}
	readCtx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	b, sha, err := s.changed(readCtx, imp)
	if err == nil && b != nil {
		err = s.applyAndSave(ctx, imp, b, sha)
	} else {
		now := time.Now().UTC()
		imp.CheckedAt = &now
		if err != nil {
			s.logger.Warn(ctx, "read the repository of an import failed", logging.Field{Key: "import_id", Value: imp.ID}, logging.Field{Key: "error", Value: err.Error()})
			imp.Error = importProblem(err)
		} else {
			imp.Commit, imp.Error = sha, ""
		}
		err = s.store.SaveRepositoryImport(context.WithoutCancel(ctx), imp)
	}
	if imp.Settled && imp.Error == "" {
		s.forgetRead(imp.ID)
	}
	if err != nil {
		s.logger.Error(ctx, "save a repository import failed", logging.Field{Key: "import_id", Value: imp.ID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

// changed returns what the head of the branch holds, or nil when that is applied already.
func (s *RepositoryImportService) changed(ctx context.Context, imp *RepositoryImport) (*repoimport.Bundle, string, error) {
	owner, repo, ok := parseRepository(imp.Repository)
	if !ok || s.repos.src.Minter == nil {
		return nil, "", errRepositoryNotFound
	}
	minted, err := s.repos.src.Minter.MintNarrowedToken(ctx, imp.TenantID, imp.Connection, map[string]string{"contents": "read"})
	if err != nil {
		return nil, "", fmt.Errorf("mint a token for the repository: %w", err)
	}
	// An import that does not follow its branch only finishes the commit that a person applied.
	sha := imp.Commit
	if imp.Follow || sha == "" {
		if sha, err = s.head(ctx, minted.Token, owner, repo, imp.Branch); err != nil {
			return nil, "", err
		}
	}
	if sha == imp.Commit && imp.Settled {
		return nil, sha, nil
	}
	b, err := s.bundleOnce(ctx, imp, minted.Token, owner, repo, sha)
	if err != nil || b.Fingerprint == imp.fingerprint && imp.Settled {
		return nil, sha, err
	}
	return b, sha, nil
}

// bundleOnce reads a commit of an import, or returns what it held when it was read before.
func (s *RepositoryImportService) bundleOnce(ctx context.Context, imp *RepositoryImport, token, owner, repo, sha string) (*repoimport.Bundle, error) {
	s.readMu.Lock()
	last, ok := s.read[imp.ID]
	s.readMu.Unlock()
	if ok && last.sha == sha {
		return last.bundle, last.err
	}
	b, err := s.bundle(ctx, imp.TenantID, token, owner, repo, sha)
	// Any other error may be gone the next time.
	if err == nil || errors.Is(err, repoimport.ErrInvalid) || errors.Is(err, repoimport.ErrNoFile) {
		s.readMu.Lock()
		if len(s.read) >= maxLastReads {
			clear(s.read)
		}
		s.read[imp.ID] = lastRead{sha: sha, bundle: b, err: err}
		s.readMu.Unlock()
	}
	return b, err
}

// forgetRead drops what was read of an import that is finished or gone.
func (s *RepositoryImportService) forgetRead(id string) {
	s.readMu.Lock()
	defer s.readMu.Unlock()
	delete(s.read, id)
}

// importProblem says for people why a repository could not be imported. What it does not know stays in the log.
func importProblem(err error) string {
	for _, known := range []error{repoimport.ErrInvalid, repoimport.ErrNoFile, errRepositoryNotFound, errNoBranch, errRepositoryImported} {
		if errors.Is(err, known) {
			return problemText(err, known)
		}
	}
	return "GitHub could not be read. The next check tries again."
}

// problemText is the text of err from the known error on, without what was wrapped around it.
func problemText(err, known error) string {
	text := err.Error()
	if i := strings.Index(text, known.Error()); i >= 0 {
		text = text[i:]
	}
	return text
}
