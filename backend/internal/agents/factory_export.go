package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// The way of a factory of the console into a repository.
//
// The files of an export are those that an import reads. A pull request adds them. Once it is merged, the factory becomes an
// import with the same id, so its people, its limit and its history stay, and its agents and triggers follow the repository.

const (
	exportOpen   = "open"
	exportClosed = "closed"
	// exportCheckEvery is how often an open export looks at its pull request.
	exportCheckEvery = time.Minute
)

var (
	errExportOpen       = errors.New("this factory has an open pull request already. Merge it, or stop waiting for it first")
	errExportEmpty      = errors.New("nothing of this factory can be written into a repository")
	errExportBranch     = errors.New("choose the branch to merge into")
	errExportWrite      = errors.New("you may not write to this repository through this connection. It takes contents:write and pulls:write")
	errExportPermission = errors.New("the GitHub App of this connection may not open a pull request there. Give it the permissions Contents: read and write, and Pull requests: read and write, and allow both for the connection")
	errExportOff        = errors.New("this install cannot write to repositories")
)

// errExportOccupied refuses a repository whose files an import would mix with those of the export.
type errExportOccupied string

func (e errExportOccupied) Error() string {
	if name := string(e); name == repoimport.FileName || name == "keelgate.yaml" {
		return "this repository holds a factory already: it has a " + name + ". Choose another one"
	}
	return "the folder holds " + string(e) + " already, which an import would read too. Choose an empty folder"
}

// ExportFile is a file of an export.
type ExportFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// LeftOut is an agent or a trigger that a file cannot hold. It stays in the console as it is.
type LeftOut struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Why  string `json:"why"`
}

// FactoryFiles are the files of a factory.
type FactoryFiles struct {
	Files   []ExportFile `json:"files"`
	LeftOut []LeftOut    `json:"left_out"`
	// Notes say what else changes with the export.
	Notes []string `json:"notes"`

	bundle *repoimport.Bundle
}

// FactoryExport is the pull request that puts a factory into a repository.
type FactoryExport struct {
	FactoryID string `json:"-"`
	TenantID  string `json:"-"`
	// Connection is the one that writes and then reads the repository, which is owner/name, and Branch the one to merge into.
	Connection string `json:"connection"`
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
	Number     int    `json:"number"`
	URL        string `json:"url"`
	// State is open, or closed when it was closed without a merge.
	State string `json:"state"`
	// Error says why the merged factory could not be connected yet, or why the pull request could not be read.
	Error    string         `json:"error,omitempty"`
	OpenedBy ImportApprover `json:"opened_by"`
	OpenedAt time.Time      `json:"opened_at"`

	items   []string
	ceiling []string
}

// FactoryExportRequest says where a factory goes.
type FactoryExportRequest struct {
	Connection string `json:"connection"`
	Repository string `json:"repository"`
	// Branch is the one to merge into.
	Branch string `json:"branch"`
	// Folder holds the agents, triggers and environments, "" for repoimport.DefaultFolder.
	Folder string `json:"folder,omitempty"`
}

// exportStore keeps the exports. A factory has one at most.
type exportStore interface {
	// PutFactoryExport adds the export in the place of a closed one, or is errExportOpen.
	PutFactoryExport(ctx context.Context, e FactoryExport) error
	DeleteFactoryExport(ctx context.Context, tenantID, factoryID string) error
	// SetFactoryExportState notes what became of the pull request.
	SetFactoryExportState(ctx context.Context, e FactoryExport) error
	// ClaimDueFactoryExports returns up to limit open exports that are due, and makes them due again after every.
	ClaimDueFactoryExports(ctx context.Context, every time.Duration, limit int) ([]FactoryExport, error)
}

// repositoryWriter opens pull requests on GitHub.com.
type repositoryWriter interface {
	ProposeChange(ctx context.Context, token, owner, repo string, change ghclient.Change) (ghclient.PullRequest, error)
	GetPullRequest(ctx context.Context, token, owner, repo string, number int) (ghclient.PullRequest, error)
}

// SetExports lets factories go into repositories.
func (s *RepositoryImportService) SetExports(factories *FactoryService, store exportStore, writer repositoryWriter) {
	s.factories, s.exports, s.writer = factories, store, writer
}

// Files returns the files of a factory for who manages it. With connect they are those of a pull request: what another
// repository holds cannot come along then, since the factory is to follow this one.
func (s *RepositoryImportService) Files(ctx context.Context, tenantID, factoryID, folder string, connect bool) (*FactoryFiles, error) {
	if s.factories == nil {
		return nil, errExportOff
	}
	f, _, err := s.factories.own(ctx, tenantID, factoryID)
	if err != nil {
		return nil, err
	}
	w := exportWriter{service: s, factory: f, connect: connect, resources: map[string]repoimport.Resource{}, out: map[string]string{}, files: &FactoryFiles{Files: []ExportFile{}, LeftOut: []LeftOut{}, Notes: []string{}}}
	if err := w.collect(ctx); err != nil {
		return nil, err
	}
	return w.files, w.write(folder)
}

// exportWriter gathers the items of a factory. What it leaves out is in out with the reason, by key.
type exportWriter struct {
	service   *RepositoryImportService
	factory   *Factory
	connect   bool
	resources map[string]repoimport.Resource
	out       map[string]string
	files     *FactoryFiles
}

func (w *exportWriter) leaveOut(kind, name, why string) {
	w.out[repoimport.Key(kind, name)] = why
	w.files.LeftOut = append(w.files.LeftOut, LeftOut{Kind: kind, Name: name, Why: why})
}

// add keeps the item when a file can hold it.
func (w *exportWriter) add(kind string, item declarative.Exported) error {
	if item.Unsaid != "" {
		w.leaveOut(kind, item.Name, item.Unsaid)
		return nil
	}
	r := repoimport.Resource{Kind: kind, Name: item.Name, Spec: item.Spec}
	key := repoimport.Key(kind, item.Name)
	if _, twice := w.resources[key]; twice {
		w.leaveOut(kind, item.Name, "Another one has this name. Rename one of them.")
		return nil
	}
	problem, err := repoimport.CheckResource(r)
	if err != nil {
		return err
	}
	switch {
	case strings.Contains(problem, "metadata.name"):
		w.leaveOut(kind, item.Name, "In a file a name has small letters, digits and hyphens only, and at most 63 of them. Rename it first.")
	case problem != "":
		w.leaveOut(kind, item.Name, "A file cannot hold it: "+problem)
	default:
		w.resources[key] = r
	}
	return nil
}

func (w *exportWriter) collect(ctx context.Context) error {
	for _, member := range w.factory.Agents {
		if err := w.agent(ctx, member); err != nil {
			return err
		}
	}
	for _, member := range w.factory.Triggers {
		if member.Shared {
			w.leaveOut(declarative.KindTriggers, member.Name, "It starts agents of other factories too.")
			continue
		}
		item, err := w.service.appliers[declarative.KindTriggers].Export(ctx, w.factory.TenantID, member.ID)
		if errors.Is(err, declarative.ErrNoItem) {
			continue // It was deleted meanwhile.
		}
		if err != nil {
			return fmt.Errorf("export trigger %q: %w", member.Name, err)
		}
		if item.Unsaid == "" {
			item.Unsaid = w.startsNothing(item.Spec)
		}
		if err = w.add(declarative.KindTriggers, item); err != nil {
			return err
		}
	}
	return nil
}

// startsNothing says that the trigger starts an agent that was left out, "" for none.
func (w *exportWriter) startsNothing(spec json.RawMessage) string {
	for _, slug := range triggerAgents(spec) {
		if _, held := w.resources[repoimport.Key(declarative.KindAgents, slug)]; !held {
			return fmt.Sprintf("It starts %q, which is left out.", slug)
		}
	}
	return ""
}

func triggerAgents(raw json.RawMessage) []string {
	var spec struct {
		Agent   string `json:"agent"`
		Routing struct {
			Candidates []string `json:"candidates"`
		} `json:"routing"`
	}
	_ = json.Unmarshal(raw, &spec)
	if spec.Agent != "" {
		return []string{spec.Agent}
	}
	return spec.Routing.Candidates
}

// agent adds an agent with the environments it runs in.
func (w *exportWriter) agent(ctx context.Context, member FactoryMember) error {
	s := w.service
	item, err := s.appliers[declarative.KindAgents].Export(ctx, w.factory.TenantID, member.ID)
	if errors.Is(err, declarative.ErrNoItem) {
		return nil // It was deleted meanwhile.
	}
	if err != nil {
		return fmt.Errorf("export agent %q: %w", member.Name, err)
	}
	var environments []declarative.Exported
	for _, id := range item.Environments {
		env, envErr := s.appliers[declarative.KindEnvironments].Export(ctx, w.factory.TenantID, id)
		if envErr != nil {
			return fmt.Errorf("export an environment of agent %q: %w", member.Name, envErr)
		}
		held, envErr := s.appliers[declarative.KindEnvironments].Holder(ctx, w.factory.TenantID, env.Name)
		if envErr != nil {
			return fmt.Errorf("look up environment %q: %w", env.Name, envErr)
		}
		if w.connect && held.Source == declarative.SourceDeclared {
			item.Unsaid = fmt.Sprintf("It runs in the environment %q, which another repository or a file holds. Give it one of the console first.", env.Name)
		}
		environments = append(environments, env)
	}
	if item.Unsaid == "" {
		for _, env := range environments {
			if _, known := w.resources[repoimport.Key(declarative.KindEnvironments, env.Name)]; known {
				continue
			}
			if err = w.add(declarative.KindEnvironments, env); err != nil {
				return err
			}
			if why := w.out[repoimport.Key(declarative.KindEnvironments, env.Name)]; why != "" {
				item.Unsaid = fmt.Sprintf("It runs in the environment %q, which is left out.", env.Name)
			}
		}
	}
	return w.add(declarative.KindAgents, item)
}

// write makes the files, and drops a flow that names what is left out.
func (w *exportWriter) write(folder string) error {
	if len(w.resources) == 0 {
		return errExportEmpty
	}
	var items []repoimport.Resource
	for _, key := range slices.Sorted(maps.Keys(w.resources)) {
		items = append(items, w.resources[key])
	}
	file := repoimport.File{Name: w.factory.Name, Description: w.factory.Description, Flow: w.factory.Flow}
	files, bundle, err := repoimport.Write(file, folder, items)
	if err != nil && file.Flow != nil {
		file.Flow = nil
		if files, bundle, err = repoimport.Write(file, folder, items); err == nil {
			w.files.Notes = append(w.files.Notes, "The flow is left out, since it names something that the files do not hold. The page then draws the steps from the triggers.")
		}
	}
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		w.files.Files = append(w.files.Files, ExportFile{Path: name, Content: string(files[name])})
	}
	w.files.bundle = bundle
	if w.connect && slices.ContainsFunc(items, func(r repoimport.Resource) bool { return r.Kind == declarative.KindEnvironments }) {
		w.files.Notes = append(w.files.Notes, "The environments follow the repository too, also for agents of other factories that run in them.")
	}
	return nil
}

// OpenExport opens the pull request that puts the factory into a repository. The caller has to be allowed to import what it
// holds, and to write to the repository through the connection.
func (s *RepositoryImportService) OpenExport(ctx context.Context, tenantID, factoryID string, by ImportApprover, req FactoryExportRequest) (*FactoryExport, error) {
	if s.writer == nil {
		return nil, errExportOff
	}
	if req.Connection == "" {
		return nil, errImportConnection
	}
	if req.Branch = strings.TrimSpace(req.Branch); req.Branch == "" {
		return nil, errExportBranch
	}
	owner, repo, ok := parseRepository(req.Repository)
	if !ok {
		return nil, errRepositoryNotFound
	}
	folder, err := repoimport.CleanFolder(req.Folder)
	if err != nil {
		return nil, err
	}
	files, err := s.Files(ctx, tenantID, factoryID, folder, true)
	if err != nil {
		return nil, err
	}
	ceiling, err := s.approve(ctx, tenantID, factoryID, files.bundle, nil)
	if err != nil {
		return nil, err
	}
	imports, err := s.store.ListRepositoryImports(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(imports, func(i RepositoryImport) bool { return strings.EqualFold(i.Repository, owner+"/"+repo) }) {
		return nil, errRepositoryImported
	}
	ctx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	base, err := s.emptyBase(ctx, tenantID, owner, repo, folder, req)
	if err != nil {
		return nil, err
	}
	change := ghclient.Change{
		Base: req.Branch, Commit: base, Branch: "keelgate-factory-" + uuid.NewString()[:8],
		Title: "Add the factory " + files.bundle.Name, Body: exportBody(files, by), Files: map[string][]byte{},
	}
	for _, file := range files.Files {
		change.Files[file.Path] = []byte(file.Content)
	}
	pr, err := s.propose(ctx, tenantID, req.Connection, owner, repo, change)
	if err != nil {
		return nil, err
	}
	out := FactoryExport{
		FactoryID: factoryID, TenantID: tenantID, Connection: req.Connection, Repository: owner + "/" + repo, Branch: req.Branch, Number: pr.Number,
		URL: pr.URL, State: exportOpen, OpenedBy: by, OpenedAt: time.Now().UTC(), ceiling: ceiling, items: []string{},
	}
	for _, item := range files.bundle.Items {
		out.items = append(out.items, repoimport.Key(item.Kind, item.Resource.Name))
	}
	return &out, s.exports.PutFactoryExport(context.WithoutCancel(ctx), out)
}

// emptyBase returns the head of the branch after the checks that the caller may write to the repository, and that nothing in it
// stands in the way.
func (s *RepositoryImportService) emptyBase(ctx context.Context, tenantID, owner, repo, folder string, req FactoryExportRequest) (string, error) {
	token, err := s.repos.connectionToken(ctx, tenantID, req.Connection, owner, repo)
	if err != nil {
		return "", err
	}
	for _, action := range []string{platformconns.ActionGitHubContentsWrite, platformconns.ActionGitHubPullsWrite} {
		allowed, checkErr := s.repos.mayUse(ctx, req.Connection, repo, action)
		if checkErr != nil {
			return "", checkErr
		}
		if !allowed {
			return "", errExportWrite
		}
	}
	refs, err := s.repos.src.Repositories.ListRefs(ctx, token, owner, repo)
	if err != nil {
		return "", repositoryError(err)
	}
	base := refs["refs/heads/"+req.Branch]
	if base == "" {
		return "", errNoBranch
	}
	found, err := repoimport.Occupied(func(read func(io.Reader) error) error {
		return s.repos.src.Repositories.GetArchive(ctx, token, owner, repo, base, read)
	}, folder)
	if err != nil {
		return "", repositoryError(err)
	}
	if found != "" {
		return "", errExportOccupied(found)
	}
	return base, nil
}

// propose opens the pull request with a token of the connection that may do that and no more.
func (s *RepositoryImportService) propose(ctx context.Context, tenantID, connection, owner, repo string, change ghclient.Change) (ghclient.PullRequest, error) {
	minted, err := s.repos.src.Minter.MintNarrowedToken(ctx, tenantID, connection, map[string]string{"contents": "write", "pull_requests": "write"})
	if errors.Is(err, egressgateway.ErrUnavailable) {
		return ghclient.PullRequest{}, fmt.Errorf("mint a token for the repository: %w", err)
	}
	if err != nil {
		s.logger.Warn(ctx, "a connection gives no token that opens pull requests", logging.Field{Key: "tenant_id", Value: tenantID})
		return ghclient.PullRequest{}, fmt.Errorf("%w: %w", errExportPermission, err)
	}
	pr, err := s.writer.ProposeChange(ctx, minted.Token, owner, repo, change)
	if status, ok := errors.AsType[*ghclient.StatusError](err); ok && (status.Code == 403 || status.Code == 404) && !errors.Is(err, ghclient.ErrRateLimited) {
		s.logger.Warn(ctx, "GitHub refused to open a pull request", logging.Field{Key: "tenant_id", Value: tenantID}, logging.Field{Key: "status", Value: status.Code})
		return pr, fmt.Errorf("%w: %w", errExportPermission, err)
	}
	return pr, err
}

func exportBody(files *FactoryFiles, by ImportApprover) string {
	var b strings.Builder
	b.WriteString("This adds the agents, triggers and environments of a factory. Once it is merged, the factory follows this branch and is changed here, by pull request.\n")
	if by.Name != "" {
		fmt.Fprintf(&b, "\nOpened from the console by %s.\n", by.Name)
	}
	if len(files.LeftOut) > 0 {
		b.WriteString("\nThese stay in the console:\n\n")
		for _, l := range files.LeftOut {
			fmt.Fprintf(&b, "- %s `%s`: %s\n", strings.TrimSuffix(l.Kind, "s"), l.Name, l.Why)
		}
	}
	return b.String()
}

// CancelExport forgets the pull request of a factory, which stays open on GitHub.
func (s *RepositoryImportService) CancelExport(ctx context.Context, tenantID, factoryID string) error {
	if s.exports == nil {
		return errExportOff
	}
	if _, _, err := s.factories.own(ctx, tenantID, factoryID); err != nil {
		return err
	}
	return s.exports.DeleteFactoryExport(ctx, tenantID, factoryID)
}

// checkExports looks at the pull requests that are due.
func (s *RepositoryImportService) checkExports(ctx context.Context) {
	if s.exports == nil || s.writer == nil {
		return
	}
	due, err := s.exports.ClaimDueFactoryExports(ctx, exportCheckEvery, importsAtOnce)
	if err != nil {
		s.logger.Warn(ctx, "claim the factory exports to check failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, e := range due {
		s.checkExport(observability.WithTenant(ctx, e.TenantID), e)
	}
}

// checkExport connects a factory whose pull request was merged.
func (s *RepositoryImportService) checkExport(ctx context.Context, e FactoryExport) {
	if !s.authoring.APIAuthoringEnabled(e.TenantID) || !s.authoring.Active(e.TenantID) {
		return
	}
	readCtx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	was := e
	pr, err := s.pullRequest(readCtx, e)
	switch {
	case err == nil && pr.Merged:
		if err = s.connect(ctx, e); err == nil {
			return
		}
	case err == nil && pr.State == exportClosed:
		e.State = exportClosed
	}
	e.Error = ""
	if err != nil {
		s.logger.Warn(ctx, "check the pull request of a factory failed", logging.Field{Key: "factory_id", Value: e.FactoryID}, logging.Field{Key: "error", Value: err.Error()})
		e.Error = importProblem(err)
	}
	if e.State == was.State && e.Error == was.Error {
		return
	}
	if err = s.exports.SetFactoryExportState(ctx, e); err != nil {
		s.logger.Error(ctx, "save a factory export failed", logging.Field{Key: "factory_id", Value: e.FactoryID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

func (s *RepositoryImportService) pullRequest(ctx context.Context, e FactoryExport) (ghclient.PullRequest, error) {
	owner, repo, _ := parseRepository(e.Repository)
	minted, err := s.repos.src.Minter.MintNarrowedToken(ctx, e.TenantID, e.Connection, map[string]string{"pull_requests": "read"})
	if err != nil {
		return ghclient.PullRequest{}, fmt.Errorf("mint a token for the repository: %w", err)
	}
	return s.writer.GetPullRequest(ctx, minted.Token, owner, repo, e.Number)
}

// connect makes the factory an import with its id. The import may take over what the pull request held, and nothing else that
// happens to have a name of the repository. Its bounds are the scopes of the person who opened the pull request.
func (s *RepositoryImportService) connect(ctx context.Context, e FactoryExport) error {
	readCtx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	owner, repo, _ := parseRepository(e.Repository)
	minted, err := s.repos.src.Minter.MintNarrowedToken(readCtx, e.TenantID, e.Connection, map[string]string{"contents": "read"})
	if err != nil {
		return fmt.Errorf("mint a token for the repository: %w", err)
	}
	sha, err := s.head(readCtx, minted.Token, owner, repo, e.Branch)
	if err != nil {
		return err
	}
	b, err := s.bundle(readCtx, e.TenantID, minted.Token, owner, repo, sha)
	if err != nil {
		return err
	}
	imp := &RepositoryImport{
		ID: e.FactoryID, TenantID: e.TenantID, Name: importName(b, e.Repository), Connection: e.Connection, Repository: e.Repository, Branch: e.Branch,
		Follow: true, StartDisabled: true, ApprovedBy: e.OpenedBy, ApprovedAt: e.OpenedAt, CreatedAt: time.Now().UTC(), ceiling: e.ceiling, version: 1,
	}
	for _, item := range b.Items {
		next := newImportItem(item)
		if slices.Contains(e.items, next.key()) {
			next.Outcome, next.TakeOver = declarative.OutcomePending, true
			imp.Items = append(imp.Items, next)
		}
	}
	if err = s.store.InsertRepositoryImport(ctx, *imp, importLease); err != nil {
		return err
	}
	defer s.unlock(ctx, imp)
	if err = s.exports.DeleteFactoryExport(ctx, e.TenantID, e.FactoryID); err != nil {
		s.logger.Error(ctx, "forget a merged factory export failed", logging.Field{Key: "factory_id", Value: e.FactoryID}, logging.Field{Key: "error", Value: err.Error()})
	}
	return s.applyAndSave(ctx, imp, b, sha)
}
