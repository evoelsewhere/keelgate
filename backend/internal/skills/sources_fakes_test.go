package skills

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha1" // #nosec G505 -- names a fake commit.
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
)

// fakeRepos serves repositories by "owner/repo". A branch points at a commit,
// and each commit keeps its files.
type fakeRepos struct {
	// archives counts the downloads.
	archives int
	mu       sync.Mutex
	refs     map[string]map[string]string
	commits  map[string]map[string]string
	// private repositories are read with this token only.
	private map[string]string
	// web is the web address, github.com's when empty.
	web string
	// down makes every call fail, as GitHub that cannot be reached.
	down   bool
	tokens []string
}

func newFakeRepos() *fakeRepos {
	return &fakeRepos{refs: map[string]map[string]string{}, commits: map[string]map[string]string{}, private: map[string]string{}}
}

// linkTo is the content of a file that is a symbolic link to target.
func linkTo(target string) string { return linkMark + target }

const linkMark = "\x00link:"

// push commits files to the branch of a repository and returns the commit.
func (f *fakeRepos) push(repo, branch string, files map[string]string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, _ := json.Marshal(files)
	sum := sha1.Sum(append(data, []byte(repo)...)) // #nosec G401
	sha := hex.EncodeToString(sum[:])
	f.commits[sha] = maps.Clone(files)
	if f.refs[repo] == nil {
		f.refs[repo] = map[string]string{}
	}
	f.refs[repo]["refs/heads/"+branch] = sha
	if branch == "main" {
		f.refs[repo]["HEAD"] = sha
	}
	return sha
}

func (f *fakeRepos) Host() string   { return "github.com" }
func (f *fakeRepos) WebURL() string { return cmp.Or(f.web, "https://github.com") }

func (f *fakeRepos) access(token, repo string) error {
	f.tokens = append(f.tokens, repo+" "+token)
	if f.down {
		return ghclient.ErrUnavailable
	}
	if want, ok := f.private[repo]; (ok && token != want) || f.refs[repo] == nil {
		return ghclient.ErrNotFound
	}
	return nil
}

func (f *fakeRepos) ListRefs(_ context.Context, token, owner, repo string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.access(token, owner+"/"+repo); err != nil {
		return nil, err
	}
	return maps.Clone(f.refs[owner+"/"+repo]), nil
}

func (f *fakeRepos) GetArchive(_ context.Context, token, owner, repo, sha string, read func(io.Reader) error) error {
	f.mu.Lock()
	err := f.access(token, owner+"/"+repo)
	files, ok := f.commits[sha]
	f.archives++
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return ghclient.ErrNotFound
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if target, link := strings.CutPrefix(files[p], linkMark); link {
			if err := tw.WriteHeader(&tar.Header{Name: repo + "-" + sha + "/" + p, Typeflag: tar.TypeSymlink, Linkname: target}); err != nil {
				return err
			}
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: repo + "-" + sha + "/" + p, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(files[p]))}); err != nil {
			return err
		}
		if _, err := tw.Write([]byte(files[p])); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return read(&buf)
}

// memSources is an in-memory source repository. Bundles are those of memBundles.
type memSources struct {
	bundles *memBundles

	mu      sync.Mutex
	write   sync.Mutex
	sources map[string]SourceState
	blobs   map[string][]byte
	drafts  map[string]draft
	files   map[string]map[string][]byte
	due     []Source
	events  []events.Event
	once    map[string]bool
}

func newMemSources(bundles *memBundles) *memSources {
	return &memSources{
		bundles: bundles, sources: map[string]SourceState{}, blobs: map[string][]byte{}, drafts: map[string]draft{},
		files: map[string]map[string][]byte{}, once: map[string]bool{},
	}
}

// clone copies a state, so a caller's change is not stored until it saves.
func clone[T any](v T) T {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return out
}

func (m *memSources) Write(ctx context.Context, _ string, fn func(context.Context) error) error {
	m.write.Lock()
	defer m.write.Unlock()
	return fn(ctx)
}

func (m *memSources) read(s SourceState) SourceState {
	s = clone(s)
	s.SkillCount = len(s.Skills)
	s.UpdateAvailable = updateAvailable(s.Source, s.Plugins)
	return s
}

func (m *memSources) ListSources(_ context.Context, tenantID string) ([]Source, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Source
	for _, key := range slices.Sorted(maps.Keys(m.sources)) {
		if s := m.sources[key]; s.TenantID == tenantID {
			out = append(out, m.read(s).Source)
		}
	}
	return out, nil
}

func (m *memSources) GetSource(_ context.Context, tenantID, slug string) (SourceState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sources[tenantID+"/"+slug]
	if !ok {
		return SourceState{}, ErrSourceNotFound
	}
	return m.read(s), nil
}

func (m *memSources) SaveSource(_ context.Context, state SourceState, blobs map[string][]byte, tenantBytes int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for sha, data := range blobs {
		m.blobs[state.TenantID+"/"+sha] = data
	}
	for _, f := range storedFiles(state) {
		if _, ok := m.blobs[state.TenantID+"/"+f.SHA]; !ok {
			panic("a file is referred to and not stored: " + f.Path)
		}
	}
	var held int64
	for key, data := range m.blobs {
		if strings.HasPrefix(key, state.TenantID+"/") {
			held += int64(len(data))
		}
	}
	if tenantBytes > 0 && held > tenantBytes {
		return ErrMarketplaceTooLarge
	}
	m.sources[state.TenantID+"/"+state.Slug] = clone(state)
	m.collect()
	return nil
}

// storedFiles are the files of the skills and plugins of s.
func storedFiles(s SourceState) []manifestFile {
	var out []manifestFile
	for _, k := range s.Skills {
		out = append(out, k.Files...)
	}
	for _, p := range s.Plugins {
		out = append(out, p.Files...)
	}
	return out
}

// collect drops the blobs no skill or plugin refers to.
func (m *memSources) collect() {
	used := map[string]bool{}
	for _, s := range m.sources {
		for _, f := range storedFiles(s) {
			used[s.TenantID+"/"+f.SHA] = true
		}
	}
	maps.DeleteFunc(m.blobs, func(key string, _ []byte) bool { return !used[key] })
}

func (m *memSources) SaveSettings(_ context.Context, state SourceState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := state.TenantID + "/" + state.Slug
	s := m.sources[key]
	s.Programs, s.Options, s.Servers = clone(state.Programs), clone(state.Options), clone(state.Servers)
	m.sources[key] = s
	return nil
}

func (m *memSources) DeleteSource(_ context.Context, tenantID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.sources, func(_ string, s SourceState) bool { return s.TenantID == tenantID && s.ID == id })
	m.collect()
	return nil
}

func (m *memSources) Blobs(_ context.Context, tenantID string, shas []string) (map[string][]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string][]byte{}
	for _, sha := range shas {
		if data, ok := m.blobs[tenantID+"/"+sha]; ok {
			out[sha] = data
		}
	}
	return out, nil
}

func (m *memSources) InsertDraft(_ context.Context, d draft, blobs map[string][]byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d.Data = clone(d.Data)
	m.drafts[d.ID], m.files[d.ID] = d, maps.Clone(blobs)
	return nil
}

func (m *memSources) GetDraft(_ context.Context, tenantID, createdBy, id string) (draft, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.drafts[id]
	if !ok || d.TenantID != tenantID || d.CreatedBy != createdBy || !d.ExpiresAt.After(time.Now()) {
		return draft{}, ErrDraftNotFound
	}
	d.Data = clone(d.Data)
	return d, nil
}

func (m *memSources) UpdateDraft(ctx context.Context, tenantID, createdBy, id string, apply func(*draftData) (map[string][]byte, error)) (draft, error) {
	d, err := m.GetDraft(ctx, tenantID, createdBy, id)
	if err != nil {
		return d, err
	}
	blobs, err := apply(&d.Data)
	if err != nil {
		return d, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.drafts[id] = d
	if m.files[id] == nil {
		m.files[id] = map[string][]byte{}
	}
	maps.Copy(m.files[id], blobs)
	return d, nil
}

func (m *memSources) DraftBlobs(_ context.Context, id string, shas []string) (map[string][]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string][]byte{}
	for _, sha := range shas {
		if data, ok := m.files[id][sha]; ok {
			out[sha] = data
		}
	}
	return out, nil
}

func (m *memSources) DeleteDraft(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.drafts, id)
	delete(m.files, id)
	return nil
}

func (m *memSources) DeleteExpiredDrafts(context.Context) error { return nil }

func (m *memSources) ClaimDueSources(context.Context, time.Duration, int) ([]Source, error) {
	return m.due, nil
}

func (m *memSources) RecordCheck(_ context.Context, state SourceState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := state.TenantID + "/" + state.Slug
	s := m.sources[key]
	s.LatestCommit, s.CheckedAt, s.CheckError = state.LatestCommit, state.CheckedAt, state.CheckError
	for i, p := range s.Plugins {
		if next, ok := state.plugin(p.Name); ok {
			s.Plugins[i].LatestCommit = next.LatestCommit
		}
	}
	m.sources[key] = s
	return nil
}

func (m *memSources) Publish(_ context.Context, e events.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, e)
	return nil
}

func (m *memSources) PublishOnce(ctx context.Context, key string, e events.Event) error {
	if m.once[key] {
		return nil
	}
	m.once[key] = true
	return m.Publish(ctx, e)
}

func (m *memSources) SourceBundles(ctx context.Context, tenantID, slug, sourceID string) ([]Bundle, error) {
	all, err := m.bundles.ListBundles(ctx, tenantID)
	out := slices.DeleteFunc(all, func(b Bundle) bool {
		holds := slices.ContainsFunc(b.Skills, func(r SkillRef) bool { return r.Marketplace == slug }) ||
			slices.ContainsFunc(b.Plugins, func(r PluginRef) bool { return r.Source == slug })
		return !holds && (sourceID == "" || b.SourceID != sourceID)
	})
	for i := range out {
		if out[i].SourceID == sourceID && sourceID != "" {
			out[i].SourceSlug = slug
		}
	}
	slices.SortFunc(out, func(a, b Bundle) int { return strings.Compare(a.Slug, b.Slug) })
	return out, err
}

func (m *memSources) BundleSlugTaken(_ context.Context, tenantID, slug string) (bool, error) {
	m.bundles.mu.Lock()
	defer m.bundles.mu.Unlock()
	_, ok := m.bundles.rows[tenantID+"/"+slug]
	return ok, nil
}

func (m *memSources) CreateSourceBundle(ctx context.Context, b Bundle) error {
	_, err := m.bundles.CreateBundle(ctx, b)
	return err
}

func (m *memSources) SetBundleSkills(_ context.Context, before Bundle, skills []SkillRef) error {
	m.bundles.mu.Lock()
	defer m.bundles.mu.Unlock()
	key := before.TenantID + "/" + before.Slug
	b := m.bundles.rows[key]
	b.Skills = skills
	m.bundles.rows[key] = b
	return nil
}

type fakeTenants map[string]bool

// APIAuthoringEnabled is true unless the tenant is locked.
func (f fakeTenants) APIAuthoringEnabled(tenantID string) bool { return !f[tenantID] }

// fakeDeclared is the registry of declared Marketplaces.
type fakeDeclared map[string][]*Marketplace

func (f fakeDeclared) Marketplaces(tenantID string) []*Marketplace { return f[tenantID] }

func (f fakeDeclared) Find(tenantID, slug string) (*Marketplace, bool) {
	m, ok, _ := fakeRegistry(f).Find(context.Background(), tenantID, slug)
	return m, ok
}

func (f fakeDeclared) All() []*Marketplace { return fakeRegistry(f).All() }

// fakeRepositoryTokens has one integration per tenant, for one owner.
type fakeRepositoryTokens map[string]string

func (f fakeRepositoryTokens) Token(_ context.Context, tenantID, integration, owner, repo string) (string, error) {
	token, ok := f[tenantID+"/"+integration+"/"+owner]
	if !ok {
		return "", ErrIntegration
	}
	return token + ":" + repo, nil
}

type sourceFixture struct {
	repos    *fakeRepos
	store    *memSources
	bundles  *memBundles
	declared fakeDeclared
	tenants  fakeTenants
	tokens   fakeRepositoryTokens
	cache    *memStore
	sources  *SourceService
	skills   *Service
	runs     *BundleService
}

var sourceTestLimits = Limits{SkillsPerMarketplace: 20, FilesPerSkill: 10, BytesPerFile: 4 << 10, SkillMdBytesPerMarketplace: 64 << 10, ArchiveBytes: 1 << 20}

func newSourceFixture(t *testing.T) *sourceFixture {
	t.Helper()
	f := &sourceFixture{
		repos: newFakeRepos(), bundles: newMemBundles(), declared: fakeDeclared{}, tenants: fakeTenants{},
		tokens: fakeRepositoryTokens{}, cache: newMemStore(),
	}
	f.store = newMemSources(f.bundles)
	f.sources = NewSourceService(f.store, f.repos, f.tokens, f.declared, f.tenants, sourceTestLimits, 1<<20, discard())
	f.restart()
	return f
}

// restart builds the serving side again, as a new process with an empty Redis.
func (f *sourceFixture) restart() {
	f.cache = newMemStore()
	catalog := NewCatalog(f.declared, f.store)
	crawler := NewStoredCrawler(failingCrawler{err: ghclient.ErrUnavailable}, f.store)
	f.skills = NewService(catalog, f.cache, crawler, time.Hour, 1<<20, discard())
	f.skills.WithPlugins(f.store)
	f.runs = NewBundleService(f.bundles, catalog, f.skills, RunLimits{SkillBytes: 1 << 20}, discard()).WithPlugins(f.store)
}
