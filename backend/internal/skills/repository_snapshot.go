package skills

// What a repository of a run holds: its skills, commands, agents and rules as
// a plugin of the run
// (docs/adr/2026-12-23-repository-content-in-a-run.md). Nothing that runs or
// configures is delivered. It is listed with the reason.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/gitblob"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

const (
	// repositorySlug is the source a repository's plugin names. No stored
	// source can take it.
	repositorySlug        = "repository"
	repositoryUnavailable = "repository_unavailable"

	maxRunRepositories = 3
	maxPlaces          = 40
	// maxPackageDepth is how far below the root a monorepo package is looked for.
	maxPackageDepth    = 4
	maxRepositoryFiles = 500
	maxRepositoryBytes = 4 << 20
	// maxListedFiles bounds the files that are named and not delivered.
	maxListedFiles = 100
	// repositoryReadBudget bounds the reads of one request.
	repositoryReadBudget = 14 * time.Second
	// snapshotTTL is how long the files of a read commit are served to the
	// tenant's runs.
	snapshotTTL = 24 * time.Hour
	// tooLargeTTL is how long a commit over the limits is not read again.
	tooLargeTTL = time.Hour
	// grantTTL is how long a run may fetch the files of the repositories that
	// were read for it. It fetches them when it starts.
	grantTTL = time.Hour
)

var errRepositoryTooLarge = errors.New("the repository's agent files are over the limit")

// RunRepositoriesRequest is the body of POST /internal/v1/runs/repositories.
type RunRepositoriesRequest struct {
	TenantID string `json:"tenant_id"`
	// Agent is the principal of the run's agent. Only it may fetch the files,
	// and only for RunID.
	Agent        string                       `json:"agent"`
	RunID        string                       `json:"run_id"`
	Harness      string                       `json:"harness"`
	Repositories []skillsclient.RepositoryRef `json:"repositories"`
}

// repositorySnapshot is what one commit of a repository holds, as cached for a
// tenant. Contents holds each file by blob SHA.
type repositorySnapshot struct {
	Files      []skillsclient.SkillFile `json:"files"`
	Components []skillsclient.Component `json:"components"`
	Parts      []skillsclient.RunPart   `json:"parts"`
	Skills     []RunSkill               `json:"skills"`
	Contents   map[string][]byte        `json:"contents"`
	// TooLarge marks a commit over the limits, which holds nothing else.
	TooLarge bool `json:"too_large,omitempty"`
}

// snapshotStore keeps snapshots by tenant and commit. *Cache implements it.
type snapshotStore interface {
	GetSnapshot(ctx context.Context, tenantID, commit string) ([]byte, bool, error)
	SetSnapshot(ctx context.Context, tenantID, commit string, data []byte, ttl time.Duration) error
	// GrantSnapshots lets one run of one agent read the snapshots of commits.
	GrantSnapshots(ctx context.Context, reader BlobReader, commits []string, ttl time.Duration) error
	SnapshotGranted(ctx context.Context, reader BlobReader, commit string) (bool, error)
}

// BlobReader is who asks for files: an agent, for one of its runs.
type BlobReader struct {
	TenantID string
	// Agent is the principal of the verified token.
	Agent string
	RunID string
}

func (r BlobReader) grantKey() string {
	return tenantKey(r.TenantID, "repository-reader", r.Agent, r.RunID)
}

// GetSnapshot returns the cached snapshot of a commit, if any.
func (c *Cache) GetSnapshot(ctx context.Context, tenantID, commit string) ([]byte, bool, error) {
	v, err := c.redis.Client().Get(ctx, tenantKey(tenantID, "repository", commit)).Result()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("cache get repository %q: %w: %w", commit, storage.ErrRedisUnavailable, err)
	}
	data, err := decompress(v, 0)
	return data, err == nil, nil
}

// SetSnapshot caches the snapshot of a commit for ttl.
func (c *Cache) SetSnapshot(ctx context.Context, tenantID, commit string, data []byte, ttl time.Duration) error {
	if err := c.redis.Client().Set(ctx, tenantKey(tenantID, "repository", commit), compress(data), ttl).Err(); err != nil {
		return fmt.Errorf("cache set repository %q: %w: %w", commit, storage.ErrRedisUnavailable, err)
	}
	return nil
}

// GrantSnapshots records which commits reader may read for ttl.
func (c *Cache) GrantSnapshots(ctx context.Context, reader BlobReader, commits []string, ttl time.Duration) error {
	members := make([]any, len(commits))
	for i, commit := range commits {
		members[i] = commit
	}
	pipe := c.redis.Client().TxPipeline()
	pipe.SAdd(ctx, reader.grantKey(), members...)
	pipe.Expire(ctx, reader.grantKey(), ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("cache grant repositories: %w: %w", storage.ErrRedisUnavailable, err)
	}
	return nil
}

// SnapshotGranted reports whether reader may read the snapshot of commit.
func (c *Cache) SnapshotGranted(ctx context.Context, reader BlobReader, commit string) (bool, error) {
	ok, err := c.redis.Client().SIsMember(ctx, reader.grantKey(), commit).Result()
	if err != nil {
		return false, fmt.Errorf("cache read repository grant: %w: %w", storage.ErrRedisUnavailable, err)
	}
	return ok, nil
}

// Repositories reads the repositories of runs.
type Repositories struct {
	sources *SourceService
	store   snapshotStore
	logger  logging.Logger
}

// NewRepositories reads repositories as sources does and caches them in store.
func NewRepositories(sources *SourceService, store snapshotStore, logger logging.Logger) *Repositories {
	return &Repositories{sources: sources, store: store, logger: logger}
}

// Resolve returns a plugin per repository, with its skills. A repository that
// cannot be read is a plugin with an error, never a failure of the run. The
// run, and no other, may then fetch the files of the ones that were read.
func (r *Repositories) Resolve(ctx context.Context, req RunRepositoriesRequest) (skillsclient.RunSkills, error) {
	ctx, cancel := context.WithTimeout(ctx, repositoryReadBudget)
	defer cancel()
	out := skillsclient.RunSkills{Bundles: []skillsclient.RunBundle{}, Skills: []skillsclient.RunSkill{}, Plugins: []skillsclient.RunPlugin{}}
	names := map[string]bool{}
	var commits []string
	for _, ref := range req.Repositories {
		name := safeName(ref.Repo)
		if names[name] {
			name = safeName(ref.Owner + "-" + ref.Repo)
		}
		for base, n := name, 2; names[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		names[name] = true
		plugin := skillsclient.RunPlugin{
			Source: repositorySlug, Name: name, Origin: "repository", Repository: ref.Owner + "/" + ref.Repo,
			Bundles: []string{}, Parts: []skillsclient.RunPart{},
		}
		snapshot, commit, err := r.snapshot(ctx, req.TenantID, ref)
		if err != nil {
			r.logger.Warn(ctx, "a repository of a run could not be read", logging.Field{Key: "tenant", Value: req.TenantID},
				logging.Field{Key: "repository", Value: plugin.Repository}, logging.Field{Key: "error", Value: err.Error()})
			plugin.Error = repositoryUnavailable
			if errors.Is(err, errRepositoryTooLarge) {
				plugin.Error = skillTooLarge
			}
			out.Plugins = append(out.Plugins, plugin)
			continue
		}
		plugin.Commit, plugin.Files, plugin.Components, plugin.Parts = commit, snapshot.Files, snapshot.Components, snapshot.Parts
		for _, k := range snapshot.Skills {
			out.Skills = append(out.Skills, skillsclient.RunSkill{
				Marketplace: repositorySlug, Path: k.Path, Name: k.Name, Commit: commit, Bundles: []string{},
				Files: runSkillFiles(k.Files), Plugin: name, PluginSource: repositorySlug,
			})
		}
		out.Plugins = append(out.Plugins, plugin)
		commits = append(commits, commit)
	}
	if len(commits) > 0 {
		reader := BlobReader{TenantID: req.TenantID, Agent: req.Agent, RunID: req.RunID}
		if err := r.store.GrantSnapshots(ctx, reader, commits, grantTTL); err != nil {
			return skillsclient.RunSkills{}, err
		}
	}
	return out, nil
}

func runSkillFiles(files []manifestFile) []skillsclient.SkillFile {
	out := make([]skillsclient.SkillFile, len(files))
	for i, f := range files {
		out[i] = skillsclient.SkillFile{Path: f.Path, Size: f.Size, SHA: f.SHA, Executable: f.Executable}
	}
	return out
}

var unsafeName = regexp.MustCompile(`[^a-z0-9_-]+`)

// safeName makes a name that is one path element and a name of any harness.
func safeName(s string) string {
	out := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if out == "" {
		return repositorySlug
	}
	return out
}

// snapshot returns what the head of the default branch holds. The references
// are listed with the request's own credential every time, so a cached commit
// is returned only to who can read the repository now.
func (r *Repositories) snapshot(ctx context.Context, tenantID string, ref skillsclient.RepositoryRef) (repositorySnapshot, string, error) {
	var out repositorySnapshot
	if !source.ValidRepository(ref.Owner, ref.Repo) {
		return out, "", ErrRepositoryNotFound
	}
	token, err := r.sources.token(ctx, tenantID, ref.Integration, ref.Owner, ref.Repo)
	if err != nil {
		return out, "", err
	}
	refs, err := r.sources.refs(ctx, token, ref.Owner, ref.Repo)
	if err != nil {
		return out, "", err
	}
	commit, ok := refs.Commit("")
	if !ok {
		return out, "", ErrRepositoryNotFound
	}
	data, cached, err := r.store.GetSnapshot(ctx, tenantID, commit)
	if err != nil {
		return out, "", err
	}
	if !cached || json.Unmarshal(data, &out) != nil {
		if out, err = r.read(ctx, token, ref, commit); err != nil {
			return out, "", errors.Join(err, r.rememberTooLarge(ctx, tenantID, commit, err))
		}
		if data, err = json.Marshal(out); err != nil {
			return out, "", fmt.Errorf("encode repository snapshot: %w", err)
		}
	}
	if out.TooLarge {
		return out, "", errRepositoryTooLarge
	}
	// Each read keeps the snapshot another day.
	if err := r.store.SetSnapshot(ctx, tenantID, commit, data, snapshotTTL); err != nil {
		return out, "", err
	}
	return out, commit, nil
}

// read downloads the repository at commit and reads what it holds.
func (r *Repositories) read(ctx context.Context, token string, ref skillsclient.RepositoryRef, commit string) (repositorySnapshot, error) {
	tree, err := r.sources.archive(ctx, r.sources.runReads, maxRepositoryBytes, token, ref.Owner, ref.Repo, commit, "",
		source.Rules{MaxFileBytes: maxSkillMDBytes, Keep: repositoryFile})
	if errors.Is(err, source.ErrTooLarge) {
		return repositorySnapshot{}, fmt.Errorf("%w: %w", errRepositoryTooLarge, err)
	}
	if err != nil {
		return repositorySnapshot{}, err
	}
	return readRepository(tree, safeName(ref.Repo))
}

// rememberTooLarge keeps, when err says so, that a commit is over the limits,
// so that not every run downloads it to find out.
func (r *Repositories) rememberTooLarge(ctx context.Context, tenantID, commit string, err error) error {
	if !errors.Is(err, errRepositoryTooLarge) {
		return nil
	}
	data, err := json.Marshal(repositorySnapshot{TooLarge: true})
	if err != nil {
		return fmt.Errorf("encode repository snapshot: %w", err)
	}
	return r.store.SetSnapshot(ctx, tenantID, commit, data, tooLargeTTL)
}

// toolDirs are the folders each tool keeps its files in, with what each
// holds. The order says which of two parts of one name counts.
var toolDirs = []struct {
	dir    string
	format source.Format
	kinds  map[string]string
}{
	{".claude", source.FormatClaude, map[string]string{"skills": "skills", "commands": "commands", "agents": "agents", "rules": "rules"}},
	{".agents", source.FormatCodex, map[string]string{"skills": "skills"}},
	{".codex", source.FormatCodex, map[string]string{"skills": "skills", "agents": "agents"}},
	{".cursor", source.FormatCursor, map[string]string{"skills": "skills", "commands": "commands", "agents": "agents", "rules": "rules"}},
	{".github", source.FormatCopilot, map[string]string{"skills": "skills", "agents": "agents", "prompts": "prompts", "instructions": "rules"}},
	{".opencode", source.FormatClaude, map[string]string{
		"skill": "skills", "skills": "skills", "command": "commands", "commands": "commands", "agent": "agents", "agents": "agents",
	}},
}

// place is a folder of one tool in one package.
type place struct {
	pkg  string
	tool int
}

// placeOf returns the place of p and the path of p in the plugin folder it
// stands for, ok false for a file that is of no place.
func placeOf(p string) (place, string, bool) {
	segments := strings.Split(p, "/")
	for i := 0; i+2 < len(segments) && i <= maxPackageDepth; i++ {
		for t, tool := range toolDirs {
			if segments[i] != tool.dir {
				continue
			}
			kind, ok := tool.kinds[segments[i+1]]
			if !ok {
				continue
			}
			return place{strings.Join(segments[:i], "/"), t}, path.Join(append([]string{kind}, segments[i+2:]...)...), true
		}
		if segments[i] == "node_modules" || segments[i] == "vendor" {
			break
		}
	}
	return place{}, "", false
}

// listedFiles are the files that are named and never delivered, with why.
var listedFiles = []struct {
	match      *regexp.Regexp
	kind, note string
}{
	{regexp.MustCompile(`(^|/)\.claude/settings[^/]*\.json$`), skillsclient.KindHook, "Hooks of a repository do not run, and its settings are not used."},
	{regexp.MustCompile(`(^|/)(\.cursor/hooks\.json|\.github/hooks/[^/]+\.json)$`), skillsclient.KindHook, "Hooks of a repository do not run."},
	{regexp.MustCompile(`(^|/)(\.mcp\.json|\.cursor/mcp\.json)$`), skillsclient.KindMCPServer, "MCP servers of a repository are not started. Add them in the tool gateway."},
	{regexp.MustCompile(`(^|/)(\.codex/config\.toml|opencode\.jsonc?)$`), skillsclient.KindOther, "Settings of a repository are not used."},
	{regexp.MustCompile(`(^|/)\.(claude|codex|cursor)-plugin/(plugin|marketplace)\.json$|(^|/)(\.agents/plugins|\.github/plugin|\.plugin)/(plugin|marketplace)\.json$`),
		skillsclient.KindOther, "This repository is a plugin marketplace. Import it in Catalogs."},
	{regexp.MustCompile(`(^|/)(CLAUDE|AGENTS|GEMINI)\.md$|(^|/)\.github/copilot-instructions\.md$`),
		skillsclient.KindOther, "The harness reads it from the repository itself, so it is not delivered again."},
}

func listedFile(p string) (kind, note string, ok bool) {
	if strings.Count(p, "/") > maxPackageDepth+2 {
		return "", "", false
	}
	for _, l := range listedFiles {
		if l.match.MatchString(p) {
			return l.kind, l.note, true
		}
	}
	return "", "", false
}

// listedParts names the listed files among paths, those nearest to the root
// first and up to maxListedFiles.
func listedParts(paths []string) []skillsclient.RunPart {
	out := []skillsclient.RunPart{}
	for _, p := range paths {
		if kind, note, ok := listedFile(p); ok {
			out = append(out, skillsclient.RunPart{ID: kind + ":" + p, Kind: kind, Name: p, File: p, Status: skillsclient.PartUnused, Note: note})
		}
	}
	slices.SortStableFunc(out, func(a, b skillsclient.RunPart) int { return strings.Count(a.File, "/") - strings.Count(b.File, "/") })
	return out[:min(len(out), maxListedFiles)]
}

// repositoryFile is the files whose content is read.
func repositoryFile(p string) bool {
	_, _, ok := placeOf(p)
	return ok
}

// readRepository maps the places of a tree to skills and components. name is
// the plugin's.
func readRepository(tree source.Tree, name string) (repositorySnapshot, error) {
	out := repositorySnapshot{
		Files: []skillsclient.SkillFile{}, Components: []skillsclient.Component{}, Parts: []skillsclient.RunPart{},
		Skills: []RunSkill{}, Contents: map[string][]byte{},
	}
	places := map[place]source.Tree{}
	origin := map[place]map[string]string{}
	paths := slices.Sorted(maps.Keys(tree))
	out.Parts = listedParts(paths)
	for _, p := range paths {
		at, rel, ok := placeOf(p)
		f := tree[p]
		if !ok || f.Omitted == source.OmittedLink {
			continue
		}
		if places[at] == nil {
			if len(places) >= maxPlaces {
				continue
			}
			places[at], origin[at] = source.Tree{}, map[string]string{}
		}
		if f.Omitted != "" {
			continue
		}
		if err := out.addFile(p, f.Data, f.Executable); err != nil {
			return out, err
		}
		places[at][rel], origin[at][rel] = f, p
	}
	order := slices.SortedFunc(maps.Keys(places), func(a, b place) int {
		return cmp.Or(strings.Compare(a.pkg, b.pkg), a.tool-b.tool)
	})
	taken := map[string]bool{}
	for _, at := range order {
		if err := readPlace(&out, at, places[at], origin[at], name, taken); err != nil {
			return out, err
		}
	}
	return out, nil
}

// readPlace adds the skills and components of one place to out. taken holds
// the names used, so the first of a name counts.
func readPlace(out *repositorySnapshot, at place, tree source.Tree, origin map[string]string, plugin string, taken map[string]bool) error {
	// A package below the root has its folder in the name of what it holds.
	prefix := ""
	if at.pkg != "" {
		prefix = safeName(at.pkg) + "-"
	}
	read := source.ReadPlugin(tree, source.Entry{Name: plugin}, toolDirs[at.tool].format, false)
	for _, k := range read.Skills {
		var files []manifestFile
		for _, f := range k.Files {
			sha := gitblob.SHA(f.Data)
			files = append(files, manifestFile{SkillFileInfo: SkillFileInfo{Path: f.Path, Size: int64(len(f.Data)), Executable: f.Executable}, SHA: sha})
		}
		if len(files) == 0 || files[0].Path != skillFileName {
			continue
		}
		fm, err := parseSkillFrontmatter(string(k.Files[0].Data))
		full := origin[path.Join(k.Folder, skillFileName)]
		if err != nil || full == "" || taken["skill:"+prefix+fm.Name] || !isSkillName(fm.Name) {
			continue
		}
		taken["skill:"+prefix+fm.Name] = true
		out.Skills = append(out.Skills, RunSkill{Path: path.Dir(full), Name: prefix + fm.Name, Files: files})
	}
	return out.addParts(read, tree, origin, prefix, taken)
}

// addParts adds the commands, agents and rules that read found in a place.
func (s *repositorySnapshot) addParts(read source.Plugin, tree source.Tree, origin map[string]string, prefix string, taken map[string]bool) error {
	// The files the reader generated, such as an agent made from TOML.
	generated := map[string][]byte{}
	for _, f := range read.Files {
		if _, ok := tree[f.Path]; !ok {
			generated[f.Path] = f.Data
		}
	}
	for _, c := range read.Components {
		switch c.Kind {
		case skillsclient.KindCommand, skillsclient.KindAgent, skillsclient.KindRule:
		default:
			continue
		}
		// shown is the author's file, which people are told of.
		shown, ok := origin[cmp.Or(c.SourceFile, c.File)]
		if !ok {
			continue
		}
		file, data := shown, []byte(nil)
		if c.SourceFile != "" {
			data = generated[c.File]
			file = path.Join(path.Dir(shown), path.Base(c.File))
			c.SourceFile = shown
		}
		c.Name, c.File, c.NativeName = prefix+c.Name, file, ""
		c.ID = c.Kind + ":" + c.Name
		if taken[c.ID] {
			continue
		}
		taken[c.ID] = true
		if data != nil {
			if err := s.addFile(c.File, data, false); err != nil {
				return err
			}
		}
		part := skillsclient.RunPart{ID: c.ID, Kind: c.Kind, Name: c.Name, File: shown, Status: skillsclient.PartDelivered}
		if c.Problem != "" {
			part.Status, part.Note = skillsclient.PartUnused, c.Problem
		} else {
			s.Components = append(s.Components, c)
		}
		s.Parts = append(s.Parts, part)
	}
	return nil
}

// addFile adds a file to what the snapshot serves, within the limits.
func (s *repositorySnapshot) addFile(p string, data []byte, executable bool) error {
	size := len(data)
	for _, f := range s.Files {
		size += int(f.Size)
	}
	if len(s.Files) >= maxRepositoryFiles || size > maxRepositoryBytes {
		return errRepositoryTooLarge
	}
	sha := gitblob.SHA(data)
	s.Contents[sha] = data
	s.Files = append(s.Files, skillsclient.SkillFile{Path: p, Size: int64(len(data)), SHA: sha, Executable: executable})
	return nil
}

// isSkillName reports a name that is one path element.
func isSkillName(name string) bool {
	return name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00:")
}

// snapshotFiles adds to contents what req wants of repository snapshots. No
// bundle guards them, and a repository can be private: a file is served only to
// the run the repository was read for, whose agent could read it then. To any
// other caller the commit does not exist. It returns req without those items.
func (s *BundleService) snapshotFiles(ctx context.Context, reader BlobReader, req BlobsRequest, contents map[string]string) (BlobsRequest, error) {
	wanted := map[string][]string{}
	rest := req
	rest.Skills, rest.Plugins = nil, nil
	for _, k := range req.Skills {
		if k.Marketplace == repositorySlug {
			wanted[k.Commit] = append(wanted[k.Commit], k.SHAs...)
			continue
		}
		rest.Skills = append(rest.Skills, k)
	}
	for _, p := range req.Plugins {
		if p.Source == repositorySlug {
			wanted[p.Commit] = append(wanted[p.Commit], p.SHAs...)
			continue
		}
		rest.Plugins = append(rest.Plugins, p)
	}
	for commit, shas := range wanted {
		snapshot, err := s.grantedSnapshot(ctx, reader, commit)
		if err != nil {
			return rest, err
		}
		for _, sha := range shas {
			content, listed := snapshot.Contents[sha]
			if !listed {
				return rest, fmt.Errorf("%w: %s is not a file of the repository", ErrFileNotFound, sha)
			}
			contents[sha] = string(content)
		}
	}
	return rest, nil
}

// grantedSnapshot returns the snapshot of commit when it was read for reader.
func (s *BundleService) grantedSnapshot(ctx context.Context, reader BlobReader, commit string) (repositorySnapshot, error) {
	var out repositorySnapshot
	missing := fmt.Errorf("%w: no repository was read at %s", ErrFileNotFound, commit)
	if s.snapshots == nil || reader.Agent == "" || reader.RunID == "" {
		return out, missing
	}
	granted, err := s.snapshots.SnapshotGranted(ctx, reader, commit)
	if err != nil {
		return out, err
	}
	if !granted {
		return out, missing
	}
	data, ok, err := s.snapshots.GetSnapshot(ctx, reader.TenantID, commit)
	if err != nil {
		return out, err
	}
	if !ok || json.Unmarshal(data, &out) != nil {
		return out, missing
	}
	return out, nil
}

// repositoryResolver reads the repositories of runs. *Repositories implements it.
type repositoryResolver interface {
	Resolve(ctx context.Context, req RunRepositoriesRequest) (skillsclient.RunSkills, error)
}

func (c *InternalController) handleRunRepositories(w http.ResponseWriter, r *http.Request) {
	var req RunRepositoriesRequest
	if !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	if req.TenantID == "" || req.Agent == "" || req.RunID == "" || len(req.Repositories) > maxRunRepositories || (req.Harness != "" && !harnesses.Valid(req.Harness)) {
		api.ErrorResponse(r.Context(), w, c.logger, api.ValidationError(api.ErrCodeMissingField,
			fmt.Sprintf("tenant_id, agent and run_id are required, with a known harness and at most %d repositories.", maxRunRepositories), nil), nil)
		return
	}
	out, err := c.repositories.Resolve(r.Context(), req)
	if err != nil {
		respondError(w, r, c.logger, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}
