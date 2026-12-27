package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/suggest"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// Suggestions from a repository.
//
// A repository is read in one of two ways. Without a connection it is read anonymously, so only a public one can be
// read. Through a GitHub connection, the person who asks must hold the connection's read scope for the repository's
// metadata (the egress gateway checks it while it lists the repositories) and for its contents (checked here), and the
// repository must be one the installation lists. Nothing of a repository is answered before all of it holds.

const (
	suggestionTimeout = 45 * time.Second
	// suggestionsAtOnce bounds the repositories that are read at once: each may be a large download.
	suggestionsAtOnce = 4
	maxBranch         = 200
	maxFolder         = 200
	publicHost        = "github.com"
)

var (
	errRepositoryForbidden = errors.New("you may not read this repository through this connection")
	errRepositoryNotFound  = errors.New("the repository was not found. A private one is read through a GitHub connection")
	errNoBranch            = errors.New("the repository has no such branch or tag")
	errSuggestionsBusy     = errors.New("other repositories are being read; try again in a moment")
)

var repositoryName = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9-]{0,38})/([A-Za-z0-9._-]{1,100})$`)

// repositoryReader reads a repository of GitHub.com. token is "" for a public one.
type repositoryReader interface {
	ListRefs(ctx context.Context, token, owner, repo string) (map[string]string, error)
	GetArchive(ctx context.Context, token, owner, repo, sha string, read func(io.Reader) error) error
}

// contentsMinter mints a token of a connection, narrowed to permissions.
type contentsMinter interface {
	MintNarrowedToken(ctx context.Context, tenantID, connection string, permissions map[string]string) (egressgateway.Token, error)
}

// contentsChecker asks whether the caller holds a scope.
type contentsChecker interface {
	Check(ctx context.Context, input policy.CheckInput) (policy.Result, error)
}

// SuggestionSources is what suggestions read.
type SuggestionSources struct {
	Repositories repositoryReader
	// Connections is the connection catalog of connections.json.
	Connections *ConnectionCatalog
	// Lister and Minter are the egress gateway. Nil reads public repositories only.
	Lister connectionResourceLister
	Minter contentsMinter
	Policy contentsChecker
}

// SuggestionService suggests an image, software and a size from the files of a project. It saves nothing.
type SuggestionService struct {
	envs   *EnvironmentService
	src    SuggestionSources
	busy   chan struct{}
	logger logging.Logger
}

// NewSuggestionService returns the service of the suggestions.
func NewSuggestionService(envs *EnvironmentService, src SuggestionSources, logger logging.Logger) *SuggestionService {
	return &SuggestionService{envs: envs, src: src, busy: make(chan struct{}, suggestionsAtOnce), logger: logger}
}

// SuggestionFile is a file a person dropped.
type SuggestionFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// SuggestionRequest asks for a repository or for dropped files.
type SuggestionRequest struct {
	// Repository is owner/name, or its address on github.com.
	Repository string `json:"repository,omitempty"`
	// Branch is a branch or a tag, "" for the default branch.
	Branch string `json:"branch,omitempty"`
	// Folder is looked at besides the root, "" for the root alone.
	Folder string `json:"folder,omitempty"`
	// Connection is the GitHub connection a private repository is read through.
	Connection string           `json:"connection,omitempty"`
	Files      []SuggestionFile `json:"files,omitempty"`
}

// Suggest answers a request of the tenant's person whose claims and token ctx holds.
func (s *SuggestionService) Suggest(ctx context.Context, tenantID string, req SuggestionRequest) (suggest.Result, error) {
	var none suggest.Result
	var files []suggest.File
	switch {
	case (req.Repository == "") == (len(req.Files) == 0):
		return none, invalidField("repository", "give a repository or files, not both")
	case req.Repository != "":
		var err error
		if files, err = s.read(ctx, tenantID, req); err != nil {
			return none, err
		}
	case len(req.Files) > suggest.MaxFiles:
		return none, invalidField("files", "drop at most 40 files")
	default:
		for _, f := range req.Files {
			name := path.Base(strings.ReplaceAll(f.Name, `\`, "/"))
			if name == "devcontainer.json" {
				name = ".devcontainer.json"
			}
			files = append(files, suggest.File{Path: name, Data: []byte(f.Content)})
		}
	}
	catalog, err := s.envs.tenantCatalog(ctx, tenantID)
	if err != nil {
		return none, err
	}
	return suggest.Analyze(suggest.Input{
		Files: files, Catalog: catalog, Disabled: s.envs.softwarePolicy().Disabled, ImageName: templateImage,
	}), nil
}

// parseRepository takes owner/name, or its address on github.com.
func parseRepository(repository string) (owner, name string, ok bool) {
	r := strings.TrimSpace(repository)
	r = strings.TrimPrefix(strings.TrimPrefix(r, "https://"), publicHost+"/")
	r = strings.TrimSuffix(strings.TrimSuffix(r, "/"), ".git")
	m := repositoryName.FindStringSubmatch(r)
	if m == nil || m[2] == "." || m[2] == ".." {
		return "", "", false
	}
	return m[1], m[2], true
}

func plainText(s string, limit int) bool {
	return len(s) <= limit && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// parseSuggestionSource is the repository, folder and branch of a request, each checked.
func parseSuggestionSource(req SuggestionRequest) (owner, repo, folder, branch string, err error) {
	owner, repo, ok := parseRepository(req.Repository)
	if !ok {
		return "", "", "", "", invalidField("repository", "give a repository of github.com as owner/name")
	}
	folder = strings.Trim(strings.TrimSpace(req.Folder), "/")
	if folder != "" && (!plainText(folder, maxFolder) || path.Clean(folder) != folder || folder == ".." || strings.HasPrefix(folder, "../")) {
		return "", "", "", "", invalidField("folder", "give a folder of the repository, such as apps/web")
	}
	branch = strings.TrimSpace(req.Branch)
	if !plainText(branch, maxBranch) {
		return "", "", "", "", invalidField("branch", "give the name of a branch or a tag")
	}
	return owner, repo, folder, branch, nil
}

// commitOf is the commit of a branch or tag, of the default branch for "", and "" when there is none.
func commitOf(refs map[string]string, branch string) string {
	if branch == "" {
		return refs["HEAD"]
	}
	for _, ref := range []string{"refs/heads/" + branch, "refs/tags/" + branch + "^{}", "refs/tags/" + branch} {
		if sha := refs[ref]; sha != "" {
			return sha
		}
	}
	return ""
}

func (s *SuggestionService) read(ctx context.Context, tenantID string, req SuggestionRequest) ([]suggest.File, error) {
	owner, repo, folder, branch, err := parseSuggestionSource(req)
	if err != nil {
		return nil, err
	}
	select {
	case s.busy <- struct{}{}:
		defer func() { <-s.busy }()
	default:
		return nil, errSuggestionsBusy
	}
	ctx, cancel := context.WithTimeout(ctx, suggestionTimeout)
	defer cancel()

	token := ""
	if req.Connection != "" {
		if token, err = s.connectionToken(ctx, tenantID, req.Connection, owner, repo); err != nil {
			return nil, err
		}
	}
	refs, err := s.src.Repositories.ListRefs(ctx, token, owner, repo)
	if err != nil {
		return nil, repositoryError(err)
	}
	sha := commitOf(refs, branch)
	if sha == "" {
		return nil, errNoBranch
	}
	var files []suggest.File
	err = s.src.Repositories.GetArchive(ctx, token, owner, repo, sha, func(r io.Reader) error {
		var readErr error
		files, readErr = suggest.ReadArchive(r, folder, suggest.DefaultArchiveLimits)
		return readErr
	})
	if err != nil {
		return nil, repositoryError(err)
	}
	return files, nil
}

func repositoryError(err error) error {
	if errors.Is(err, ghclient.ErrNotFound) {
		return errRepositoryNotFound
	}
	return err
}

// readable returns the account of the tenant's connection and its repositories whose metadata the caller may read, as
// the egress gateway lists them. why says why there are none to be had. A given owner must be the connection's.
func (s *SuggestionService) readable(ctx context.Context, tenantID, connection, owner string) (account string, names []string, why string, err error) {
	bearer := callerBearerFromContext(ctx)
	if s.src.Lister == nil || s.src.Minter == nil || s.src.Connections == nil || claimsFromContext(ctx) == nil || bearer == "" {
		return "", nil, "no egress gateway or no caller", nil
	}
	conns, err := (&repositorySource{connections: s.src.Connections}).gitConnections(ctx, tenantID)
	if err != nil {
		return "", nil, "", err
	}
	i := slices.IndexFunc(conns, func(c gitConnection) bool {
		return c.name == connection && c.provider == github.Provider && c.host == publicHost &&
			(owner == "" || c.owner == strings.ToLower(owner))
	})
	if i < 0 {
		return "", nil, "no GitHub connection of this owner", nil
	}
	names, err = s.src.Lister.ListConnectionResources(ctx, bearer, connection)
	if errors.Is(err, egressgateway.ErrResourcesRefused) {
		return "", nil, "the caller holds no read scope of the connection", nil
	}
	if err != nil {
		return "", nil, "", fmt.Errorf("list the repositories of the connection: %w", err)
	}
	return conns[i].owner, names, "", nil
}

// mayReadContents checks the caller's scope for the contents of one repository of the connection.
func (s *SuggestionService) mayReadContents(ctx context.Context, connection, repo string) (bool, error) {
	return s.mayUse(ctx, connection, repo, platformconns.ActionGitHubContentsRead)
}

// mayUse checks the caller's scope for an action on one repository of the connection.
func (s *SuggestionService) mayUse(ctx context.Context, connection, repo, action string) (bool, error) {
	category, verb, _ := strings.Cut(action, ":")
	decision, err := s.src.Policy.Check(ctx, policy.CheckInput{
		Claims: claimsFromContext(ctx), Delegation: policy.DelegationFromContext(ctx), ResourceType: "connection",
		PathSegments: []string{connection, category, repo}, Action: verb,
	})
	if err != nil {
		return false, fmt.Errorf("authz check %s of a repository: %w", action, err)
	}
	return decision.Allow, nil
}

// Repositories are the repositories, as owner/name, the caller may read through the tenant's connection.
func (s *SuggestionService) Repositories(ctx context.Context, tenantID, connection string) ([]string, error) {
	owner, names, why, err := s.readable(ctx, tenantID, connection, "")
	if err != nil {
		return nil, err
	}
	if why != "" {
		return nil, errRepositoryForbidden
	}
	out := []string{}
	for _, name := range names {
		ok, err := s.mayReadContents(ctx, connection, name)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, owner+"/"+name)
		}
	}
	return out, nil
}

// connectionToken returns a token that reads owner/repo through the tenant's connection, after it has checked that the
// caller may read that repository through it. Every refusal is the same, so it tells nothing of what exists.
func (s *SuggestionService) connectionToken(ctx context.Context, tenantID, connection, owner, repo string) (string, error) {
	refused := func(why string) (string, error) {
		s.logger.Info(ctx, "refused a repository for suggestions", logging.Field{Key: "tenant_id", Value: tenantID},
			logging.Field{Key: "connection", Value: connection}, logging.Field{Key: "reason", Value: why})
		return "", errRepositoryForbidden
	}
	_, names, why, err := s.readable(ctx, tenantID, connection, owner)
	if err != nil {
		return "", err
	}
	if why != "" {
		return refused(why)
	}
	i := slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, repo) })
	if i < 0 {
		return refused("the installation has no such repository")
	}
	ok, err := s.mayReadContents(ctx, connection, names[i])
	if err != nil {
		return "", err
	}
	if !ok {
		return refused("the caller may not read contents")
	}
	minted, err := s.src.Minter.MintNarrowedToken(ctx, tenantID, connection, map[string]string{"contents": "read"})
	if err != nil {
		return "", fmt.Errorf("mint a token for the repository: %w", err)
	}
	return minted.Token, nil
}
