package skills

// The plugin API (docs/adr/2026-12-23-catalogs-skills-and-plugins.md, section 10).

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// ErrPluginNotFound means the tenant has no plugin of this name in this source (404).
var ErrPluginNotFound = errors.New("plugin not found")

// DependencyView is a plugin that another one names.
type DependencyView struct {
	skillsclient.PluginDependency
	// Status is present or missing.
	Status string `json:"status"`
}

// OptionView is an option of a plugin with what the tenant set. A secret one
// has neither value nor default.
type OptionView struct {
	skillsclient.PluginOption
	Value     json.RawMessage `json:"value,omitempty"`
	Set       bool            `json:"set"`
	UsedBy    []string        `json:"usedBy"`
	UpdatedBy *PersonView     `json:"updatedBy,omitempty"`
	UpdatedAt *time.Time      `json:"updatedAt,omitempty"`
}

// PluginBundleRef is a bundle that holds a plugin.
type PluginBundleRef struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// PluginSummary is one plugin in GET /v1/plugins.
type PluginSummary struct {
	Source          string            `json:"source"`
	SourceName      string            `json:"sourceName"`
	Name            string            `json:"name"`
	Title           string            `json:"title"`
	Description     string            `json:"description"`
	Version         string            `json:"version"`
	Format          string            `json:"format"`
	Repository      string            `json:"repository,omitempty"`
	Folder          string            `json:"folder,omitempty"`
	Commit          string            `json:"commit,omitempty"`
	UpdateAvailable bool              `json:"updateAvailable"`
	Counts          map[string]int    `json:"counts"`
	Programs        ProgramCounts     `json:"programs"`
	Servers         ServerCounts      `json:"servers"`
	Bundles         []PluginBundleRef `json:"bundles"`
}

// ListPluginsResponse is the response of GET /v1/plugins.
type ListPluginsResponse struct {
	Plugins []PluginSummary `json:"plugins"`
}

// PluginAuthor is who wrote a plugin.
type PluginAuthor struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// PluginSkillView is one skill of a plugin.
type PluginSkillView struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Folder is the skill's folder in the plugin.
	Folder     string `json:"folder"`
	Files      int    `json:"files"`
	ManualOnly bool   `json:"manualOnly"`
}

// ComponentView is a part with what each harness does with it.
type ComponentView struct {
	source.Component
	Uses []Use `json:"uses"`
	// Acceptance is set on hooks and local servers only.
	Acceptance *Acceptance `json:"acceptance,omitempty"`
	// Blocked says which option a part that stays off is missing.
	Blocked string `json:"blocked,omitempty"`
	// Connection and Filled are set on remote servers only.
	Connection *Connection       `json:"connection,omitempty"`
	Filled     *ServerDefinition `json:"filled,omitempty"`
}

// PluginDetail is the response of GET /v1/plugins/{source}/{name}.
type PluginDetail struct {
	PluginSummary
	GitHubWebURL string               `json:"githubWebUrl"`
	Origin       string               `json:"origin"`
	Author       PluginAuthor         `json:"author"`
	License      string               `json:"license"`
	Homepage     string               `json:"homepage"`
	Keywords     []string             `json:"keywords"`
	ManifestPath string               `json:"manifestPath"`
	Manifest     string               `json:"manifest"`
	Readme       string               `json:"readme"`
	Skills       []PluginSkillView    `json:"skills"`
	SkillUses    []Use                `json:"skillUses"`
	Components   []ComponentView      `json:"components"`
	Files        []SkillFileInfo      `json:"files"`
	Omitted      []source.OmittedFile `json:"omitted"`
	Options      []OptionView         `json:"options"`
	Dependencies []DependencyView     `json:"dependencies"`
	Network      json.RawMessage      `json:"network"`
	Warnings     []string             `json:"warnings"`
	// Complete false is a plugin imported before its files and parts were kept.
	Complete  bool       `json:"complete"`
	UpdatedBy PersonView `json:"updatedBy"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

func pluginSummary(state *SourceState, p SourcePlugin, bundles []Bundle) PluginSummary {
	v := PluginSummary{
		Source: state.Slug, SourceName: state.Name, Name: p.Name, Title: p.Title, Description: p.Description, Version: p.Version,
		Format: p.Format, Folder: p.Folder, Commit: p.Commit, UpdateAvailable: p.LatestCommit != "" && p.LatestCommit != p.Commit,
		Counts: pluginCounts(state, p), Programs: programCounts(state, p), Servers: serverCounts(state, p), Bundles: []PluginBundleRef{},
	}
	if p.Owner != "" {
		v.Repository = p.Owner + "/" + p.Repo
	}
	ref := PluginRef{Source: state.Slug, Name: p.Name}
	for _, b := range bundles {
		if slices.Contains(b.Plugins, ref) {
			v.Bundles = append(v.Bundles, PluginBundleRef{Slug: b.Slug, Name: b.Name})
		}
	}
	return v
}

// ListPlugins returns the tenant's plugins by name, narrowed to those of one
// source and to those whose name, title or description holds search.
func (s *SourceService) ListPlugins(ctx context.Context, tenantID, search, sourceSlug string) (ListPluginsResponse, error) {
	sources, err := s.store.ListSources(ctx, tenantID)
	if err != nil {
		return ListPluginsResponse{}, err
	}
	out := ListPluginsResponse{Plugins: []PluginSummary{}}
	query := strings.ToLower(strings.TrimSpace(search))
	for _, src := range sources {
		if _, declared := s.declared.Find(tenantID, src.Slug); declared || (sourceSlug != "" && src.Slug != sourceSlug) {
			continue
		}
		state, err := s.store.GetSource(ctx, tenantID, src.Slug)
		if errors.Is(err, ErrSourceNotFound) {
			continue
		}
		if err != nil {
			return ListPluginsResponse{}, err
		}
		bundles, err := s.store.SourceBundles(ctx, tenantID, state.Slug, state.ID)
		if err != nil {
			return ListPluginsResponse{}, err
		}
		for _, p := range state.Plugins {
			if p.IsPlugin && (query == "" || strings.Contains(strings.ToLower(p.Name+"\n"+p.Title+"\n"+p.Description), query)) {
				out.Plugins = append(out.Plugins, pluginSummary(&state, p, bundles))
			}
		}
	}
	slices.SortFunc(out.Plugins, func(a, b PluginSummary) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Source, b.Source))
	})
	return out, nil
}

// plugin returns the tenant's stored source and its plugin.
func (s *SourceService) plugin(ctx context.Context, tenantID, slug, name string) (SourceState, SourcePlugin, error) {
	if _, declared := s.declared.Find(tenantID, slug); declared {
		return SourceState{}, SourcePlugin{}, ErrPluginNotFound
	}
	state, err := s.store.GetSource(ctx, tenantID, slug)
	if errors.Is(err, ErrSourceNotFound) {
		return SourceState{}, SourcePlugin{}, ErrPluginNotFound
	}
	if err != nil {
		return SourceState{}, SourcePlugin{}, err
	}
	p, ok := state.plugin(name)
	if !ok || !p.IsPlugin {
		return SourceState{}, SourcePlugin{}, ErrPluginNotFound
	}
	return state, p, nil
}

// GetPlugin returns one plugin with its parts, files and bundles.
func (s *SourceService) GetPlugin(ctx context.Context, tenantID, slug, name string) (PluginDetail, error) {
	state, p, err := s.plugin(ctx, tenantID, slug, name)
	if err != nil {
		return PluginDetail{}, err
	}
	bundles, err := s.store.SourceBundles(ctx, tenantID, state.Slug, state.ID)
	if err != nil {
		return PluginDetail{}, err
	}
	v := PluginDetail{
		PluginSummary: pluginSummary(&state, p, bundles), GitHubWebURL: s.repos.WebURL(), Origin: state.Origin,
		Author: PluginAuthor{Name: p.AuthorName, URL: p.AuthorURL}, License: p.License, Homepage: p.Homepage, Keywords: nonNil(p.Keywords),
		ManifestPath: p.ManifestPath, Manifest: p.Manifest, Readme: p.Readme, Skills: []PluginSkillView{}, SkillUses: skillUses(),
		Components: componentViews(&state, p), Files: fileInfos(p.Files), Options: optionViews(&state, p),
		Omitted: append([]source.OmittedFile{}, p.Omitted...), Network: rawList(p.Network),
		Warnings: nonNil(p.Warnings), Complete: p.Complete,
		UpdatedBy: PersonView{ID: p.UpdatedBy, Name: p.UpdatedByName}, UpdatedAt: p.UpdatedAt,
	}
	for _, k := range pluginSkills(&state, p.Name) {
		v.Skills = append(v.Skills, PluginSkillView{
			Path: k.Path, Name: k.Name, Title: k.Title, Description: k.Description, Folder: k.Folder, Files: len(k.Files), ManualOnly: k.ManualOnly,
		})
	}
	if v.Dependencies, err = s.dependencies(ctx, tenantID, p.Dependencies); err != nil {
		return PluginDetail{}, err
	}
	return v, nil
}

// dependencies says for each dependency whether the tenant has a plugin of its name.
func (s *SourceService) dependencies(ctx context.Context, tenantID string, deps []skillsclient.PluginDependency) ([]DependencyView, error) {
	out := []DependencyView{}
	if len(deps) == 0 {
		return out, nil
	}
	list, err := s.ListPlugins(ctx, tenantID, "", "")
	if err != nil {
		return nil, err
	}
	for _, d := range deps {
		v := DependencyView{PluginDependency: d, Status: "missing"}
		if slices.ContainsFunc(list.Plugins, func(p PluginSummary) bool { return p.Name == d.Name }) {
			v.Status = "present"
		}
		out = append(out, v)
	}
	return out, nil
}

func optionViews(state *SourceState, p SourcePlugin) []OptionView {
	out := []OptionView{}
	for _, o := range p.Options {
		v := OptionView{PluginOption: o, UsedBy: []string{}}
		if o.Sensitive {
			v.Default = ""
		}
		for _, c := range p.Components {
			if slices.Contains(usedOptions(c), o.Key) {
				v.UsedBy = append(v.UsedBy, c.ID)
			}
		}
		i := slices.IndexFunc(state.Options, func(a OptionValue) bool { return a.Plugin == p.Name && a.Key == o.Key })
		if i >= 0 && !o.Sensitive {
			a := state.Options[i]
			v.Value, v.Set = a.Value, true
			v.UpdatedBy, v.UpdatedAt = &PersonView{ID: a.UpdatedBy, Name: a.UpdatedByName}, &a.UpdatedAt
		}
		out = append(out, v)
	}
	return out
}

func componentViews(state *SourceState, p SourcePlugin) []ComponentView {
	out := []ComponentView{}
	values := optionValues(state, p)
	for _, c := range p.Components {
		v := ComponentView{Component: c, Uses: pluginSupport(p.Name, c)}
		if isProgram(c) {
			a := acceptance(state, p, c)
			v.Acceptance = &a
		}
		if remoteServer(c) {
			connection := connectionOf(state, p, c)
			filled := definitionOf(p, c, values)
			v.Connection, v.Filled = &connection, &filled
		} else {
			v.Blocked = blockedReason(p, values, c)
		}
		out = append(out, v)
	}
	return out
}

// GetPluginFile returns one file that the plugin lists.
func (s *SourceService) GetPluginFile(ctx context.Context, tenantID, slug, name, file string) (SkillFileContent, error) {
	state, p, err := s.plugin(ctx, tenantID, slug, name)
	if err != nil {
		return SkillFileContent{}, err
	}
	i := slices.IndexFunc(p.Files, func(f manifestFile) bool { return f.Path == file })
	if i < 0 {
		return SkillFileContent{}, ErrFileNotFound
	}
	f := p.Files[i]
	return fileContent(f, func() (string, error) {
		blobs, err := s.store.Blobs(ctx, state.TenantID, []string{f.SHA})
		if err != nil {
			return "", err
		}
		data, ok := blobs[f.SHA]
		if !ok {
			return "", fmt.Errorf("%w: %s is no longer stored", ErrFileNotFound, f.SHA)
		}
		return string(data), nil
	})
}

// ProgramsRequest is the body of PUT /v1/plugins/{source}/{name}/programs.
type ProgramsRequest struct {
	Accept []ProgramChoice `json:"accept"`
	Revoke []string        `json:"revoke"`
}

// SetPrograms accepts programs of a plugin or takes them back. A digest that
// is not the current one is refused, as the person saw something else.
func (s *SourceService) SetPrograms(ctx context.Context, tenantID string, actor Actor, slug, name string, req ProgramsRequest) (PluginDetail, error) {
	if err := s.writable(tenantID); err != nil {
		return PluginDetail{}, err
	}
	err := s.store.Write(ctx, tenantID, func(ctx context.Context) error {
		state, p, err := s.plugin(ctx, tenantID, slug, name)
		if err != nil {
			return err
		}
		changed, err := setPrograms(&state, p, req.Accept, req.Revoke, actor, time.Now().UTC().Truncate(time.Microsecond))
		if err != nil || len(changed) == 0 {
			return err
		}
		if err := s.store.SaveSettings(ctx, state); err != nil {
			return err
		}
		return s.publishPrograms(ctx, tenantID, slug, p, changed)
	})
	if err != nil {
		return PluginDetail{}, err
	}
	return s.GetPlugin(ctx, tenantID, slug, name)
}

func (s *SourceService) publishPrograms(ctx context.Context, tenantID, slug string, p SourcePlugin, changed []events.SkillPluginProgram) error {
	return s.publishPlugin(ctx, tenantID, slug, p, "programs", events.SkillPluginPayload{Programs: changed})
}

// publishPlugin records a change of what the tenant set on a plugin. changed
// names the field, and no value is in the event.
func (s *SourceService) publishPlugin(ctx context.Context, tenantID, slug string, p SourcePlugin, changed string, entity events.SkillPluginPayload) error {
	entity.Source, entity.Name, entity.Version, entity.Commit = slug, p.Name, p.Version, p.Commit
	return s.store.Publish(ctx, events.Event{
		Type: events.SkillPluginUpdated, Tenant: tenantID, Subject: "skill-plugins/" + slug + "/" + p.Name,
		Entity: entity, Changed: []string{changed},
	})
}

// setPrograms applies accept and revoke to state.Programs and returns what changed.
func setPrograms(state *SourceState, p SourcePlugin, accept []ProgramChoice, revoke []string, actor Actor, now time.Time) ([]events.SkillPluginProgram, error) {
	program := func(id string) (skillsclient.Component, bool) {
		i := slices.IndexFunc(p.Components, func(c skillsclient.Component) bool { return c.ID == id })
		if i < 0 || !isProgram(p.Components[i]) {
			return skillsclient.Component{}, false
		}
		return p.Components[i], true
	}
	row := func(id string) int {
		return slices.IndexFunc(state.Programs, func(a Program) bool { return a.Plugin == p.Name && a.Component == id })
	}
	var changed []events.SkillPluginProgram
	for _, id := range revoke {
		i := row(id)
		if i < 0 {
			if _, ok := program(id); !ok {
				return nil, fmt.Errorf("%w: %q is not a program of plugin %q", ErrInvalidSource, id, p.Name)
			}
			continue
		}
		changed = append(changed, events.SkillPluginProgram{ID: id, Digest: state.Programs[i].Digest})
		state.Programs = slices.Delete(state.Programs, i, i+1)
	}
	for _, choice := range accept {
		c, ok := program(choice.ID)
		if !ok {
			return nil, fmt.Errorf("%w: %q is not a program of plugin %q that can be accepted", ErrInvalidSource, choice.ID, p.Name)
		}
		digest := state.digest(p, c)
		if choice.Digest != digest {
			return nil, fmt.Errorf("%w: %q changed since you read it, read it again", ErrSourceConflict, choice.ID)
		}
		if acceptance(state, p, c).Accepted {
			continue
		}
		next := Program{Plugin: p.Name, Component: c.ID, Digest: digest, AcceptedBy: actor.ID, AcceptedByName: actor.Name, AcceptedAt: now}
		if i := row(c.ID); i >= 0 {
			state.Programs[i] = next
		} else {
			state.Programs = append(state.Programs, next)
		}
		changed = append(changed, events.SkillPluginProgram{ID: c.ID, Digest: digest, Accepted: true})
	}
	return changed, nil
}

// OptionsRequest is the body of PUT /v1/plugins/{source}/{name}/options. A
// null value removes what was set.
type OptionsRequest struct {
	Values map[string]json.RawMessage `json:"values"`
}

// OptionsError says why each refused option is refused. It never holds a value.
type OptionsError struct{ Fields map[string]string }

func (e *OptionsError) Error() string {
	return fmt.Sprintf("%v: %d options cannot be saved", ErrInvalidSource, len(e.Fields))
}

func (e *OptionsError) Is(target error) bool { return target == ErrInvalidSource }

// SetOptions saves option values of a plugin, all of them or none. A secret
// option is refused: an agent can read what reaches its sandbox, so a secret
// only goes into the form of an MCP server.
func (s *SourceService) SetOptions(ctx context.Context, tenantID string, actor Actor, slug, name string, req OptionsRequest) (PluginDetail, error) {
	if err := s.writable(tenantID); err != nil {
		return PluginDetail{}, err
	}
	err := s.store.Write(ctx, tenantID, func(ctx context.Context) error {
		state, p, err := s.plugin(ctx, tenantID, slug, name)
		if err != nil {
			return err
		}
		changed, err := setOptions(&state, p, req.Values, actor, time.Now().UTC().Truncate(time.Microsecond))
		if err != nil || len(changed) == 0 {
			return err
		}
		// Every program gets the values, so each has to be accepted again.
		endAcceptances(&state)
		if err := s.store.SaveSettings(ctx, state); err != nil {
			return err
		}
		return s.publishPlugin(ctx, tenantID, slug, p, "options", events.SkillPluginPayload{Options: changed})
	})
	if err != nil {
		return PluginDetail{}, err
	}
	return s.GetPlugin(ctx, tenantID, slug, name)
}

// setOptions applies values to state.Options and returns the keys that changed.
func setOptions(state *SourceState, p SourcePlugin, values map[string]json.RawMessage, actor Actor, now time.Time) ([]string, error) {
	refused := map[string]string{}
	for key, raw := range values {
		switch o, ok := optionOf(p, key); {
		case !ok:
			refused[key] = "The plugin has no such option."
		case o.Sensitive:
			refused[key] = "This option is secret. Enter it in the form of the MCP server that needs it."
		case string(raw) != "null":
			if _, reason := checkOption(o, raw); reason != "" {
				refused[key] = reason
			}
		}
	}
	if len(refused) > 0 {
		return nil, &OptionsError{Fields: refused}
	}
	var changed []string
	for _, key := range slices.Sorted(maps.Keys(values)) {
		raw := values[key]
		i := slices.IndexFunc(state.Options, func(v OptionValue) bool { return v.Plugin == p.Name && v.Key == key })
		next := OptionValue{Plugin: p.Name, Key: key, Value: raw, UpdatedBy: actor.ID, UpdatedByName: actor.Name, UpdatedAt: now}
		switch {
		case string(raw) == "null" && i < 0, i >= 0 && string(state.Options[i].Value) == string(raw):
			continue
		case string(raw) == "null":
			state.Options = slices.Delete(state.Options, i, i+1)
		case i >= 0:
			state.Options[i] = next
		default:
			state.Options = append(state.Options, next)
		}
		changed = append(changed, key)
	}
	return changed, nil
}

// ConnectRequest is the body of PUT /v1/plugins/{source}/{name}/servers/{server}.
type ConnectRequest struct {
	// Server is the name of the MCP server, and Digest the one that was shown.
	Server string `json:"server"`
	Digest string `json:"digest"`
}

// maxServerName bounds the name of an MCP server.
const maxServerName = 200

// remote returns the remote server of p with this name.
func remote(p SourcePlugin, name string) (skillsclient.Component, error) {
	i := slices.IndexFunc(p.Components, func(c skillsclient.Component) bool { return c.Name == name && remoteServer(c) })
	if i < 0 {
		return skillsclient.Component{}, fmt.Errorf("%w: plugin %q has no remote server %q", ErrPluginNotFound, p.Name, name)
	}
	return p.Components[i], nil
}

// ConnectServer records the MCP server a remote server was saved as.
func (s *SourceService) ConnectServer(ctx context.Context, tenantID string, actor Actor, slug, name, server string, req ConnectRequest) (PluginDetail, error) {
	return s.changeServer(ctx, tenantID, slug, name, server, func(state *SourceState, p SourcePlugin, c skillsclient.Component) (*events.SkillPluginServer, error) {
		if req.Server == "" || len(req.Server) > maxServerName {
			return nil, fmt.Errorf("%w: name the MCP server", ErrInvalidSource)
		}
		now := connectionOf(state, p, c)
		if now.State == impossible {
			return nil, fmt.Errorf("%w: %s", ErrInvalidSource, now.Reason)
		}
		if req.Digest != now.Digest {
			return nil, fmt.Errorf("%w: the server changed since you read it, read it again", ErrSourceConflict)
		}
		link := ServerLink{
			Plugin: p.Name, Component: c.ID, Server: req.Server, Digest: now.Digest, Definition: definitionOf(p, c, optionValues(state, p)),
			ConnectedBy: actor.ID, ConnectedByName: actor.Name, ConnectedAt: time.Now().UTC().Truncate(time.Microsecond),
		}
		state.Servers = append(slices.DeleteFunc(state.Servers, func(l ServerLink) bool { return l.Plugin == p.Name && l.Component == c.ID }), link)
		return &events.SkillPluginServer{Name: c.Name, Server: req.Server, Connected: true}, nil
	})
}

// DisconnectServer forgets the connection of a remote server. The MCP server stays.
func (s *SourceService) DisconnectServer(ctx context.Context, tenantID, slug, name, server string) (PluginDetail, error) {
	return s.changeServer(ctx, tenantID, slug, name, server, func(state *SourceState, p SourcePlugin, c skillsclient.Component) (*events.SkillPluginServer, error) {
		i := slices.IndexFunc(state.Servers, func(l ServerLink) bool { return l.Plugin == p.Name && l.Component == c.ID })
		if i < 0 {
			return nil, nil
		}
		gone := state.Servers[i].Server
		state.Servers = slices.Delete(state.Servers, i, i+1)
		return &events.SkillPluginServer{Name: c.Name, Server: gone}, nil
	})
}

func (s *SourceService) changeServer(ctx context.Context, tenantID, slug, name, server string,
	change func(*SourceState, SourcePlugin, skillsclient.Component) (*events.SkillPluginServer, error),
) (PluginDetail, error) {
	if err := s.writable(tenantID); err != nil {
		return PluginDetail{}, err
	}
	err := s.store.Write(ctx, tenantID, func(ctx context.Context) error {
		state, p, err := s.plugin(ctx, tenantID, slug, name)
		if err != nil {
			return err
		}
		c, err := remote(p, server)
		if err != nil {
			return err
		}
		changed, err := change(&state, p, c)
		if err != nil || changed == nil {
			return err
		}
		if err := s.store.SaveSettings(ctx, state); err != nil {
			return err
		}
		return s.publishPlugin(ctx, tenantID, slug, p, "servers", events.SkillPluginPayload{Servers: []events.SkillPluginServer{*changed}})
	})
	if err != nil {
		return PluginDetail{}, err
	}
	return s.GetPlugin(ctx, tenantID, slug, name)
}
