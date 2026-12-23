package skills

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// CreateDraftRequest is the body of POST /v1/skill-drafts.
type CreateDraftRequest struct {
	Address string `json:"address"`
	// Catalog picks one of several catalogs of the repository.
	Catalog string `json:"catalog,omitempty"`
	// Integration names the connected GitHub integration of a private repository.
	Integration string `json:"integration,omitempty"`
}

// CatalogChoice is one catalog of a repository.
type CatalogChoice struct {
	Path    string        `json:"path"`
	Format  source.Format `json:"format"`
	Plugins int           `json:"plugins"`
}

// DraftTarget is the source an accept writes.
type DraftTarget struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	// Exists means the accept adds to or updates a stored source.
	Exists      bool   `json:"exists"`
	Origin      string `json:"origin"`
	Repository  string `json:"repository,omitempty"`
	Folder      string `json:"folder,omitempty"`
	Ref         string `json:"ref,omitempty"`
	Commit      string `json:"commit,omitempty"`
	Integration string `json:"integration,omitempty"`
}

// DraftView is a preview. Plugins carry their skills only once read.
type DraftView struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expiresAt"`
	Kind      string    `json:"kind"`
	// Update means the accept takes the whole preview as the new version.
	Update bool        `json:"update"`
	Source DraftTarget `json:"source"`
	// GitHubWebURL is the web address the repositories of the preview are below.
	GitHubWebURL string            `json:"githubWebUrl"`
	Catalog      string            `json:"catalog,omitempty"`
	Catalogs     []CatalogChoice   `json:"catalogs"`
	Plugins      []DraftPluginView `json:"plugins"`
}

// DraftPluginView is one plugin of a preview. A source without plugins has one
// with plugin false.
type DraftPluginView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Plugin      bool   `json:"plugin"`
	Repository  string `json:"repository,omitempty"`
	Ref         string `json:"ref,omitempty"`
	Commit      string `json:"commit,omitempty"`
	// Reason says why the plugin cannot be imported.
	Reason string `json:"reason,omitempty"`
	// Read means the skills below are those of Commit.
	Read     bool             `json:"read"`
	Skills   []DraftSkillView `json:"skills"`
	LeftOut  []source.Part    `json:"leftOut"`
	Warnings []string         `json:"warnings"`
	// What the plugin holds besides its skills, set once it is read.
	Version      string               `json:"version"`
	Title        string               `json:"title"`
	Author       PluginAuthor         `json:"author"`
	License      string               `json:"license"`
	Homepage     string               `json:"homepage"`
	Format       string               `json:"format"`
	ManifestPath string               `json:"manifestPath"`
	Manifest     string               `json:"manifest"`
	Readme       string               `json:"readme"`
	Components   []ComponentView      `json:"components"`
	Files        []SkillFileInfo      `json:"files"`
	Omitted      []source.OmittedFile `json:"omitted"`
	Options      []OptionView         `json:"options"`
	Dependencies []DependencyView     `json:"dependencies"`
	Network      json.RawMessage      `json:"network"`
	Status       string               `json:"status,omitempty"`
	Changes      []FileChangeView     `json:"changes"`
}

// DraftSkillView is one skill of a preview.
type DraftSkillView struct {
	Path        string               `json:"path"`
	Name        string               `json:"name"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Version     *string              `json:"version"`
	Tags        []string             `json:"tags"`
	Tools       []string             `json:"tools"`
	ManualOnly  bool                 `json:"manualOnly"`
	Files       []SkillFileInfo      `json:"files"`
	Scripts     []string             `json:"scripts"`
	Omitted     []source.OmittedFile `json:"omitted"`
	Warnings    []string             `json:"warnings"`
	// Problem says why the skill cannot be imported.
	Problem string `json:"problem,omitempty"`
	// Status is new, changed, unchanged or removed.
	Status      string             `json:"status,omitempty"`
	Changes     []FileChangeView   `json:"changes"`
	Folder      string             `json:"folder"`
	Frontmatter []source.Field     `json:"frontmatter"`
	References  []source.Reference `json:"references"`
}

// FileChangeView is one file that differs. Before and After are its contents,
// given on the plugin route only.
type FileChangeView struct {
	Path        string  `json:"path"`
	Status      string  `json:"status"`
	Before      *string `json:"before,omitempty"`
	After       *string `json:"after,omitempty"`
	Binary      bool    `json:"binary,omitempty"`
	ModeChanged bool    `json:"modeChanged,omitempty"`
}

func draftView(d draft) DraftView {
	data := d.Data
	v := DraftView{
		ID: d.ID, ExpiresAt: d.ExpiresAt, Kind: data.Kind, Update: data.Update, Catalog: data.Catalog,
		Catalogs: append([]CatalogChoice{}, data.Catalogs...), Plugins: []DraftPluginView{},
		Source: DraftTarget{
			Slug: data.Slug, Name: data.Name, Exists: data.SourceVersion > 0, Origin: data.Origin,
			Folder: data.Folder, Ref: data.Ref, Commit: data.Commit, Integration: data.Integration,
		},
	}
	if data.Owner != "" {
		v.Source.Repository = data.Owner + "/" + data.Repo
	}
	for _, u := range data.Units {
		v.Plugins = append(v.Plugins, unitView(u))
	}
	return v
}

func unitView(u draftUnit) DraftPluginView {
	v := DraftPluginView{
		Name: u.Name, Description: u.Description, Plugin: u.Plugin, Ref: u.Ref, Commit: u.Commit, Reason: u.Reason, Read: u.Read,
		Skills: []DraftSkillView{}, LeftOut: append([]source.Part{}, u.LeftOut...), Warnings: nonNil(u.Warnings),
	}
	if u.Owner != "" {
		v.Repository = u.Owner + "/" + u.Repo
	}
	v.Version, v.Title, v.Author = u.Version, u.Title, PluginAuthor{Name: u.AuthorName, URL: u.AuthorURL}
	v.License, v.Homepage, v.Format = u.License, u.Homepage, u.Format
	v.ManifestPath, v.Manifest, v.Readme = u.ManifestPath, u.Manifest, u.Readme
	v.Files, v.Omitted = fileInfos(u.Files), append([]source.OmittedFile{}, u.Omitted...)
	v.Network, v.Status, v.Changes = rawList(u.Network), u.Status, changeViews(u.Changes)
	v.Components, v.Options, v.Dependencies = []ComponentView{}, []OptionView{}, []DependencyView{}
	for _, d := range u.Dependencies {
		v.Dependencies = append(v.Dependencies, DependencyView{PluginDependency: d})
	}
	for _, k := range u.Skills {
		sv := DraftSkillView{
			Path: k.Path, Name: k.Name, Title: k.Title, Description: k.Description, Version: k.Version,
			Tags: nonNil(k.Tags), Tools: nonNil(k.Tools), ManualOnly: k.ManualOnly, Files: []SkillFileInfo{},
			Scripts: nonNil(k.Scripts), Omitted: append([]source.OmittedFile{}, k.Omitted...), Warnings: nonNil(k.Warnings),
			Problem: k.Problem, Status: k.Status, Changes: changeViews(k.Changes), Folder: k.Folder,
			Frontmatter: append([]source.Field{}, k.Frontmatter...), References: append([]source.Reference{}, k.References...),
		}
		sv.Files = fileInfos(k.Files)
		v.Skills = append(v.Skills, sv)
	}
	return v
}

func changeViews(changes []fileChange) []FileChangeView {
	out := []FileChangeView{}
	for _, c := range changes {
		out = append(out, FileChangeView{Path: c.Path, Status: c.Status, Binary: c.Binary, ModeChanged: c.ModeChanged})
	}
	return out
}

// pluginView adds to the view of u what depends on what the tenant holds: the
// acceptances and option values, and the contents of each changed text file.
func (s *SourceService) pluginView(ctx context.Context, d draft, u draftUnit) (DraftPluginView, error) {
	v := unitView(u)
	state, err := s.targetState(ctx, d.TenantID, d.Data)
	if err != nil {
		return DraftPluginView{}, err
	}
	plugin := SourcePlugin{Name: u.Name, IsPlugin: u.Plugin, Components: u.Components, Files: u.Files, Options: u.Options}
	v.Components, v.Options = componentViews(&state, plugin), optionViews(&state, plugin)
	if v.Dependencies, err = s.dependencies(ctx, d.TenantID, u.Dependencies); err != nil {
		return DraftPluginView{}, err
	}

	return v, s.fillContents(ctx, d, u, &v)
}

// fillContents adds to v the contents of each changed text file of u.
func (s *SourceService) fillContents(ctx context.Context, d draft, u draftUnit, v *DraftPluginView) error {
	all := slices.Clone(u.Changes)
	for _, k := range u.Skills {
		all = append(all, k.Changes...)
	}
	var before, after []string
	for _, c := range all {
		// A file that is not text is not shown, and one that is new has nothing
		// to compare with.
		if c.Binary {
			continue
		}
		if c.Before != "" {
			before = append(before, c.Before)
		}
		if c.After != "" {
			after = append(after, c.After)
		}
	}
	if len(before)+len(after) == 0 {
		return nil
	}
	old, err := s.store.Blobs(ctx, d.TenantID, before)
	if err != nil {
		return err
	}
	fresh, err := s.store.DraftBlobs(ctx, d.ID, after)
	if err != nil {
		return err
	}
	fillChanges(v.Changes, u.Changes, old, fresh)
	for i, k := range u.Skills {
		fillChanges(v.Skills[i].Changes, k.Changes, old, fresh)
	}
	return nil
}

func fillChanges(views []FileChangeView, changes []fileChange, old, fresh map[string][]byte) {
	content := func(blobs map[string][]byte, sha string) *string {
		data, ok := blobs[sha]
		if sha == "" || !ok || isBinary(data) {
			return nil
		}
		s := string(data)
		return &s
	}
	for j, c := range changes {
		if !c.Binary {
			views[j].Before, views[j].After = content(old, c.Before), content(fresh, c.After)
		}
	}
}

// targetState is the source a preview adds to, empty for a new one.
func (s *SourceService) targetState(ctx context.Context, tenantID string, data draftData) (SourceState, error) {
	if data.SourceVersion == 0 {
		return SourceState{}, nil
	}
	state, err := s.store.GetSource(ctx, tenantID, data.Slug)
	if errors.Is(err, ErrSourceNotFound) {
		return SourceState{}, nil
	}
	return state, err
}

// PersonView is who did something.
type PersonView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SourceSummary is one source in GET /v1/skill-sources.
type SourceSummary struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Origin string `json:"origin"`
	// Declared sources come from files and are read-only.
	Declared bool `json:"declared"`
	// GitHubWebURL is the web address Repository is below.
	GitHubWebURL    string      `json:"githubWebUrl"`
	Repository      string      `json:"repository,omitempty"`
	Folder          string      `json:"folder,omitempty"`
	Ref             string      `json:"ref,omitempty"`
	Integration     string      `json:"integration,omitempty"`
	Commit          string      `json:"commit,omitempty"`
	LatestCommit    string      `json:"latestCommit,omitempty"`
	UpdateAvailable bool        `json:"updateAvailable"`
	Follow          bool        `json:"follow"`
	CheckedAt       *time.Time  `json:"checkedAt,omitempty"`
	CheckError      string      `json:"checkError,omitempty"`
	SkillCount      *int        `json:"skillCount"`
	Version         int64       `json:"version,omitempty"`
	CreatedBy       *PersonView `json:"createdBy,omitempty"`
	CreatedAt       *time.Time  `json:"createdAt,omitempty"`
	UpdatedBy       *PersonView `json:"updatedBy,omitempty"`
	UpdatedAt       *time.Time  `json:"updatedAt,omitempty"`
}

// ListSourcesResponse is the response of GET /v1/skill-sources.
type ListSourcesResponse struct {
	Sources []SourceSummary `json:"sources"`
}

// SourceDetail is the response of GET /v1/skill-sources/{slug}. A declared
// source lists no plugins or skills: GET /v1/marketplaces/skills does.
type SourceDetail struct {
	SourceSummary
	Plugins []SourcePluginView `json:"plugins"`
	Skills  []SourceSkillView  `json:"skills"`
	// Bundles hold skills of the source or were made from it.
	Bundles []SourceBundleView `json:"bundles"`
}

// SourcePluginView is an imported plugin.
type SourcePluginView struct {
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Plugin       bool           `json:"plugin"`
	Whole        bool           `json:"whole"`
	Repository   string         `json:"repository,omitempty"`
	Folder       string         `json:"folder,omitempty"`
	Ref          string         `json:"ref,omitempty"`
	Commit       string         `json:"commit,omitempty"`
	LatestCommit string         `json:"latestCommit,omitempty"`
	LeftOut      []source.Part  `json:"leftOut"`
	Title        string         `json:"title"`
	Version      string         `json:"version"`
	Counts       map[string]int `json:"counts"`
	Programs     ProgramCounts  `json:"programs"`
}

// SourceSkillView is a stored skill.
type SourceSkillView struct {
	Path        string          `json:"path"`
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Version     *string         `json:"version"`
	Plugins     []string        `json:"plugins"`
	Removed     bool            `json:"removed"`
	Repository  string          `json:"repository,omitempty"`
	Commit      string          `json:"commit,omitempty"`
	UpdatedBy   PersonView      `json:"updatedBy"`
	UpdatedAt   time.Time       `json:"updatedAt"`
	Files       []SkillFileInfo `json:"files"`
}

// SourceBundleView is a bundle that uses a source.
type SourceBundleView struct {
	Slug   string   `json:"slug"`
	Name   string   `json:"name"`
	Plugin string   `json:"plugin,omitempty"`
	Edited bool     `json:"edited"`
	Skills []string `json:"skills"`
	// Plugins are the plugins of the source that the bundle holds.
	Plugins []string `json:"plugins"`
}

func summaryOf(s Source) SourceSummary {
	count := s.SkillCount
	return SourceSummary{
		Slug: s.Slug, Name: s.Name, Kind: s.Kind, Origin: s.Origin, Repository: s.Repository(), Folder: s.Folder, Ref: s.Ref,
		Integration: s.Integration, Commit: s.Commit, LatestCommit: s.LatestCommit, UpdateAvailable: s.UpdateAvailable,
		Follow: s.Follow, CheckedAt: s.CheckedAt, CheckError: s.CheckError, SkillCount: &count, Version: s.Version,
		CreatedBy: &PersonView{ID: s.CreatedBy, Name: s.CreatedByName}, CreatedAt: &s.CreatedAt,
		UpdatedBy: &PersonView{ID: s.UpdatedBy, Name: s.UpdatedByName}, UpdatedAt: &s.UpdatedAt,
	}
}

func declaredSummary(m *Marketplace) SourceSummary {
	return SourceSummary{Slug: m.Slug, Name: m.Repo, Kind: kindMarketplace, Origin: m.Origin, Declared: true, Repository: m.Repository(), Ref: m.Ref}
}

// linked adds the address the summary's repository links start at.
func (s *SourceService) linked(v SourceSummary) SourceSummary {
	v.GitHubWebURL = s.repos.WebURL()
	return v
}

// List returns the tenant's declared and stored sources.
func (s *SourceService) List(ctx context.Context, tenantID string) (ListSourcesResponse, error) {
	out := ListSourcesResponse{Sources: []SourceSummary{}}
	declared := s.declared.Marketplaces(tenantID)
	for _, m := range declared {
		out.Sources = append(out.Sources, s.linked(declaredSummary(m)))
	}
	stored, err := s.store.ListSources(ctx, tenantID)
	if err != nil {
		return ListSourcesResponse{}, err
	}
	for _, src := range stored {
		if !slices.ContainsFunc(declared, func(m *Marketplace) bool { return m.Slug == src.Slug }) {
			out.Sources = append(out.Sources, s.linked(summaryOf(src)))
		}
	}
	return out, nil
}

// Get returns one source.
func (s *SourceService) Get(ctx context.Context, tenantID, slug string) (SourceDetail, error) {
	v := SourceDetail{Plugins: []SourcePluginView{}, Skills: []SourceSkillView{}, Bundles: []SourceBundleView{}}
	if m, ok := s.declared.Find(tenantID, slug); ok {
		v.SourceSummary = s.linked(declaredSummary(m))
		bundles, err := s.store.SourceBundles(ctx, tenantID, slug, "")
		if err != nil {
			return SourceDetail{}, err
		}
		v.Bundles = bundleViews(bundles, slug)
		return v, nil
	}
	state, err := s.store.GetSource(ctx, tenantID, slug)
	if err != nil {
		return SourceDetail{}, err
	}
	v.SourceSummary = s.linked(summaryOf(state.Source))
	for _, p := range state.Plugins {
		pv := SourcePluginView{
			Name: p.Name, Description: p.Description, Plugin: p.IsPlugin, Whole: p.Whole, Folder: p.Folder, Ref: p.Ref,
			Commit: p.Commit, LatestCommit: p.LatestCommit, LeftOut: append([]source.Part{}, p.LeftOut...),
			Title: p.Title, Version: p.Version, Counts: pluginCounts(&state, p), Programs: programCounts(&state, p),
		}
		if p.Owner != "" {
			pv.Repository = p.Owner + "/" + p.Repo
		}
		v.Plugins = append(v.Plugins, pv)
	}
	for _, k := range state.Skills {
		kv := SourceSkillView{
			Path: k.Path, Name: k.Name, Title: k.Title, Description: k.Description, Version: k.Version,
			Plugins: nonNil(k.Plugins), Removed: k.Removed, Repository: k.Repository, Commit: k.Commit,
			UpdatedBy: PersonView{ID: k.UpdatedBy, Name: k.UpdatedByName}, UpdatedAt: k.UpdatedAt, Files: []SkillFileInfo{},
		}
		kv.Files = fileInfos(k.Files)
		v.Skills = append(v.Skills, kv)
	}
	bundles, err := s.store.SourceBundles(ctx, tenantID, slug, state.ID)
	if err != nil {
		return SourceDetail{}, err
	}
	v.Bundles = bundleViews(bundles, slug)
	return v, nil
}

func bundleViews(bundles []Bundle, slug string) []SourceBundleView {
	out := []SourceBundleView{}
	for _, b := range bundles {
		v := SourceBundleView{Slug: b.Slug, Name: b.Name, Edited: b.Edited, Skills: []string{}, Plugins: []string{}}
		for _, ref := range b.Plugins {
			if ref.Source == slug {
				v.Plugins = append(v.Plugins, ref.Name)
			}
		}
		if b.SourceSlug == slug {
			v.Plugin = b.Plugin
		}
		for _, ref := range b.Skills {
			if ref.Marketplace == slug {
				v.Skills = append(v.Skills, ref.Path)
			}
		}
		out = append(out, v)
	}
	return out
}
