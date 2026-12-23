package skills

// Imported and uploaded sources are served as Marketplaces whose crawler reads
// the database (docs/adr/2026-12-23-skill-import-and-upload.md, section 6), so
// the cache, search, bundles and run delivery treat both alike.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/marketplace"
)

// storedSource is what a Marketplace that is served from the database holds.
type storedSource struct {
	id        string
	version   string
	name      string
	skills    int
	updatedAt time.Time
}

// readable reports whether m can be read: a declared Marketplace needs a
// usable key and fails closed without one, a stored one needs nothing.
func (m *Marketplace) readable() bool { return m.stored != nil || m.tokens != nil }

func storedMarketplace(s Source) *Marketplace {
	return &Marketplace{
		TenantID:    s.TenantID,
		Marketplace: marketplace.Marketplace{Slug: s.Slug, Origin: s.Origin, Owner: s.Owner, Repo: s.Repo, Ref: s.Ref},
		stored:      &storedSource{id: s.ID, version: s.ContentVersion, name: s.Name, skills: s.SkillCount, updatedAt: s.UpdatedAt},
	}
}

// declaredRegistry is the registry of the Marketplaces declared in files.
// *Registry implements it.
type declaredRegistry interface {
	Marketplaces(tenantID string) []*Marketplace
	Find(tenantID, slug string) (*Marketplace, bool)
	All() []*Marketplace
}

type sourceLister interface {
	ListSources(ctx context.Context, tenantID string) ([]Source, error)
}

// Catalog is every Marketplace of a tenant: the declared ones and the
// sources of the database. A declared slug wins.
type Catalog struct {
	declared declaredRegistry
	stored   sourceLister
}

// NewCatalog merges declared and stored.
func NewCatalog(declared declaredRegistry, stored sourceLister) *Catalog {
	return &Catalog{declared: declared, stored: stored}
}

// Marketplaces returns the tenant's declared Marketplaces, oldest first, then
// its sources by slug.
func (c *Catalog) Marketplaces(ctx context.Context, tenantID string) ([]*Marketplace, error) {
	out := slices.Clone(c.declared.Marketplaces(tenantID))
	sources, err := c.stored.ListSources(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for _, s := range sources {
		if _, declared := c.declared.Find(tenantID, s.Slug); !declared {
			out = append(out, storedMarketplace(s))
		}
	}
	return out, nil
}

// Find returns the tenant's Marketplace with this slug.
func (c *Catalog) Find(ctx context.Context, tenantID, slug string) (*Marketplace, bool, error) {
	if m, ok := c.declared.Find(tenantID, slug); ok {
		return m, true, nil
	}
	sources, err := c.stored.ListSources(ctx, tenantID)
	if err != nil {
		return nil, false, err
	}
	for _, s := range sources {
		if s.Slug == slug {
			return storedMarketplace(s), true, nil
		}
	}
	return nil, false, nil
}

// All returns the declared Marketplaces of every tenant. The check loop keeps
// only those current: a stored source changes only through this service.
func (c *Catalog) All() []*Marketplace { return c.declared.All() }

// storedReader reads the accepted files of a source.
type storedReader interface {
	GetSource(ctx context.Context, tenantID, slug string) (SourceState, error)
	Blobs(ctx context.Context, tenantID string, shas []string) (map[string][]byte, error)
}

// StoredCrawler reads stored sources from the database and every other
// Marketplace through the crawler it wraps.
type StoredCrawler struct {
	skillCrawler
	store storedReader
}

// NewStoredCrawler wraps declared.
func NewStoredCrawler(declared skillCrawler, store storedReader) *StoredCrawler {
	return &StoredCrawler{skillCrawler: declared, store: store}
}

// ResolveCommit returns the version of a stored source, a hash over its skills.
func (c *StoredCrawler) ResolveCommit(ctx context.Context, m *Marketplace, etag string) (string, string, error) {
	if m.stored == nil {
		return c.skillCrawler.ResolveCommit(ctx, m, etag)
	}
	return m.stored.version, "", nil
}

// Reusable is true for a stored source's head, which crawl limits do not shape.
func (c *StoredCrawler) Reusable(head marketplaceHead) bool {
	return strings.HasPrefix(head.Source, listShape+" stored ") || c.skillCrawler.Reusable(head)
}

// Crawl reads the skills of a stored source and caches their SKILL.md files.
func (c *StoredCrawler) Crawl(ctx context.Context, m *Marketplace, sha string, blobs tenantBlobs, budget int64) (skillList, error) {
	if m.stored == nil {
		return c.skillCrawler.Crawl(ctx, m, sha, blobs, budget)
	}
	state, err := c.store.GetSource(ctx, m.TenantID, m.Slug)
	if err != nil {
		return skillList{}, fmt.Errorf("read skill source %q: %w", m.Slug, err)
	}
	var want []string
	for _, s := range state.Skills {
		if len(s.Files) > 0 {
			want = append(want, s.Files[0].SHA)
		}
	}
	contents, err := c.store.Blobs(ctx, m.TenantID, want)
	if err != nil {
		return skillList{}, err
	}
	if err := blobs.SetBlobs(ctx, m.TenantID, contents, pendingTTL); err != nil {
		return skillList{}, err
	}
	now := time.Now().UTC()
	list := skillList{marketplaceHead: marketplaceHead{
		Source: m.source(), SHA: state.ContentVersion, SyncedAt: now.Truncate(time.Second), CrawledAt: now,
	}}
	files := map[string]manifestFile{}
	for _, s := range state.Skills {
		if len(s.Files) == 0 {
			continue
		}
		content, ok := contents[s.Files[0].SHA]
		if !ok {
			return skillList{}, fmt.Errorf("skill source %q: %w: %s", m.Slug, errFilesMissing, s.Path)
		}
		for _, f := range s.Files {
			files[f.SHA] = f
		}
		list.Skills = append(list.Skills, skillRecord{
			Path: s.Path, Name: s.Name, Title: s.Title, Description: s.Description, Version: s.Version,
			Tags: s.Tags, Tools: s.Tools, ManualOnly: s.ManualOnly,
			Content: string(content), BodyStart: s.BodyStart, Files: s.Files, Omitted: s.Omitted,
		})
	}
	list.SkillCount, list.Bytes = len(list.Skills), commitBytes(files)
	return list, nil
}

// FetchBlob reads a file Redis evicted, by its blob SHA.
func (c *StoredCrawler) FetchBlob(ctx context.Context, m *Marketplace, f manifestFile) ([]byte, error) {
	if m.stored == nil {
		return c.skillCrawler.FetchBlob(ctx, m, f)
	}
	contents, err := c.store.Blobs(ctx, m.TenantID, []string{f.SHA})
	if err != nil {
		return nil, err
	}
	data, ok := contents[f.SHA]
	if !ok {
		return nil, fmt.Errorf("%w: %s is no longer stored", ErrFileNotFound, f.SHA)
	}
	return data, nil
}
