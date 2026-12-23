package skills

// Imported and uploaded skills
// (docs/adr/2026-12-23-skill-import-and-upload.md).

import (
	"crypto/sha1" // #nosec G505 -- the version names content, it is not a security check.
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// The kinds and origins of a source.
const (
	kindMarketplace = "marketplace"
	kindRepository  = "repository"
	kindUpload      = "upload"
)

// UploadsSlug is the slug of the one source that holds a tenant's uploaded skills.
const UploadsSlug = "uploads"

var (
	// ErrSourceNotFound means the tenant has no source with this slug (404).
	ErrSourceNotFound = errors.New("skill source not found")
	// ErrDraftNotFound means the caller has no live draft with this id (404).
	ErrDraftNotFound = errors.New("skill draft not found")
	// ErrSourceConflict is a write that another change or name stands against (409).
	ErrSourceConflict = errors.New("skill source conflict")
	// ErrDeclaredSource is a write to a Marketplace declared in files (409).
	ErrDeclaredSource = errors.New("this source is declared in files and is changed there")
	// ErrSourceInUse is a removal of skills that bundles hold (409).
	ErrSourceInUse = errors.New("bundles hold these skills")
	// ErrInvalidSource is a request that names something a draft or source lacks (400).
	ErrInvalidSource = errors.New("invalid request")
	// ErrIntegration is an integration that cannot read the repository. A
	// missing one and one of another tenant are the same (400).
	ErrIntegration = errors.New("no connected GitHub integration of that name reads this repository")
)

// SourceInUseError names the bundles that hold the skills of a removal.
type SourceInUseError struct{ Bundles []string }

func (e *SourceInUseError) Error() string {
	return ErrSourceInUse.Error() + ": " + strings.Join(e.Bundles, ", ")
}

func (e *SourceInUseError) Is(target error) bool { return target == ErrSourceInUse }

// Actor is the person or component a write is recorded for.
type Actor struct {
	ID   string
	Name string
}

// Source is one row of skill_sources.
type Source struct {
	ID          string
	TenantID    string
	Slug        string
	Kind        string
	Name        string
	Origin      string
	Owner       string
	Repo        string
	Folder      string
	Ref         string
	Integration string
	Catalog     string
	Follow      bool
	// Commit is the accepted commit and LatestCommit the newest one seen.
	Commit         string
	LatestCommit   string
	ContentVersion string
	CheckedAt      *time.Time
	CheckError     string
	Version        int64
	CreatedBy      string
	CreatedByName  string
	CreatedAt      time.Time
	UpdatedBy      string
	UpdatedByName  string
	UpdatedAt      time.Time
	// SkillCount and UpdateAvailable are derived on read.
	SkillCount      int
	UpdateAvailable bool
}

// Repository is owner/repo, "" for uploads.
func (s Source) Repository() string {
	if s.Owner == "" {
		return ""
	}
	return s.Owner + "/" + s.Repo
}

// SourcePlugin is a plugin a source was imported from. A source without
// plugins has one that is not a plugin.
type SourcePlugin struct {
	Name        string
	Description string
	IsPlugin    bool
	// Whole means every skill of the plugin was chosen, so an update adds its new ones.
	Whole  bool
	Owner  string
	Repo   string
	Folder string
	Ref    string
	// Pinned means the catalog names the commit.
	Pinned       bool
	Commit       string
	LatestCommit string
	LeftOut      []source.Part
	// The manifest of the plugin. Manifest is its text.
	Title        string
	Version      string
	Format       string
	AuthorName   string
	AuthorURL    string
	License      string
	Homepage     string
	Keywords     []string
	ManifestPath string
	Manifest     string
	Readme       string
	Components   []source.Component
	// Files are every file of the plugin, those of its skills included, their
	// paths relative to the plugin's folder.
	Files   []manifestFile
	Omitted []source.OmittedFile
	// Options is the manifest's userConfig. Network is the addresses it names,
	// as JSON kept for the console.
	Options      []skillsclient.PluginOption
	Dependencies []skillsclient.PluginDependency
	Network      json.RawMessage
	Warnings     []string
	// Complete is false for a plugin imported before its parts were stored.
	Complete      bool
	UpdatedBy     string
	UpdatedByName string
	UpdatedAt     time.Time
}

// SourceSkill is one skill of a source with its files.
type SourceSkill struct {
	Path          string
	Plugins       []string
	Name          string
	Title         string
	Description   string
	Version       *string
	Tags          []string
	Tools         []string
	ManualOnly    bool
	BodyStart     int
	Repository    string
	Commit        string
	Removed       bool
	UpdatedBy     string
	UpdatedByName string
	UpdatedAt     time.Time
	// Files lists SKILL.md first.
	Files []manifestFile
	// Folder is the skill's folder in its plugin, "" for its root.
	Folder  string
	Omitted []source.OmittedFile
}

// SourceState is a source with its plugins and skills.
type SourceState struct {
	Source
	Plugins []SourcePlugin
	Skills  []SourceSkill
	// Programs are the acceptances of the plugins' programs.
	Programs []Program
	// Options are the option values set, and Servers the connections made.
	Options []OptionValue
	Servers []ServerLink
}

func (s SourceState) skill(path string) (SourceSkill, bool) {
	i := slices.IndexFunc(s.Skills, func(k SourceSkill) bool { return k.Path == path })
	if i < 0 {
		return SourceSkill{}, false
	}
	return s.Skills[i], true
}

func (s SourceState) plugin(name string) (SourcePlugin, bool) {
	i := slices.IndexFunc(s.Plugins, func(p SourcePlugin) bool { return p.Name == name })
	if i < 0 {
		return SourcePlugin{}, false
	}
	return s.Plugins[i], true
}

// updateAvailable reports whether something newer than the accepted version was seen.
func updateAvailable(src Source, plugins []SourcePlugin) bool {
	moved := func(latest, accepted string) bool { return latest != "" && latest != accepted }
	return moved(src.LatestCommit, src.Commit) ||
		slices.ContainsFunc(plugins, func(p SourcePlugin) bool { return moved(p.LatestCommit, p.Commit) })
}

// contentVersion names what a source serves, in the shape of a commit SHA. The
// plugins' files and parts are in it only where there are some, so a source
// without them keeps its version.
func contentVersion(skills []SourceSkill, plugins []SourcePlugin) string {
	type entry struct {
		Path, Name, Title, Description string
		Version                        *string
		Tags, Tools                    []string
		ManualOnly                     bool
		Files                          []manifestFile
	}
	entries := make([]entry, len(skills))
	for i, s := range skills {
		entries[i] = entry{s.Path, s.Name, s.Title, s.Description, s.Version, nonNil(s.Tags), nonNil(s.Tools), s.ManualOnly, s.Files}
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.Path, b.Path) })
	data, _ := json.Marshal(entries) // strings, bools and ints only
	type parts struct {
		Name       string
		Files      []manifestFile
		Components []source.Component
	}
	var held []parts
	for _, p := range plugins {
		if len(p.Files) > 0 || len(p.Components) > 0 {
			held = append(held, parts{p.Name, p.Files, p.Components})
		}
	}
	if len(held) > 0 {
		slices.SortFunc(held, func(a, b parts) int { return strings.Compare(a.Name, b.Name) })
		more, _ := json.Marshal(held)
		data = append(data, more...)
	}
	sum := sha1.Sum(data) // #nosec G401
	return hex.EncodeToString(sum[:])
}
