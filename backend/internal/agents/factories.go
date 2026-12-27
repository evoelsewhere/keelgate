package agents

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// Factories.
//
// A factory is a team of agents, with the triggers that start them. Every agent belongs to one: to the import from a
// repository that holds it, to the factory that its row names, or else to General. A trigger belongs to the factories of
// the agents it starts, so it moves with them. Only one that starts no agent names a factory of its own.
//
// General is no row. Nobody can rename or delete it, and a tenant that never made a factory has it already.

// GeneralFactory is the id of the factory of every agent that is in no other one.
const GeneralFactory = "general"

const (
	generalName = "General"
	generalSays = "Agents that are in no other factory."
	// maxFactoryName and maxFactoryDescription are in characters, as those of keelgate.yml.
	maxFactoryName        = 80
	maxFactoryDescription = 200
	// maxFactories caps the factories of a tenant that no repository holds.
	maxFactories = 200
)

var (
	errFactoryName        = fmt.Errorf("a factory needs a name of at most %d characters", maxFactoryName)
	errFactoryDescription = fmt.Errorf("a description has at most %d characters", maxFactoryDescription)
	errFactoryNameTaken   = errors.New("another factory has this name")
	errFactoriesFull      = fmt.Errorf("a tenant has at most %d factories without a repository", maxFactories)
	errFactoryGeneral     = errors.New("the factory General holds what is in no other one. It cannot be changed or deleted")
	errFactoryImported    = errors.New("this factory comes from a repository. Change it there, or disconnect the repository first")
	// ErrUnknownFactory refuses to put an agent into a factory that is not there, or that a repository holds.
	ErrUnknownFactory     = errors.New("there is no such factory to put an agent in. The agents of a factory from a repository are added there")
	errFactoryManager     = errors.New("the factory was not made, because its access could not be set up. Try again")
	errFactoryHoldsAgents = errors.New("this factory still holds agents. Move them, or let them go to General")
)

// Factory is a team of agents and the triggers that start them.
type Factory struct {
	ID          string `json:"id"`
	TenantID    string `json:"-"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// General marks the factory of what is in no other one.
	General bool `json:"general,omitempty"`
	// Flow is how the work goes through the agents, nil when nobody has said it.
	Flow     *repoimport.Flow `json:"flow,omitempty"`
	Agents   []FactoryMember  `json:"agents"`
	Triggers []FactoryMember  `json:"triggers"`
	// Import is the repository that holds the factory, nil for one of the console.
	Import    *RepositoryImport `json:"import,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	// Export is the pull request that puts the factory into a repository, nil without one.
	Export *FactoryExport `json:"export,omitempty"`
	// Proposals are the open pull requests that change an agent or a trigger of a factory from a repository.
	Proposals []FactoryProposal `json:"proposals,omitempty"`
	// Limit is what the agents of the factory may use and cost, nil for no limit.
	Limit *policy.FactoryLimit `json:"limit,omitempty"`
	// Rights are what the caller may do in the factory, by the names of policy.Factory*. They only drive the UI.
	Rights []string `json:"rights,omitempty"`
}

// FactoryMember is an agent or a trigger of a factory.
type FactoryMember struct {
	ID string `json:"id"`
	// Name is the slug of an agent and the name of a trigger, by which a flow calls them.
	Name string `json:"name"`
	// Shared marks a trigger that starts agents of other factories too.
	Shared bool `json:"shared,omitempty"`
}

// FactoryWrite is the body of a create.
type FactoryWrite struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// FactoryChange is the body of an update. A field that is left out stays.
type FactoryChange struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

// factoryColumn is what the row of an agent stores for a factory: nothing for General.
func factoryColumn(id string) string {
	if id = strings.TrimSpace(id); id == GeneralFactory {
		return ""
	}
	return id
}

// memberAgent is a live agent and the factory its row names, "" for none.
type memberAgent struct{ ID, Slug, FactoryID string }

// memberTrigger is a trigger with the agents it can start, and the factory its row names.
type memberTrigger struct {
	ID, Name, FactoryID string
	AgentIDs            []string
}

// factoryStore keeps the factories that no repository holds, and reads who belongs to which.
type factoryStore interface {
	ListRepositoryImports(ctx context.Context, tenantID string) ([]RepositoryImport, error)
	// ListFactories returns the tenant's own factories, without their members.
	ListFactories(ctx context.Context, tenantID string) ([]Factory, error)
	InsertFactory(ctx context.Context, f Factory, createdBy string) error
	// UpdateFactory writes the name and the description. A factory that is gone is ErrNotFound.
	UpdateFactory(ctx context.Context, f Factory) error
	// DeleteFactory deletes the factory. Its agents go to General when release is set, and else it is
	// errFactoryHoldsAgents while it has one.
	DeleteFactory(ctx context.Context, tenantID, id string, release bool) error
	FactoryMembers(ctx context.Context, tenantID string) ([]memberAgent, []memberTrigger, error)
	// FactoryLimitsOf returns the limits of the tenant's factories by their ids.
	FactoryLimitsOf(ctx context.Context, tenantID string) (map[string]*policy.FactoryLimit, error)
	// FactoryExportsOf returns the exports of the tenant's factories by their ids.
	FactoryExportsOf(ctx context.Context, tenantID string) (map[string]*FactoryExport, error)
	// FactoryProposalsOf returns the open proposals by the ids of their factories.
	FactoryProposalsOf(ctx context.Context, tenantID string) (map[string][]FactoryProposal, error)
	SetFactoryLimit(ctx context.Context, f Factory, limit *policy.FactoryLimit, by string) error
	FactoryMonthCost(ctx context.Context, tenantID, factoryID string) (float64, error)
}

// FactoryService reads and writes factories.
type FactoryService struct {
	store     factoryStore
	authz     *Authz
	authoring authoringSwitch
	// scopesChanged is called after a factory came or went.
	scopesChanged func()
	managers      factoryManagers
	// agents and resolver say which agents a limit stops.
	agents   tenantAgents
	resolver *ScopeResolver
}

// factoryManagers makes whoever made a factory its manager, once its scopes are published.
type factoryManagers interface {
	MakeManager(ctx context.Context, tenantID, factoryID, userID string) error
}

// SetManagers installs what gives a new factory its manager. Without it a factory is only for who may write every agent.
func (s *FactoryService) SetManagers(m factoryManagers) { s.managers = m }

// NewFactoryService returns the service. scopesChanged publishes the scopes of factories again.
func NewFactoryService(store factoryStore, authz *Authz, authoring authoringSwitch, scopesChanged func()) *FactoryService {
	return &FactoryService{store: store, authz: authz, authoring: authoring, scopesChanged: scopesChanged}
}

// FactoryScope is a factory with the slugs of its agents, from which its scopes are made.
type FactoryScope struct {
	ID    string
	Slugs []string
}

// List returns the factories that the caller may see by name, those of repositories included. General comes last, and only
// while it holds something.
func (s *FactoryService) List(ctx context.Context, tenantID string) ([]Factory, error) {
	all, err := s.all(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if general := &all[len(all)-1]; len(general.Agents)+len(general.Triggers) == 0 {
		all = all[:len(all)-1]
	}
	seen, err := s.authz.visibleFactories(ctx, all)
	if err != nil {
		return nil, err
	}
	return seen, s.setRights(ctx, seen)
}

// setRights notes on each factory what the caller may do there.
func (s *FactoryService) setRights(ctx context.Context, factories []Factory) error {
	held, err := s.authz.heldScopes(ctx)
	if err != nil {
		return err
	}
	for i := range factories {
		factories[i].Rights = factoryRights(held, factories[i].ID)
	}
	return nil
}

// factoryRights are the rights in the factory that the held scopes bring, by the scopes over everything as well.
func factoryRights(held []string, id string) []string {
	covers := func(scope string) bool { return policy.AnyScopeCovers(held, scope) }
	delegated, autonomous := covers("agents:types:delegated:write"), covers("agents:types:autonomous:write")
	wide := map[string]bool{
		policy.FactoryRead: covers("agents:types:read"), policy.FactoryRun: covers("agents:runs:write"),
		policy.FactoryDelegatedWrite: delegated, policy.FactoryAutonomousWrite: autonomous, policy.FactoryManage: delegated && autonomous,
		policy.FactoryTriggersSwitch: covers("triggers:write"), policy.FactoryTriggersWrite: covers("triggers:write"),
	}
	var out []string
	for _, right := range policy.FactoryManager().Rights {
		if wide[right] || (id != GeneralFactory && covers(policy.FactoryScope(id, right))) {
			out = append(out, right)
		}
	}
	return out
}

// Get returns one factory, General included, or ErrNotFound for one that is not there or that the caller may not see.
func (s *FactoryService) Get(ctx context.Context, tenantID, id string) (*Factory, error) {
	all, err := s.all(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(f Factory) bool { return f.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	seen, err := s.authz.visibleFactories(ctx, all[i:i+1])
	if err != nil {
		return nil, err
	}
	if len(seen) == 0 {
		return nil, ErrNotFound
	}
	return &seen[0], s.setRights(ctx, seen)
}

// all returns every factory with its members, General last.
func (s *FactoryService) all(ctx context.Context, tenantID string) ([]Factory, error) {
	imports, err := s.store.ListRepositoryImports(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	own, err := s.store.ListFactories(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	agents, triggers, err := s.store.FactoryMembers(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]Factory, 0, len(imports)+len(own)+1)
	for i := range imports {
		imp := &imports[i]
		out = append(out, Factory{ID: imp.ID, TenantID: tenantID, Name: imp.Name, Description: imp.Description, Flow: imp.Flow, Import: imp, CreatedAt: imp.CreatedAt})
	}
	for _, f := range own {
		// A disconnect that stopped half way leaves both. The import is the one that counts until it is gone.
		if !slices.ContainsFunc(imports, func(i RepositoryImport) bool { return i.ID == f.ID }) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b Factory) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	out = append(out, Factory{ID: GeneralFactory, TenantID: tenantID, Name: generalName, Description: generalSays, General: true})
	assignMembers(out, agents, triggers)
	limits, err := s.store.FactoryLimitsOf(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	exports, err := s.store.FactoryExportsOf(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	proposals, err := s.store.FactoryProposalsOf(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Limit = limits[out[i].ID]; out[i].Import == nil {
			out[i].Export = exports[out[i].ID]
		} else {
			out[i].Proposals = proposals[out[i].ID]
		}
	}
	return out, nil
}

// assignMembers gives each agent and trigger to its factories. The last of them is General.
func assignMembers(factories []Factory, agents []memberAgent, triggers []memberTrigger) {
	at := map[string]int{}
	for i := range factories {
		factories[i].Agents, factories[i].Triggers = []FactoryMember{}, []FactoryMember{}
		at[factories[i].ID] = i
	}
	general := len(factories) - 1
	of := func(id string) int {
		if i, ok := at[id]; ok {
			return i
		}
		return general
	}
	home := map[string]int{}
	for _, a := range agents {
		i := of(a.FactoryID)
		home[a.ID] = i
		factories[i].Agents = append(factories[i].Agents, FactoryMember{ID: a.ID, Name: a.Slug})
	}
	for _, t := range triggers {
		var in []int
		for _, id := range t.AgentIDs {
			// An agent that was deleted belongs nowhere.
			if i, ok := home[id]; ok && !slices.Contains(in, i) {
				in = append(in, i)
			}
		}
		if len(in) == 0 {
			in = []int{of(t.FactoryID)}
		}
		for _, i := range in {
			factories[i].Triggers = append(factories[i].Triggers, FactoryMember{ID: t.ID, Name: t.Name, Shared: len(in) > 1})
		}
	}
}

// writable refuses a tenant that takes its agents from files.
func (s *FactoryService) writable(tenantID string) error {
	if !s.authoring.APIAuthoringEnabled(tenantID) {
		return declarative.ErrAPIAuthoringDisabled
	}
	return nil
}

// Create makes an empty factory, which its maker manages.
func (s *FactoryService) Create(ctx context.Context, tenantID, by string, body FactoryWrite) (*Factory, error) {
	if err := s.writable(tenantID); err != nil {
		return nil, err
	}
	if err := s.authz.checkFactoryCreate(ctx); err != nil {
		return nil, err
	}
	f := Factory{ID: uuid.NewString(), TenantID: tenantID, Name: body.Name, Description: body.Description, CreatedAt: time.Now().UTC(),
		Agents: []FactoryMember{}, Triggers: []FactoryMember{}}
	if err := f.clean(); err != nil {
		return nil, err
	}
	all, err := s.all(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if len(all) > maxFactories {
		return nil, errFactoriesFull
	}
	if nameTaken(all, f) {
		return nil, errFactoryNameTaken
	}
	if err := s.store.InsertFactory(ctx, f, by); err != nil {
		return nil, err
	}
	if err := s.giveManager(ctx, f, by); err != nil {
		return nil, err
	}
	s.scopesChanged()
	return &f, nil
}

// giveManager makes the maker of the factory its manager. A factory that nobody manages helps nobody who may write no other
// agent, so when it fails the factory goes again. An agent that made it for a person leaves it to who may write every agent.
func (s *FactoryService) giveManager(ctx context.Context, f Factory, by string) error {
	if s.managers == nil || !isPerson(ctx) || policy.DelegationFromContext(ctx) != nil {
		return nil
	}
	err := s.managers.MakeManager(ctx, f.TenantID, f.ID, by)
	if err == nil {
		return nil
	}
	if undoErr := s.store.DeleteFactory(context.WithoutCancel(ctx), f.TenantID, f.ID, true); undoErr != nil {
		err = errors.Join(err, undoErr)
	}
	return fmt.Errorf("%w: %w", errFactoryManager, err)
}

// Update renames or describes a factory that no repository holds.
func (s *FactoryService) Update(ctx context.Context, tenantID, id string, change FactoryChange) (*Factory, error) {
	f, all, err := s.own(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if change.Name != nil {
		f.Name = *change.Name
	}
	if change.Description != nil {
		f.Description = *change.Description
	}
	if err = f.clean(); err != nil {
		return nil, err
	}
	if nameTaken(all, *f) {
		return nil, errFactoryNameTaken
	}
	return f, s.store.UpdateFactory(ctx, *f)
}

// Delete deletes a factory that no repository holds. With release its agents go to General.
func (s *FactoryService) Delete(ctx context.Context, tenantID, id string, release bool) error {
	if _, _, err := s.own(ctx, tenantID, id); err != nil {
		return err
	}
	if err := s.store.DeleteFactory(ctx, tenantID, id, release); err != nil {
		return err
	}
	s.scopesChanged()
	return nil
}

// own returns a factory that a person may change here, beside all of them.
func (s *FactoryService) own(ctx context.Context, tenantID, id string) (*Factory, []Factory, error) {
	if err := s.writable(tenantID); err != nil {
		return nil, nil, err
	}
	if err := s.authz.checkFactoryManage(ctx, id); err != nil {
		return nil, nil, err
	}
	all, err := s.all(ctx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	i := slices.IndexFunc(all, func(f Factory) bool { return f.ID == id })
	switch {
	case i < 0:
		return nil, nil, ErrNotFound
	case all[i].General:
		return nil, nil, errFactoryGeneral
	case all[i].Import != nil:
		return nil, nil, errFactoryImported
	}
	f := all[i]
	return &f, all, nil
}

// clean puts the texts on one line and checks their length.
func (f *Factory) clean() error {
	f.Name, f.Description = strings.Join(strings.Fields(f.Name), " "), strings.Join(strings.Fields(f.Description), " ")
	if f.Name == "" || utf8.RuneCountInString(f.Name) > maxFactoryName {
		return errFactoryName
	}
	if utf8.RuneCountInString(f.Description) > maxFactoryDescription {
		return errFactoryDescription
	}
	return nil
}

func nameTaken(all []Factory, f Factory) bool {
	return slices.ContainsFunc(all, func(other Factory) bool { return other.ID != f.ID && strings.EqualFold(other.Name, f.Name) })
}
