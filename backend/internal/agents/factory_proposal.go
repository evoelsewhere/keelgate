package agents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// Changes to a factory that comes from a repository.
//
// A person edits an agent or a trigger in the form of the console. The change goes into the file that holds it, by a pull
// request. Nothing changes here until it is merged and synced, and what it may bring is bounded by the ceiling of the import, as
// for a change that somebody writes by hand.

const (
	// proposalCheckEvery is how often an open proposal looks at its pull request.
	proposalCheckEvery = 2 * time.Minute
	// maxProposals caps the open proposals of a factory.
	maxProposals     = 50
	maxProposalTitle = 120
)

var (
	errProposalKind  = errors.New("only an agent or a trigger can be changed this way")
	errProposalTitle = fmt.Errorf("a title has at most %d characters", maxProposalTitle)
	errProposalsFull = fmt.Errorf("this factory has %d open proposals. Merge or close some first", maxProposals)
	errProposalGone  = errors.New("the repository no longer holds this. Sync the factory first")
)

// errProposalInvalid says why a file cannot say the change.
type errProposalInvalid string

func (e errProposalInvalid) Error() string { return string(e) }

// errFileMoved refuses a change of something that the branch holds in another way than it is applied here.
type errFileMoved struct{ path, url string }

func (e *errFileMoved) Error() string {
	return e.path + " says something else about this in the branch than what is applied here"
}

// FactoryProposal is an open pull request that changes an agent or a trigger of a factory from a repository.
type FactoryProposal struct {
	ID        string `json:"id"`
	TenantID  string `json:"-"`
	FactoryID string `json:"-"`
	// Kind is agents or triggers, and Name the slug of the agent or the name of the trigger.
	Kind     string         `json:"kind"`
	Name     string         `json:"name"`
	Title    string         `json:"title"`
	Number   int            `json:"number"`
	URL      string         `json:"url"`
	OpenedBy ImportApprover `json:"opened_by"`
	OpenedAt time.Time      `json:"opened_at"`
}

// FactoryProposalRequest changes one item of a factory.
type FactoryProposalRequest struct {
	Kind string `json:"kind"`
	// ItemID is the id of the agent or the trigger.
	ItemID string `json:"item_id"`
	// Change is the update as the API of the agent or the trigger takes it.
	Change json.RawMessage `json:"change"`
	// Title is that of the pull request, "" for one that names the item.
	Title string `json:"title,omitempty"`
	// OnTop agrees to a change of something that moved on in the branch. What changed there stays.
	OnTop bool `json:"on_top,omitempty"`
}

// proposalStore keeps the open proposals.
type proposalStore interface {
	CountFactoryProposals(ctx context.Context, tenantID, factoryID string) (int, error)
	InsertFactoryProposal(ctx context.Context, p FactoryProposal) error
	DeleteFactoryProposal(ctx context.Context, tenantID, id string) error
	// ClaimDueFactoryProposals returns up to limit proposals that are due, and makes them due again after every.
	ClaimDueFactoryProposals(ctx context.Context, every time.Duration, limit int) ([]FactoryProposal, error)
}

// Propose opens a pull request that changes an agent or a trigger in the file that holds it. The caller has to be allowed to
// write the item, and to write to the repository through the connection of the import.
func (s *RepositoryImportService) Propose(ctx context.Context, tenantID, factoryID string, by ImportApprover, req FactoryProposalRequest) (*FactoryProposal, error) {
	if s.writer == nil || s.proposals == nil {
		return nil, errExportOff
	}
	if err := req.clean(); err != nil {
		return nil, err
	}
	imp, item, err := s.proposable(ctx, tenantID, factoryID, req)
	if err != nil {
		return nil, err
	}
	changed, err := s.changedItem(ctx, imp, item, req)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	change, err := s.fileChange(ctx, imp, item, changed, req.OnTop)
	if err != nil {
		return nil, err
	}
	change.Title = cmp.Or(req.Title, "Change the "+strings.TrimSuffix(item.Kind, "s")+" "+item.Name)
	change.Branch, change.Body = "keelgate-"+item.Name+"-"+uuid.NewString()[:8], proposalBody(item, by)
	owner, repo, _ := parseRepository(imp.Repository)
	pr, err := s.propose(ctx, tenantID, imp.Connection, owner, repo, *change)
	if err != nil {
		return nil, err
	}
	out := FactoryProposal{
		ID: uuid.NewString(), TenantID: tenantID, FactoryID: factoryID, Kind: item.Kind, Name: item.Name, Title: change.Title,
		Number: pr.Number, URL: pr.URL, OpenedBy: by, OpenedAt: time.Now().UTC(),
	}
	return &out, s.proposals.InsertFactoryProposal(context.WithoutCancel(ctx), out)
}

func (r *FactoryProposalRequest) clean() error {
	if r.Kind != declarative.KindAgents && r.Kind != declarative.KindTriggers {
		return errProposalKind
	}
	if r.Title = strings.Join(strings.Fields(r.Title), " "); len([]rune(r.Title)) > maxProposalTitle {
		return errProposalTitle
	}
	return nil
}

// proposable returns the import and its item, once the caller may write the item and there is room for a proposal. That is
// checked before the pull request, which would stay without its row.
func (s *RepositoryImportService) proposable(ctx context.Context, tenantID, factoryID string, req FactoryProposalRequest) (*RepositoryImport, ImportItem, error) {
	imp, err := s.store.GetRepositoryImport(ctx, tenantID, factoryID)
	if err != nil {
		return nil, ImportItem{}, err
	}
	i := slices.IndexFunc(imp.Items, func(i ImportItem) bool { return i.Kind == req.Kind && i.ID == req.ItemID && i.ID != "" })
	if i < 0 {
		return nil, ImportItem{}, ErrNotFound
	}
	if err = s.mayPropose(ctx, imp, imp.Items[i]); err != nil {
		return nil, ImportItem{}, err
	}
	open, err := s.proposals.CountFactoryProposals(ctx, tenantID, factoryID)
	if err == nil && open >= maxProposals {
		err = errProposalsFull
	}
	return imp, imp.Items[i], err
}

// changedItem asks the service that owns the item what the change makes of its resource.
func (s *RepositoryImportService) changedItem(ctx context.Context, imp *RepositoryImport, item ImportItem, req FactoryProposalRequest) (declarative.Changed, error) {
	changed, err := s.appliers[req.Kind].Change(ctx, imp.TenantID, req.ItemID, declarative.Change{Request: req.Change, Agents: agentNames(imp)})
	switch {
	case errors.Is(err, declarative.ErrNoItem):
		return changed, ErrNotFound
	case err != nil:
		return changed, fmt.Errorf("change %s %q: %w", item.Kind, item.Name, err)
	case changed.Problem != "":
		return changed, errProposalInvalid(changed.Problem)
	}
	return changed, nil
}

// agentNames are the slugs of the import's agents by id, which its triggers may start.
func agentNames(imp *RepositoryImport) map[string]string {
	out := map[string]string{}
	for _, i := range imp.Items {
		if i.Kind == declarative.KindAgents && i.ID != "" {
			out[i.ID] = i.Name
		}
	}
	return out
}

// mayPropose refuses a caller who may not write the item in its factory.
func (s *RepositoryImportService) mayPropose(ctx context.Context, imp *RepositoryImport, item ImportItem) error {
	held, err := s.callers.CallerEffectiveScopes(ctx, callerBearerFromContext(ctx))
	if err != nil {
		return fmt.Errorf("resolve caller scopes: %w", err)
	}
	if policy.AnyScopeCovers(held, item.writeScope()) || policy.AnyScopeCovers(held, policy.FactoryScope(imp.ID, item.factoryRight())) {
		return nil
	}
	return fmt.Errorf("%w: it needs %s", errImportScopes, item.writeScope())
}

// fileChange reads the head of the branch and writes the change into the file that holds the item.
func (s *RepositoryImportService) fileChange(ctx context.Context, imp *RepositoryImport, item ImportItem, changed declarative.Changed, onTop bool) (*ghclient.Change, error) {
	owner, repo, ok := parseRepository(imp.Repository)
	if !ok {
		return nil, errRepositoryNotFound
	}
	token, err := s.writeAccess(ctx, imp.TenantID, imp.Connection, owner, repo)
	if err != nil {
		return nil, err
	}
	branch := imp.Branch
	if branch == "" {
		if branch, err = s.writer.DefaultBranch(ctx, token, owner, repo); err != nil {
			return nil, repositoryError(err)
		}
	}
	refs, err := s.repos.src.Repositories.ListRefs(ctx, token, owner, repo)
	if err != nil {
		return nil, repositoryError(err)
	}
	head := refs["refs/heads/"+branch]
	if head == "" {
		return nil, errNoBranch
	}
	source, err := repoimport.ReadSource(func(read func(io.Reader) error) error {
		return s.repos.src.Repositories.GetArchive(ctx, token, owner, repo, head, read)
	})
	if err != nil {
		return nil, repositoryError(err)
	}
	generation, err := source.GenerationOf(item.Kind, item.Name)
	if errors.Is(err, repoimport.ErrNoResource) {
		return nil, errProposalGone
	}
	if err != nil {
		return nil, err
	}
	path, content, err := source.Edit(item.Kind, item.Name, changed.Before.Spec, changed.After.Spec)
	if errors.Is(err, repoimport.ErrNoResource) {
		return nil, errProposalGone
	}
	if err != nil {
		return nil, err
	}
	if generation != item.Generation && !onTop {
		return nil, &errFileMoved{path: path, url: "https://" + publicHost + "/" + owner + "/" + repo + "/commits/" + branch + "/" + path}
	}
	return &ghclient.Change{Base: branch, Commit: head, Files: map[string][]byte{path: content}}, nil
}

func proposalBody(item ImportItem, by ImportApprover) string {
	body := fmt.Sprintf("Changes the %s `%s`. It is applied once this is merged and the factory syncs.\n", strings.TrimSuffix(item.Kind, "s"), item.Name)
	if by.Name != "" {
		body += fmt.Sprintf("\nProposed from the console by %s.\n", by.Name)
	}
	return body
}

// writeAccess returns a token that reads the repository, after the checks that the caller may read it and write to it.
func (s *RepositoryImportService) writeAccess(ctx context.Context, tenantID, connection, owner, repo string) (string, error) {
	token, err := s.repos.connectionToken(ctx, tenantID, connection, owner, repo)
	if err != nil {
		return "", err
	}
	for _, action := range []string{platformconns.ActionGitHubContentsWrite, platformconns.ActionGitHubPullsWrite} {
		allowed, checkErr := s.repos.mayUse(ctx, connection, repo, action)
		if checkErr != nil {
			return "", checkErr
		}
		if !allowed {
			return "", errExportWrite
		}
	}
	return token, nil
}

// checkProposals forgets the proposals whose pull request was merged or closed. The sync brings what was merged.
func (s *RepositoryImportService) checkProposals(ctx context.Context) {
	if s.proposals == nil || s.writer == nil {
		return
	}
	due, err := s.proposals.ClaimDueFactoryProposals(ctx, proposalCheckEvery, 4*importsAtOnce)
	if err != nil {
		s.logger.Warn(ctx, "claim the factory proposals to check failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, p := range due {
		if err := s.checkProposal(observability.WithTenant(ctx, p.TenantID), p); err != nil {
			s.logger.Warn(ctx, "check the pull request of a proposal failed", logging.Field{Key: "proposal_id", Value: p.ID}, logging.Field{Key: "error", Value: err.Error()})
		}
	}
}

func (s *RepositoryImportService) checkProposal(ctx context.Context, p FactoryProposal) error {
	imp, err := s.store.GetRepositoryImport(ctx, p.TenantID, p.FactoryID)
	if errors.Is(err, ErrNotFound) {
		return s.proposals.DeleteFactoryProposal(ctx, p.TenantID, p.ID) // The repository was disconnected.
	}
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	pr, err := s.pullRequest(ctx, imp.TenantID, imp.Connection, imp.Repository, p.Number)
	if err != nil || pr.State == exportOpen {
		return err
	}
	return s.proposals.DeleteFactoryProposal(ctx, p.TenantID, p.ID)
}
