package skills

// The plugins of bundles
// (docs/adr/2026-12-23-catalogs-skills-and-plugins.md, decision 5).

import (
	"context"
	"errors"
	"fmt"
	"slices"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// PluginRef names one plugin by the slug of its source and its name.
type PluginRef = skillsclient.PluginRef

// ErrUnknownPlugin is a bundle that names a plugin the tenant does not have (400).
var ErrUnknownPlugin = errors.New("the tenant has no plugin")

const (
	maxBundlePlugins = 20
	maxBundleItems   = maxBundleSkills + maxBundlePlugins
)

// pluginReader reads the stored plugins. *SourcePostgres implements it.
type pluginReader interface {
	GetSource(ctx context.Context, tenantID, slug string) (SourceState, error)
	Blobs(ctx context.Context, tenantID string, shas []string) (map[string][]byte, error)
}

// noPlugins is a service that was given no stored plugins.
type noPlugins struct{}

func (noPlugins) GetSource(context.Context, string, string) (SourceState, error) {
	return SourceState{}, ErrSourceNotFound
}

func (noPlugins) Blobs(context.Context, string, []string) (map[string][]byte, error) {
	return map[string][]byte{}, nil
}

// pluginSet reads the plugins of one tenant, each source once.
type pluginSet struct {
	reader   pluginReader
	tenantID string
	states   map[string]*SourceState
}

func newPluginSet(reader pluginReader, tenantID string) *pluginSet {
	return &pluginSet{reader: reader, tenantID: tenantID, states: map[string]*SourceState{}}
}

// source returns the tenant's source, nil when it has none with this slug.
func (p *pluginSet) source(ctx context.Context, slug string) (*SourceState, error) {
	if st, ok := p.states[slug]; ok {
		return st, nil
	}
	state, err := p.reader.GetSource(ctx, p.tenantID, slug)
	switch {
	case errors.Is(err, ErrSourceNotFound):
		p.states[slug] = nil
		return nil, nil
	case err != nil:
		return nil, err
	}
	p.states[slug] = &state
	return &state, nil
}

// find returns the plugin ref names, ok false when the tenant has none.
func (p *pluginSet) find(ctx context.Context, ref PluginRef) (*SourceState, SourcePlugin, bool, error) {
	state, err := p.source(ctx, ref.Source)
	if err != nil || state == nil {
		return nil, SourcePlugin{}, false, err
	}
	plugin, ok := state.plugin(ref.Name)
	if !ok || !plugin.IsPlugin {
		return state, SourcePlugin{}, false, nil
	}
	return state, plugin, true, nil
}

// pluginSkills are the skills of a plugin. A removed skill names a plugin only
// when the catalog dropped a plugin that a bundle holds, which stays as it was
// accepted.
func pluginSkills(state *SourceState, plugin string) []SourceSkill {
	var out []SourceSkill
	for _, k := range state.Skills {
		if slices.Contains(k.Plugins, plugin) {
			out = append(out, k)
		}
	}
	return out
}

// checkPlugins returns ErrUnknownPlugin for the first ref the tenant does not have.
func checkPlugins(ctx context.Context, reader pluginReader, tenantID string, refs []PluginRef) error {
	set := newPluginSet(reader, tenantID)
	for _, ref := range refs {
		_, _, ok, err := set.find(ctx, ref)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: %s in %q", ErrUnknownPlugin, ref.Name, ref.Source)
		}
	}
	return nil
}

// addedPlugins lists the refs of after that before does not hold.
func addedPlugins(before, after []PluginRef) []PluginRef {
	var out []PluginRef
	for _, ref := range after {
		if !slices.Contains(before, ref) {
			out = append(out, ref)
		}
	}
	return out
}

// ProgramCounts counts the hooks and local servers of a plugin.
type ProgramCounts struct {
	Total    int `json:"total"`
	Accepted int `json:"accepted"`
}

// pluginCounts counts the parts of a plugin by kind, its current skills included.
func pluginCounts(state *SourceState, p SourcePlugin) map[string]int {
	out := map[string]int{}
	if n := len(pluginSkills(state, p.Name)); n > 0 {
		out["skill"] = n
	}
	for _, c := range p.Components {
		out[c.Kind]++
	}
	return out
}

// BundlePluginServer is a remote server of a plugin that a harness can use.
// Server is the MCP server it was connected as.
type BundlePluginServer struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Server string `json:"server,omitempty"`
}

func bundleServers(state *SourceState, p SourcePlugin) []BundlePluginServer {
	out := []BundlePluginServer{}
	for _, c := range p.Components {
		if !remoteServer(c) || !someHarnessUses(c) {
			continue
		}
		connection := connectionOf(state, p, c)
		out = append(out, BundlePluginServer{Name: c.Name, State: connection.State, Server: connection.Server})
	}
	return out
}

// programsToAccept counts, per harness, the programs it runs once someone
// accepts them and that nobody has.
func programsToAccept(state *SourceState, p SourcePlugin) map[string]int {
	out := map[string]int{}
	for _, h := range harnesses.IDs() {
		out[h] = 0
	}
	for _, c := range p.Components {
		if !isProgram(c) || acceptance(state, p, c).Accepted {
			continue
		}
		for _, h := range harnesses.IDs() {
			if use, _ := usable(c, h); use == useAccept {
				out[h]++
			}
		}
	}
	return out
}

// BundlePlugin is one plugin of a bundle as the API returns it. Missing means
// its source or the plugin is gone.
type BundlePlugin struct {
	Source   string         `json:"source"`
	Name     string         `json:"name"`
	Title    string         `json:"title"`
	Version  string         `json:"version"`
	Commit   string         `json:"commit"`
	Counts   map[string]int `json:"counts"`
	Programs ProgramCounts  `json:"programs"`
	Skills   []BundleSkill  `json:"skills"`
	// Servers are its remote servers, and ToAccept the programs each harness
	// still waits for.
	Servers  []BundlePluginServer `json:"servers"`
	ToAccept map[string]int       `json:"toAccept"`
	// Uses names, per harness, what it leaves out.
	Uses    map[string][]string `json:"uses"`
	Missing bool                `json:"missing"`
}

// pluginViews are the plugins of b. described holds the catalog entries of the
// plugins' skills.
func pluginViews(ctx context.Context, set *pluginSet, b Bundle, described map[SkillRef]BundleSkill) ([]BundlePlugin, error) {
	out := []BundlePlugin{}
	for _, ref := range b.Plugins {
		v := BundlePlugin{
			Source: ref.Source, Name: ref.Name, Counts: map[string]int{}, Skills: []BundleSkill{}, Uses: leftOutLines(nil),
			Servers: []BundlePluginServer{}, ToAccept: programsToAccept(nil, SourcePlugin{}),
		}
		state, p, ok, err := set.find(ctx, ref)
		if err != nil {
			return nil, err
		}
		if !ok {
			v.Missing = true
			out = append(out, v)
			continue
		}
		v.Title, v.Version, v.Commit = p.Title, p.Version, p.Commit
		v.Counts, v.Programs, v.Uses = pluginCounts(state, p), programCounts(state, p), leftOutLines(p.Components)
		v.Servers, v.ToAccept = bundleServers(state, p), programsToAccept(state, p)
		for _, k := range pluginSkills(state, p.Name) {
			if skill, ok := described[SkillRef{Marketplace: ref.Source, Path: k.Path}]; ok {
				v.Skills = append(v.Skills, skill)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// pluginRefs are the skills that the plugins of bundles bring.
func pluginRefs(ctx context.Context, set *pluginSet, bundles []Bundle) ([]SkillRef, error) {
	var out []SkillRef
	for _, b := range bundles {
		for _, ref := range b.Plugins {
			state, p, ok, err := set.find(ctx, ref)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			for _, k := range pluginSkills(state, p.Name) {
				out = append(out, SkillRef{Marketplace: ref.Source, Path: k.Path})
			}
		}
	}
	return out, nil
}

// Why a plugin is not delivered to a run.
const pluginUnavailable = "plugin_unavailable"

// runPlugin is what a harness gets of the plugin p: its files, the parts it can
// use, and only the programs that were accepted.
func runPlugin(state *SourceState, p SourcePlugin, harness string) skillsclient.RunPlugin {
	out := skillsclient.RunPlugin{
		Source: state.Slug, Name: p.Name, Title: p.Title, Version: p.Version, Commit: state.ContentVersion,
		Bundles: []string{}, Components: []source.Component{}, Parts: []skillsclient.RunPart{},
	}
	for _, f := range p.Files {
		out.Files = append(out.Files, skillsclient.SkillFile{Path: f.Path, Size: f.Size, SHA: f.SHA, Executable: f.Executable})
	}
	values := optionValues(state, p)
	out.Options = values
	for _, c := range p.Components {
		part := skillsclient.RunPart{ID: c.ID, Kind: c.Kind, Name: c.Name}
		switch use, note := usable(c, harness); {
		case use == useNo:
			part.Status, part.Note = skillsclient.PartUnused, note
		case use == useGateway:
			part.Status, part.Note = skillsclient.PartGateway, note
		case blockedReason(p, values, c) != "":
			part.Status, part.Note = skillsclient.PartBlocked, blockedReason(p, values, c)
		case use == useAccept && !acceptance(state, p, c).Accepted:
			part.Status = skillsclient.PartNotAccepted
		default:
			part.Status, part.Note = skillsclient.PartDelivered, note
			out.Components = append(out.Components, filledComponent(p, c, values))
		}
		out.Parts = append(out.Parts, part)
	}
	return out
}

// capPlugins marks, in order, the plugins whose files would take the run past
// limit. The skills of the run count first, and each content once.
func capPlugins(plugins []skillsclient.RunPlugin, skills []RunSkill, limit int64) {
	var total int64
	counted := map[string]bool{}
	for _, s := range skills {
		for _, f := range s.Files {
			counted[f.SHA] = true
			total += f.Size
		}
	}
	for i := range plugins {
		p := &plugins[i]
		var more int64
		add := map[string]bool{}
		for _, f := range p.Files {
			if !counted[f.SHA] && !add[f.SHA] {
				add[f.SHA] = true
				more += f.Size
			}
		}
		if p.Error == "" && over(total+more, limit) {
			p.Error, p.Commit, p.Files, p.Components = skillTooLarge, "", nil, nil
			continue
		}
		total += more
		for sha := range add {
			counted[sha] = true
		}
	}
}

// logMissingPlugin records a plugin of a bundle that cannot be delivered.
func (s *BundleService) logMissingPlugin(ctx context.Context, tenantID string, ref PluginRef) {
	s.logger.Warn(ctx, "a plugin of a bundle is gone", logging.Field{Key: "tenant", Value: tenantID},
		logging.Field{Key: "source", Value: ref.Source}, logging.Field{Key: "plugin", Value: ref.Name})
}
