package skills

// A draft is what a person previews before anything is saved. It holds the
// commits that were read and their files, so what was previewed is what an
// accept stores.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/semaphore"

	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/gitblob"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/marketplace"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

const (
	// draftTTL is how long a preview lives.
	draftTTL = time.Hour
	// maxExternalPlugins bounds the plugins of other repositories one import takes.
	maxExternalPlugins = 20
	// sourceReads bounds the archives read at once on one replica, since each
	// holds the text files of a repository in memory.
	sourceReads = 2
	// The bounds of a repository archive: the packed stream, its entries and
	// the unpacked stream.
	sourceReceivedBytes = 256 << 20
	sourceUnpackedBytes = 1 << 30
	sourceEntries       = 100_000
	// sourceKeptBytes bounds the text files of one read, which are in memory.
	sourceKeptBytes = 128 << 20
)

// The status of a previewed skill against what the source holds.
const (
	statusNew       = "new"
	statusChanged   = "changed"
	statusUnchanged = "unchanged"
	statusRemoved   = "removed"
)

type draft struct {
	ID        string
	TenantID  string
	CreatedBy string
	Data      draftData
	ExpiresAt time.Time
}

// draftData is the stored form of a preview.
type draftData struct {
	Kind        string          `json:"kind"`
	Slug        string          `json:"slug"`
	Name        string          `json:"name"`
	Origin      string          `json:"origin"`
	Owner       string          `json:"owner,omitempty"`
	Repo        string          `json:"repo,omitempty"`
	Folder      string          `json:"folder,omitempty"`
	Ref         string          `json:"ref,omitempty"`
	Integration string          `json:"integration,omitempty"`
	Commit      string          `json:"commit,omitempty"`
	Catalog     string          `json:"catalog,omitempty"`
	Format      source.Format   `json:"format,omitempty"`
	Catalogs    []CatalogChoice `json:"catalogs,omitempty"`
	// SourceVersion is the version of the source the preview was made
	// against, 0 for a new one.
	SourceVersion int64       `json:"sourceVersion,omitempty"`
	Update        bool        `json:"update,omitempty"`
	Units         []draftUnit `json:"units"`
	// Folders are the folders that the plugins of the repository are built from.
	Folders []string `json:"folders,omitempty"`
}

// draftUnit is a plugin of a preview, or the skills of a source without plugins.
type draftUnit struct {
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Plugin      bool          `json:"plugin"`
	Entry       source.Entry  `json:"entry"`
	Reason      string        `json:"reason,omitempty"`
	Owner       string        `json:"owner,omitempty"`
	Repo        string        `json:"repo,omitempty"`
	Folder      string        `json:"folder,omitempty"`
	Ref         string        `json:"ref,omitempty"`
	Pinned      bool          `json:"pinned,omitempty"`
	Commit      string        `json:"commit,omitempty"`
	Read        bool          `json:"read,omitempty"`
	Skills      []draftSkill  `json:"skills,omitempty"`
	LeftOut     []source.Part `json:"leftOut,omitempty"`
	Warnings    []string      `json:"warnings,omitempty"`
	// OverLimit says why the plugin cannot be taken whole.
	OverLimit string `json:"overLimit,omitempty"`
	// Dropped is a plugin that the catalog no longer lists.
	Dropped bool         `json:"dropped,omitempty"`
	Status  string       `json:"status,omitempty"`
	Changes []fileChange `json:"changes,omitempty"`
	draftPlugin
}

// draftPlugin is what a plugin of a preview holds besides its skills.
type draftPlugin struct {
	Title        string               `json:"title,omitempty"`
	Version      string               `json:"version,omitempty"`
	Format       string               `json:"format,omitempty"`
	AuthorName   string               `json:"authorName,omitempty"`
	AuthorURL    string               `json:"authorUrl,omitempty"`
	License      string               `json:"license,omitempty"`
	Homepage     string               `json:"homepage,omitempty"`
	Keywords     []string             `json:"keywords,omitempty"`
	ManifestPath string               `json:"manifestPath,omitempty"`
	Manifest     string               `json:"manifest,omitempty"`
	Readme       string               `json:"readme,omitempty"`
	Components   []source.Component   `json:"components,omitempty"`
	Files        []manifestFile       `json:"files,omitempty"`
	Omitted      []source.OmittedFile `json:"omitted,omitempty"`
	Options      []source.Option      `json:"options,omitempty"`
	Dependencies []source.Dependency  `json:"dependencies,omitempty"`
	Network      json.RawMessage      `json:"network,omitempty"`
}

type draftSkill struct {
	Path        string               `json:"path"`
	Name        string               `json:"name,omitempty"`
	Title       string               `json:"title,omitempty"`
	Description string               `json:"description,omitempty"`
	Version     *string              `json:"version,omitempty"`
	Tags        []string             `json:"tags,omitempty"`
	Tools       []string             `json:"tools,omitempty"`
	ManualOnly  bool                 `json:"manualOnly,omitempty"`
	BodyStart   int                  `json:"bodyStart,omitempty"`
	Files       []manifestFile       `json:"files,omitempty"`
	Scripts     []string             `json:"scripts,omitempty"`
	Omitted     []source.OmittedFile `json:"omitted,omitempty"`
	Warnings    []string             `json:"warnings,omitempty"`
	Problem     string               `json:"problem,omitempty"`
	Status      string               `json:"status,omitempty"`
	Changes     []fileChange         `json:"changes,omitempty"`
	// Folder is the skill's folder in its plugin.
	Folder      string             `json:"folder,omitempty"`
	Frontmatter []source.Field     `json:"frontmatter,omitempty"`
	References  []source.Reference `json:"references,omitempty"`
}

// fileChange is one file that differs, by the blob SHA before and after.
type fileChange struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// Binary is a file that is not text, and ModeChanged one of which only the
	// executable bit differs.
	Binary      bool `json:"binary,omitempty"`
	ModeChanged bool `json:"modeChanged,omitempty"`
}

// importable reports whether the skill can be stored.
func (s draftSkill) importable() bool { return s.Problem == "" && s.Status != statusRemoved }

// repositories reads repositories. *github.PublicClient implements it.
type repositories interface {
	Host() string
	WebURL() string
	ListRefs(ctx context.Context, token, owner, repo string) (map[string]string, error)
	GetArchive(ctx context.Context, token, owner, repo, sha string, read func(io.Reader) error) error
}

// repositoryTokens mints the token of a private repository. *IntegrationTokens implements it.
type repositoryTokens interface {
	Token(ctx context.Context, tenantID, integration, owner, repo string) (string, error)
}

// sourceStore is the storage the source service uses. *SourcePostgres implements it.
type sourceStore interface {
	sourceLister
	Write(ctx context.Context, tenantID string, fn func(context.Context) error) error
	GetSource(ctx context.Context, tenantID, slug string) (SourceState, error)
	SaveSource(ctx context.Context, state SourceState, blobs map[string][]byte, tenantBytes int64) error
	SaveSettings(ctx context.Context, state SourceState) error
	DeleteSource(ctx context.Context, tenantID, id string) error
	Blobs(ctx context.Context, tenantID string, shas []string) (map[string][]byte, error)
	InsertDraft(ctx context.Context, d draft, blobs map[string][]byte) error
	GetDraft(ctx context.Context, tenantID, createdBy, id string) (draft, error)
	UpdateDraft(ctx context.Context, tenantID, createdBy, id string, apply func(*draftData) (map[string][]byte, error)) (draft, error)
	DraftBlobs(ctx context.Context, id string, shas []string) (map[string][]byte, error)
	DeleteDraft(ctx context.Context, id string) error
	DeleteExpiredDrafts(ctx context.Context) error
	ClaimDueSources(ctx context.Context, interval time.Duration, limit int) ([]Source, error)
	RecordCheck(ctx context.Context, state SourceState) error
	Publish(ctx context.Context, e events.Event) error
	PublishOnce(ctx context.Context, key string, e events.Event) error
	SourceBundles(ctx context.Context, tenantID, slug, sourceID string) ([]Bundle, error)
	BundleSlugTaken(ctx context.Context, tenantID, slug string) (bool, error)
	CreateSourceBundle(ctx context.Context, b Bundle) error
	SetBundleSkills(ctx context.Context, before Bundle, skills []SkillRef) error
}

// authoringSwitch reports whether the API may write a tenant's items.
// *declarative.Registry implements it.
type authoringSwitch interface {
	APIAuthoringEnabled(tenantID string) bool
}

// SourceService imports, uploads, updates and removes skills.
type SourceService struct {
	store    sourceStore
	repos    repositories
	tokens   repositoryTokens
	declared declaredRegistry
	tenants  authoringSwitch
	limits   Limits
	// tenantBytes caps the skill files stored for a tenant. Zero is no cap.
	tenantBytes int64
	logger      logging.Logger
	reads       *semaphore.Weighted
	// runReads bounds the repositories read at once for runs, whose start must
	// not wait for an import.
	runReads *semaphore.Weighted
	held        heldRepository
}

// NewSourceService returns a SourceService whose sources are held to limits
// and tenantBytes.
func NewSourceService(store sourceStore, repos repositories, tokens repositoryTokens, declared declaredRegistry, tenants authoringSwitch, limits Limits, tenantBytes int64, logger logging.Logger) *SourceService {
	return &SourceService{
		store: store, repos: repos, tokens: tokens, declared: declared, tenants: tenants,
		limits: limits, tenantBytes: tenantBytes, logger: logger, reads: semaphore.NewWeighted(sourceReads), runReads: semaphore.NewWeighted(sourceReads),
		held: heldRepository{lock: semaphore.NewWeighted(1)},
	}
}

func (s *SourceService) writable(tenantID string) error {
	if !s.tenants.APIAuthoringEnabled(tenantID) {
		return declarative.ErrAPIAuthoringDisabled
	}
	return nil
}

// rules hold every file of an upload.
func (s *SourceService) rules() source.Rules {
	return source.Rules{MaxFileBytes: s.limits.BytesPerFile}
}

// token returns the token that reads owner/repo, "" without an integration.
func (s *SourceService) token(ctx context.Context, tenantID, integration, owner, repo string) (string, error) {
	if integration == "" {
		return "", nil
	}
	return s.tokens.Token(ctx, tenantID, integration, owner, repo)
}

// repositoryError maps a read failure of GitHub to what the API answers.
func repositoryError(err error) error {
	switch {
	case errors.Is(err, source.ErrTooLarge):
		return err
	case errors.Is(err, ghclient.ErrNotFound):
		return fmt.Errorf("%w: %w", ErrRepositoryNotFound, err)
	case errors.Is(err, ghclient.ErrUnauthorized):
		return fmt.Errorf("%w: %w", ErrCredentialUnavailable, err)
	case errors.Is(err, ghclient.ErrUnavailable), errors.Is(err, ghclient.ErrUnexpectedStatus), errors.Is(err, ghclient.ErrArchive):
		return fmt.Errorf("%w: %w", ErrGitHubFailure, err)
	}
	return err
}

func (s *SourceService) refs(ctx context.Context, token, owner, repo string) (source.Refs, error) {
	refs, err := s.repos.ListRefs(ctx, token, owner, repo)
	if err != nil {
		return nil, repositoryError(err)
	}
	return refs, nil
}

// CreateDraft starts a preview from a repository address.
func (s *SourceService) CreateDraft(ctx context.Context, tenantID string, actor Actor, req CreateDraftRequest) (DraftView, error) {
	if err := s.writable(tenantID); err != nil {
		return DraftView{}, err
	}
	addr, err := source.ParseAddress(req.Address, s.repos.Host())
	if err != nil {
		return DraftView{}, err
	}
	token, err := s.token(ctx, tenantID, req.Integration, addr.Owner, addr.Repo)
	if err != nil {
		return DraftView{}, err
	}
	refs, err := s.refs(ctx, token, addr.Owner, addr.Repo)
	if err != nil {
		return DraftView{}, err
	}
	ref, folder, err := refs.Split(addr)
	if err != nil {
		return DraftView{}, err
	}
	commit, ok := refs.Commit(ref)
	if !ok {
		return DraftView{}, fmt.Errorf("%w: the repository has no commit", source.ErrAddress)
	}
	tree, err := s.tree(ctx, token, addr.Owner, addr.Repo, commit, folder, s.textRules())
	if err != nil {
		return DraftView{}, err
	}
	data := draftData{
		Kind: kindRepository, Name: addr.Repo, Origin: originExternal, Owner: addr.Owner, Repo: addr.Repo,
		Folder: folder, Ref: ref, Integration: req.Integration, Commit: commit,
	}
	if err = readCatalogs(&data, source.Catalogs(tree, s.repos.Host()), req.Catalog); err != nil {
		return DraftView{}, err
	}
	if err = s.target(ctx, tenantID, &data); err != nil {
		return DraftView{}, err
	}
	blobs := map[string][]byte{}
	if len(data.Catalogs) == 0 {
		unit, err := s.repositoryUnit(ctx, tenantID, token, data, tree, blobs, "")
		if err != nil {
			return DraftView{}, err
		}
		data.Units = []draftUnit{unit}
	} else {
		data.Folders = heldFolders(data, tree)
	}
	return s.insertDraft(ctx, tenantID, actor, data, blobs)
}

// readCatalogs lists the catalogs of a repository in data. With any, data is a marketplace of the plugins of
// the catalog at wanted, or of the first one.
func readCatalogs(data *draftData, catalogs []source.Catalog, wanted string) error {
	for _, c := range catalogs {
		data.Catalogs = append(data.Catalogs, CatalogChoice{Path: c.Path, Format: c.Format, Plugins: len(c.Plugins)})
	}
	i := slices.IndexFunc(catalogs, func(c source.Catalog) bool { return c.Path == wanted })
	if wanted != "" && i < 0 {
		return fmt.Errorf("%w: the repository has no catalog %q", ErrInvalidSource, wanted)
	}
	if len(catalogs) == 0 {
		return nil
	}
	cat := catalogs[max(0, i)]
	data.Kind, data.Catalog, data.Format = kindMarketplace, cat.Path, cat.Format
	if cat.Name != "" {
		data.Name = clipRunes(cat.Name, maxBundleName)
	}
	for _, e := range cat.Plugins {
		data.Units = append(data.Units, catalogUnit(*data, e))
	}
	return nil
}

func (s *SourceService) insertDraft(ctx context.Context, tenantID string, actor Actor, data draftData, blobs map[string][]byte) (DraftView, error) {
	data, err := storable(data)
	if err != nil {
		return DraftView{}, err
	}
	d := draft{ID: uuid.NewString(), TenantID: tenantID, CreatedBy: actor.ID, Data: data, ExpiresAt: time.Now().UTC().Add(draftTTL)}
	if err := s.store.InsertDraft(ctx, d, blobs); err != nil {
		return DraftView{}, err
	}
	return s.draftView(d), nil
}

// storable is v without the NUL characters that an escape in a manifest or a
// frontmatter can hold and Postgres refuses.
func storable[T any](v T) (T, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return v, fmt.Errorf("encode skill draft: %w", err)
	}
	clean := withoutNUL(data)
	if len(clean) == len(data) {
		return v, nil
	}
	var out T
	if err := json.Unmarshal(clean, &out); err != nil {
		return v, fmt.Errorf("decode skill draft: %w", err)
	}
	return out, nil
}

// withoutNUL drops the escaped NUL characters of marshaled JSON.
func withoutNUL(data []byte) []byte {
	const nul = `\u0000`
	if !bytes.Contains(data, []byte(nul)) {
		return data
	}
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		switch {
		case data[i] != '\\' || i+1 == len(data):
			out = append(out, data[i])
		case bytes.HasPrefix(data[i:], []byte(nul)):
			i += len(nul) - 1
		default:
			// The escaped character is not the start of another escape.
			out = append(out, data[i], data[i+1])
			i++
		}
	}
	return out
}

// draftView is the view of d with the address its repository links start at.
func (s *SourceService) draftView(d draft) DraftView {
	v := draftView(d)
	v.GitHubWebURL = s.repos.WebURL()
	return v
}

// catalogUnit is the unit of a catalog entry before it is read.
func catalogUnit(data draftData, e source.Entry) draftUnit {
	u := draftUnit{Name: e.Name, Description: e.Description, Plugin: true, Entry: e, Reason: e.Reason}
	switch e.Source.Kind {
	case source.SourceLocal:
		u.Owner, u.Repo, u.Folder, u.Ref, u.Commit = data.Owner, data.Repo, path.Join(data.Folder, e.Source.Path), data.Ref, data.Commit
	case source.SourceRepository:
		u.Owner, u.Repo, u.Folder, u.Ref = e.Source.Owner, e.Source.Repo, e.Source.Path, e.Source.Ref
		u.Pinned, u.Commit = e.Source.SHA != "", e.Source.SHA
	}
	return u
}

// sameRepository reports whether the unit is read from the source's own commit.
func (d draftData) sameRepository(u draftUnit) bool {
	return u.Entry.Source.Kind != source.SourceRepository
}

// draftSkills parses each folder and holds it to the limits of a skill. pathOf
// gives the path of a skill from its folder and name. The files go to blobs.
func (s *SourceService) draftSkills(folders []source.SkillFolder, pathOf func(folder, name string) string, blobs map[string][]byte) []draftSkill {
	var out []draftSkill
	seen := map[string]bool{}
	for _, f := range folders {
		k := draftSkill{Omitted: f.Omitted, Warnings: f.Warnings, Folder: f.Folder}
		var md []byte
		if len(f.Files) > 0 && f.Files[0].Path == skillFileName {
			md = f.Files[0].Data
		}
		fm, err := parseSkillFrontmatter(string(md))
		switch {
		case md == nil:
			k.Problem = "SKILL.md is " + omittedReason(f.Omitted, skillFileName)
		case isBinary(md):
			k.Problem = "SKILL.md is not a text file"
		case int64(len(md)) > s.limits.skillMDLimit():
			k.Problem = fmt.Sprintf("SKILL.md is over %d bytes", s.limits.skillMDLimit())
		case err != nil:
			k.Problem = err.Error()
		default:
			k.Name, k.Title, k.Description, k.Version = fm.Name, fm.Title, fm.Description, fm.Version
			k.Tags, k.Tools, k.ManualOnly, k.BodyStart = fm.Tags, fm.Tools, fm.ManualOnly, fm.BodyStart
		}
		k.Path = pathOf(f.Folder, k.Name)
		switch {
		case k.Problem != "":
		case !isSkillPath(k.Path) || strings.ContainsAny(k.Path, "\\\x00:"):
			k.Problem = "the name cannot be used"
		case seen[k.Path]:
			k.Problem = "another skill here has the same name"
		}
		if k.Path == "" {
			k.Path = f.Folder
		}
		seen[k.Path] = true
		if k.Problem == "" {
			k.Frontmatter, _ = source.Frontmatter(md)
			k.References = source.References(f.Files)
			s.addSkillFiles(&k, f.Files, blobs)
		}
		out = append(out, k)
	}
	return out
}

// addSkillFiles adds the files of a skill folder to k, up to filesPerSkill, and their content to blobs.
func (s *SourceService) addSkillFiles(k *draftSkill, files []source.SkillFile, blobs map[string][]byte) {
	for i, file := range files {
		// SKILL.md is first and does not count against filesPerSkill.
		if over(i, s.limits.FilesPerSkill) {
			k.Omitted = append(k.Omitted, source.OmittedFile{Path: file.Path, Reason: fmt.Sprintf("over filesPerSkill (%d)", s.limits.FilesPerSkill)})
			continue
		}
		sha := gitblob.SHA(file.Data)
		blobs[sha] = file.Data
		m := manifestFile{SkillFileInfo: SkillFileInfo{Path: file.Path, Size: int64(len(file.Data)), Executable: file.Executable}, SHA: sha, Binary: file.Binary}
		k.Files = append(k.Files, m)
		if isScript(m) {
			k.Scripts = append(k.Scripts, file.Path)
		}
	}
}

func omittedReason(omitted []source.OmittedFile, p string) string {
	for _, o := range omitted {
		if o.Path == p {
			return o.Reason
		}
	}
	return "missing"
}

// compare sets the status of each skill of u against the source the draft
// targets, and adds the skills of the plugin that are gone.
func (s *SourceService) compare(ctx context.Context, tenantID string, data draftData, u *draftUnit) error {
	names := map[string]bool{}
	for _, k := range u.Skills {
		if k.Name != "" && names[k.Name] {
			u.Warnings = append(u.Warnings, fmt.Sprintf("two skills are named %q", k.Name))
		}
		names[k.Name] = true
	}
	var state SourceState
	if data.SourceVersion > 0 {
		var err error
		if state, err = s.store.GetSource(ctx, tenantID, data.Slug); err != nil {
			return err
		}
	}
	present := map[string]bool{}
	for i := range u.Skills {
		k := &u.Skills[i]
		present[k.Path] = true
		old, ok := state.skill(k.Path)
		if !ok {
			k.Status = statusNew
			continue
		}
		if k.Problem != "" {
			continue
		}
		k.Changes = fileChanges(old.Files, k.Files)
		k.Status = statusUnchanged
		if len(k.Changes) > 0 {
			k.Status = statusChanged
		}
	}
	comparePlugin(state, u)
	// An upload of loose skills adds to what was uploaded before and removes
	// nothing. An uploaded plugin replaces the one of its name.
	if data.Kind == kindUpload && !u.Plugin {
		return nil
	}
	u.Skills = append(u.Skills, removedSkills(state, u.Name, present)...)
	return nil
}

// removedSkills are the skills of the plugin that the preview no longer has.
func removedSkills(state SourceState, plugin string, present map[string]bool) []draftSkill {
	if _, imported := state.plugin(plugin); !imported {
		return nil
	}
	var out []draftSkill
	for _, old := range state.Skills {
		if !present[old.Path] && slices.Contains(old.Plugins, plugin) {
			out = append(out, draftSkill{
				Path: old.Path, Name: old.Name, Title: old.Title, Description: old.Description,
				Status: statusRemoved, Changes: fileChanges(old.Files, nil),
			})
		}
	}
	return out
}

// comparePlugin sets the status of a plugin and the changes of its files that
// belong to no skill.
func comparePlugin(state SourceState, u *draftUnit) {
	if !u.Plugin {
		return
	}
	old, ok := state.plugin(u.Name)
	if !ok {
		u.Status = statusNew
		return
	}
	// A file is told by its path. By its content a hook's script that becomes a
	// copy of a skill's file would not show as changed.
	before, after := map[string]bool{}, map[string]bool{}
	for _, k := range state.Skills {
		if slices.Contains(k.Plugins, u.Name) {
			skillPaths(before, k.Folder, k.Files)
		}
	}
	for _, k := range u.Skills {
		if k.importable() {
			skillPaths(after, k.Folder, k.Files)
		}
	}
	outside := func(files []manifestFile, inSkill map[string]bool) []manifestFile {
		return slices.DeleteFunc(slices.Clone(files), func(f manifestFile) bool { return inSkill[f.Path] })
	}
	u.Changes = fileChanges(outside(old.Files, before), outside(u.Files, after))
	u.Status = statusUnchanged
	skillChanged := slices.ContainsFunc(u.Skills, func(k draftSkill) bool {
		prev, had := state.skill(k.Path)
		return !had || !slices.Contains(prev.Plugins, u.Name) || len(fileChanges(prev.Files, k.Files)) > 0
	})
	if len(u.Changes) > 0 || skillChanged {
		u.Status = statusChanged
	}
}

// skillPaths adds to paths where the files of a skill in folder lie in its plugin.
func skillPaths(paths map[string]bool, folder string, files []manifestFile) {
	for _, f := range files {
		paths[path.Join(folder, f.Path)] = true
	}
}

// fileChanges lists the files that differ between two manifests.
func fileChanges(before, after []manifestFile) []fileChange {
	old := map[string]manifestFile{}
	for _, f := range before {
		old[f.Path] = f
	}
	var out []fileChange
	for _, f := range after {
		prev, ok := old[f.Path]
		delete(old, f.Path)
		switch {
		case !ok:
			out = append(out, fileChange{Path: f.Path, Status: "added", After: f.SHA, Binary: f.Binary})
		case prev.SHA != f.SHA || prev.Executable != f.Executable:
			out = append(out, fileChange{
				Path: f.Path, Status: statusChanged, Before: prev.SHA, After: f.SHA,
				Binary: prev.Binary || f.Binary, ModeChanged: prev.SHA == f.SHA,
			})
		}
	}
	for _, f := range old {
		out = append(out, fileChange{Path: f.Path, Status: statusRemoved, Before: f.SHA, Binary: f.Binary})
	}
	slices.SortFunc(out, func(a, b fileChange) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// GetDraft returns a preview of the person who started it.
func (s *SourceService) GetDraft(ctx context.Context, tenantID string, actor Actor, id string) (DraftView, error) {
	d, err := s.store.GetDraft(ctx, tenantID, actor.ID, id)
	if err != nil {
		return DraftView{}, err
	}
	return s.draftView(d), nil
}

// GetDraftPlugin returns a plugin of a preview, reading it on first use. The
// commit it was read at is what an accept stores.
func (s *SourceService) GetDraftPlugin(ctx context.Context, tenantID string, actor Actor, id, name string) (DraftPluginView, error) {
	d, err := s.store.GetDraft(ctx, tenantID, actor.ID, id)
	if err != nil {
		return DraftPluginView{}, err
	}
	i := slices.IndexFunc(d.Data.Units, func(u draftUnit) bool { return u.Name == name })
	if i < 0 {
		return DraftPluginView{}, fmt.Errorf("%w: the preview has no plugin %q", ErrDraftNotFound, name)
	}
	unit := d.Data.Units[i]
	if unit.Read || unit.Reason != "" {
		return s.pluginView(ctx, d, unit)
	}
	blobs := map[string][]byte{}
	read, err := s.readUnit(ctx, tenantID, d.Data, unit, nil, blobs)
	if err == nil {
		read, err = storable(read)
	}
	if err != nil {
		return DraftPluginView{}, err
	}
	d, err = s.store.UpdateDraft(ctx, tenantID, actor.ID, id, func(data *draftData) (map[string][]byte, error) {
		// Another request may have read it first: that read is what was shown.
		if data.Units[i].Read {
			return nil, nil
		}
		data.Units[i] = read
		return blobs, nil
	})
	if err != nil {
		return DraftPluginView{}, err
	}
	return s.pluginView(ctx, d, d.Data.Units[i])
}

// GetDraftFile returns the text of one file of a skill in a preview, from the
// content stored with the draft. plugin, skill and file only look up what the
// preview lists; the blob SHA comes from the draft.
func (s *SourceService) GetDraftFile(ctx context.Context, tenantID string, actor Actor, id, plugin, skill, file string) (SkillFileContent, error) {
	d, err := s.store.GetDraft(ctx, tenantID, actor.ID, id)
	if err != nil {
		return SkillFileContent{}, err
	}
	f, ok := d.Data.file(plugin, skill, file)
	if !ok {
		return SkillFileContent{}, ErrFileNotFound
	}
	return fileContent(f, func() (string, error) {
		blobs, err := s.store.DraftBlobs(ctx, d.ID, []string{f.SHA})
		if err != nil {
			return "", err
		}
		data, ok := blobs[f.SHA]
		if !ok {
			return "", fmt.Errorf("the draft lists %s and does not hold it", f.SHA)
		}
		return string(data), nil
	})
}

// file returns the file a preview lists at these three names. An empty skill
// names a file of the plugin.
func (d draftData) file(plugin, skill, file string) (manifestFile, bool) {
	at := func(files []manifestFile) (manifestFile, bool) {
		i := slices.IndexFunc(files, func(f manifestFile) bool { return f.Path == file })
		if i < 0 {
			return manifestFile{}, false
		}
		return files[i], true
	}
	for _, u := range d.Units {
		if u.Name != plugin {
			continue
		}
		if skill == "" {
			return at(u.Files)
		}
		for _, k := range u.Skills {
			if k.Path == skill {
				return at(k.Files)
			}
		}
	}
	return manifestFile{}, false
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugOf makes a slug from a name.
func slugOf(name string) string {
	s := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 58 {
		s = strings.TrimRight(s[:58], "-")
	}
	if s == "" {
		s = "skills"
	}
	return s
}

// reservedSlug reports whether a repository cannot be imported under slug.
func reservedSlug(slug string) bool {
	return marketplace.ReservedSlug(slug) || slug == UploadsSlug || slug == repositorySlug
}

// target finds the source an import adds to, or a free slug for a new one.
func (s *SourceService) target(ctx context.Context, tenantID string, data *draftData) error {
	sources, err := s.store.ListSources(ctx, tenantID)
	if err != nil {
		return err
	}
	taken := map[string]bool{}
	for _, src := range sources {
		taken[src.Slug] = true
		same := src.Kind == data.Kind && strings.EqualFold(src.Owner, data.Owner) && strings.EqualFold(src.Repo, data.Repo) &&
			src.Folder == data.Folder && src.Ref == data.Ref && src.Catalog == data.Catalog
		if _, declared := s.declared.Find(tenantID, src.Slug); same && !declared {
			data.Slug, data.Name, data.Origin, data.SourceVersion = src.Slug, src.Name, src.Origin, src.Version
			return nil
		}
	}
	base := slugOf(data.Name)
	for n := 1; ; n++ {
		slug := base
		if n > 1 {
			slug = fmt.Sprintf("%s-%d", base, n)
		}
		if _, declared := s.declared.Find(tenantID, slug); !declared && !taken[slug] && !reservedSlug(slug) {
			data.Slug = slug
			return nil
		}
	}
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
