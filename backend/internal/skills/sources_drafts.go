package skills

// A draft is what a person previews before anything is saved. It holds the
// commits that were read and their files, so what was previewed is what an
// accept stores.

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
}

// fileChange is one file that differs, by the blob SHA before and after.
type fileChange struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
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
}

// NewSourceService returns a SourceService whose sources are held to limits
// and tenantBytes.
func NewSourceService(store sourceStore, repos repositories, tokens repositoryTokens, declared declaredRegistry, tenants authoringSwitch, limits Limits, tenantBytes int64, logger logging.Logger) *SourceService {
	return &SourceService{
		store: store, repos: repos, tokens: tokens, declared: declared, tenants: tenants,
		limits: limits, tenantBytes: tenantBytes, logger: logger, reads: semaphore.NewWeighted(sourceReads),
	}
}

func (s *SourceService) writable(tenantID string) error {
	if !s.tenants.APIAuthoringEnabled(tenantID) {
		return declarative.ErrAPIAuthoringDisabled
	}
	return nil
}

func (s *SourceService) rules() source.Rules {
	return source.Rules{MaxFileBytes: s.limits.BytesPerFile, IsText: isTextPath}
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

// tree reads the files below folder at commit sha.
func (s *SourceService) tree(ctx context.Context, token, owner, repo, sha, folder string) (source.Tree, error) {
	if err := s.reads.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	defer s.reads.Release(1)
	kept := int64(sourceKeptBytes)
	if s.limits.ArchiveBytes > 0 {
		kept = min(kept, s.limits.ArchiveBytes)
	}
	var out source.Tree
	err := s.repos.GetArchive(ctx, token, owner, repo, sha, func(r io.Reader) error {
		var err error
		out, err = source.ReadTarGz(r, folder, s.rules(), source.TarLimits{
			Received: sourceReceivedBytes, Unpacked: sourceUnpackedBytes, Entries: sourceEntries, Kept: kept,
		})
		return err
	})
	if err != nil {
		return nil, repositoryError(err)
	}
	return out, nil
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
	tree, err := s.tree(ctx, token, addr.Owner, addr.Repo, commit, folder)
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
		unit, err := s.repositoryUnit(ctx, tenantID, data, tree, blobs, "")
		if err != nil {
			return DraftView{}, err
		}
		data.Units = []draftUnit{unit}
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
	d := draft{ID: uuid.NewString(), TenantID: tenantID, CreatedBy: actor.ID, Data: data, ExpiresAt: time.Now().UTC().Add(draftTTL)}
	if err := s.store.InsertDraft(ctx, d, blobs); err != nil {
		return DraftView{}, err
	}
	return s.draftView(d), nil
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

// repositoryUnit reads a repository without a catalog: one plugin when its
// root has a manifest, else every folder with a SKILL.md. keep is the name the
// unit has in an existing source, "" for a new preview, which needs a skill.
func (s *SourceService) repositoryUnit(ctx context.Context, tenantID string, data draftData, tree source.Tree, blobs map[string][]byte, keep string) (draftUnit, error) {
	name := data.Repo
	if data.Folder != "" {
		name = path.Base(data.Folder)
	}
	u := draftUnit{Name: name, Owner: data.Owner, Repo: data.Repo, Folder: data.Folder, Ref: data.Ref, Commit: data.Commit, Read: true}
	var folders []source.SkillFolder
	if man, ok := source.ReadManifest(tree, ""); ok {
		if man.Name != "" && !strings.ContainsAny(man.Name, "/\\?#%") {
			u.Name = man.Name
		}
		plugin := source.ReadPlugin(tree, source.Entry{Name: u.Name}, man.Format, true)
		u.Plugin, u.Description, u.LeftOut, folders = true, plugin.Description, plugin.LeftOut, plugin.Skills
	} else {
		folders = source.FindSkills(tree)
	}
	if keep != "" {
		u.Name = keep
	} else if len(folders) == 0 {
		return u, fmt.Errorf("%w: no SKILL.md was found", ErrInvalidSource)
	}
	root := data.Repo
	u.Skills = s.draftSkills(folders, func(folder, _ string) string {
		if folder == "" {
			return root
		}
		return folder
	}, blobs)
	return u, s.compare(ctx, tenantID, data, &u)
}

// scriptExtensions mark the files an agent may run.
var scriptExtensions = map[string]bool{
	".sh": true, ".bash": true, ".zsh": true, ".ps1": true, ".py": true, ".js": true, ".mjs": true, ".cjs": true,
	".ts": true, ".rb": true, ".pl": true, ".php": true, ".lua": true,
}

// draftSkills parses each folder and holds it to the limits of a skill. pathOf
// gives the path of a skill from its folder and name. The files go to blobs.
func (s *SourceService) draftSkills(folders []source.SkillFolder, pathOf func(folder, name string) string, blobs map[string][]byte) []draftSkill {
	var out []draftSkill
	seen := map[string]bool{}
	for _, f := range folders {
		k := draftSkill{Omitted: f.Omitted, Warnings: f.Warnings}
		var md []byte
		if len(f.Files) > 0 && f.Files[0].Path == skillFileName {
			md = f.Files[0].Data
		}
		fm, err := parseSkillFrontmatter(string(md))
		switch {
		case md == nil:
			k.Problem = "SKILL.md is " + omittedReason(f.Omitted, skillFileName)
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
		k.Files = append(k.Files, manifestFile{SkillFileInfo: SkillFileInfo{Path: file.Path, Size: int64(len(file.Data)), Executable: file.Executable}, SHA: sha})
		if file.Executable || scriptExtensions[strings.ToLower(path.Ext(file.Path))] {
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
	// An upload adds to what was uploaded before and removes nothing.
	if data.Kind == kindUpload {
		return nil
	}
	prev, imported := state.plugin(u.Name)
	for _, old := range state.Skills {
		if imported && !present[old.Path] && slices.Contains(old.Plugins, prev.Name) {
			u.Skills = append(u.Skills, draftSkill{
				Path: old.Path, Name: old.Name, Title: old.Title, Description: old.Description,
				Status: statusRemoved, Changes: fileChanges(old.Files, nil),
			})
		}
	}
	return nil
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
			out = append(out, fileChange{Path: f.Path, Status: "added", After: f.SHA})
		case prev.SHA != f.SHA || prev.Executable != f.Executable:
			out = append(out, fileChange{Path: f.Path, Status: statusChanged, Before: prev.SHA, After: f.SHA})
		}
	}
	for _, f := range old {
		out = append(out, fileChange{Path: f.Path, Status: statusRemoved, Before: f.SHA})
	}
	slices.SortFunc(out, func(a, b fileChange) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// readUnit reads the plugin of a catalog unit. tree is the files below the
// source's folder at the draft's commit, or nil to read them.
func (s *SourceService) readUnit(ctx context.Context, tenantID string, data draftData, u draftUnit, tree source.Tree, blobs map[string][]byte) (draftUnit, error) {
	// The token reads the source's repository and no other, so a catalog
	// cannot reach another private repository of the integration.
	var token string
	if strings.EqualFold(u.Owner, data.Owner) && strings.EqualFold(u.Repo, data.Repo) {
		var err error
		if token, err = s.token(ctx, tenantID, data.Integration, u.Owner, u.Repo); err != nil {
			return u, err
		}
	}
	if u.Commit == "" {
		refs, err := s.refs(ctx, token, u.Owner, u.Repo)
		if err != nil {
			return u, err
		}
		commit, ok := refs.Commit(u.Ref)
		if !ok {
			return u, fmt.Errorf("%w: %s/%s has no %q", ErrRepositoryNotFound, u.Owner, u.Repo, u.Ref)
		}
		u.Commit = commit
	}
	local := data.sameRepository(u)
	var root source.Tree
	if local && tree != nil {
		root = tree.Sub(u.Entry.Source.Path)
	} else {
		var err error
		if root, err = s.tree(ctx, token, u.Owner, u.Repo, u.Commit, u.Folder); err != nil {
			return u, err
		}
	}
	plugin := source.ReadPlugin(root, u.Entry, data.Format, local && u.Entry.Source.Path == "")
	base := u.Name
	if local {
		base = u.Entry.Source.Path
	}
	u.Skills = s.draftSkills(plugin.Skills, func(folder, _ string) string {
		if p := path.Join(base, folder); p != "" && p != "." {
			return p
		}
		return data.Repo
	}, blobs)
	u.Read, u.LeftOut, u.Warnings = true, plugin.LeftOut, nil
	if u.Description == "" {
		u.Description = plugin.Description
	}
	return u, s.compare(ctx, tenantID, data, &u)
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
	if limit := s.limits.BytesPerFile; limit > 0 && f.Size > limit {
		return SkillFileContent{}, fmt.Errorf("%w: the file is over bytesPerFile (%d)", source.ErrTooLarge, limit)
	}
	blobs, err := s.store.DraftBlobs(ctx, d.ID, []string{f.SHA})
	if err != nil {
		return SkillFileContent{}, err
	}
	data, ok := blobs[f.SHA]
	if !ok {
		return SkillFileContent{}, fmt.Errorf("the draft lists %s and does not hold it", f.SHA)
	}
	return SkillFileContent{Path: f.Path, Content: string(data)}, nil
}

// file returns the file a preview lists at these three names.
func (d draftData) file(plugin, skill, file string) (manifestFile, bool) {
	for _, u := range d.Units {
		if u.Name != plugin {
			continue
		}
		for _, k := range u.Skills {
			if k.Path != skill {
				continue
			}
			if i := slices.IndexFunc(k.Files, func(f manifestFile) bool { return f.Path == file }); i >= 0 {
				return k.Files[i], true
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
func reservedSlug(slug string) bool { return marketplace.ReservedSlug(slug) || slug == UploadsSlug }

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
