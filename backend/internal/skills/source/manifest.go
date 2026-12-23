package source

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Author is who a plugin names as its author.
type Author struct {
	Name string `json:"name,omitempty"`
	URL  string `json:"url,omitempty"`
}

// Info is what a plugin says about itself, in its manifest or catalog entry.
type Info struct {
	Version string `json:"version,omitempty"`
	// Title is the name to show, when the plugin declares one.
	Title      string   `json:"title,omitempty"`
	Author     Author   `json:"author,omitzero"`
	License    string   `json:"license,omitempty"`
	Homepage   string   `json:"homepage,omitempty"`
	Repository string   `json:"repository,omitempty"`
	Keywords   []string `json:"keywords,omitempty"`
	// Options are the values the plugin asks its user for.
	Options      []Option     `json:"options,omitempty"`
	Dependencies []Dependency `json:"dependencies,omitempty"`
	// Engines are the versions of the tools the plugin asks for.
	Engines map[string]string `json:"engines,omitempty"`
	// Network are the hosts the plugin says it reaches.
	Network []string `json:"network,omitempty"`
}

func (i Info) empty() bool {
	data, err := json.Marshal(i)
	return err == nil && string(data) == "{}"
}

// or fills what i does not say from other.
func (i Info) or(other Info) Info {
	i.Version, i.Title = cmp.Or(i.Version, other.Version), cmp.Or(i.Title, other.Title)
	i.Author = cmp.Or(i.Author, other.Author)
	i.License, i.Homepage, i.Repository = cmp.Or(i.License, other.License), cmp.Or(i.Homepage, other.Homepage), cmp.Or(i.Repository, other.Repository)
	if len(i.Keywords) == 0 {
		i.Keywords = other.Keywords
	}
	if len(i.Options) == 0 {
		i.Options = other.Options
	}
	if len(i.Dependencies) == 0 {
		i.Dependencies = other.Dependencies
	}
	if len(i.Engines) == 0 {
		i.Engines = other.Engines
	}
	if len(i.Network) == 0 {
		i.Network = other.Network
	}
	return i
}

// Manifest is the part of a plugin.json that is read.
type Manifest struct {
	Format      Format
	Name        string
	Description string
	Skills      []string
	HasSkills   bool
	Parts       []string
	// Path and Text are the file itself.
	Path, Text string
	Info
	// Declared holds the component keys, credentials removed.
	Declared map[string]any
	// composed lists the files of the repository that the build of
	// github/awesome-copilot puts into the plugin, by key.
	composed map[string][]string
}

// ReadManifest returns the manifest of the plugin whose root is t. want picks
// among several.
func ReadManifest(t Tree, want Format) (Manifest, bool) {
	var found []Manifest
	for _, m := range manifestPaths {
		doc, data, ok := manifestDoc(t, m.path)
		if !ok {
			continue
		}
		man := parseManifest(doc)
		man.Format, man.Path, man.Text = m.format, m.path, string(data)
		if m.format == want {
			return man, true
		}
		found = append(found, man)
	}
	if len(found) == 0 {
		return Manifest{}, false
	}
	return found[0], true
}

func manifestDoc(t Tree, p string) (map[string]any, []byte, bool) {
	f, ok := t[p]
	if !ok || f.Data == nil || f.Binary {
		return nil, nil, false
	}
	var doc map[string]any
	if json.Unmarshal(withoutBOM(f.Data), &doc) != nil || doc == nil {
		return nil, nil, false
	}
	return doc, f.Data, true
}

func parseManifest(doc map[string]any) Manifest {
	doc = withOverlay(doc)
	man := Manifest{
		Name: clip(text(doc["name"]), maxPluginName), Description: clip(text(doc["description"]), maxPluginDescription),
		Parts: declaredParts(doc), Declared: declaredComponents(doc), Info: readInfo(doc), composed: composition(doc),
	}
	if v, ok := doc["skills"]; ok {
		man.HasSkills, man.Skills = true, textList(v)
	}
	return man
}

// withOverlay adds the keys that a plugin of the Agent Plugins form keeps for
// Codex under its own name.
func withOverlay(doc map[string]any) map[string]any {
	extensions, _ := doc["extensions"].(map[string]any)
	overlay, _ := extensions["com.openai"].(map[string]any)
	if len(overlay) == 0 {
		return doc
	}
	out := maps.Clone(overlay)
	maps.Copy(out, doc)
	return out
}

// Limits of what a plugin says about itself.
const (
	maxKeywords = 50
	maxOptions  = 100
)

func readInfo(doc map[string]any) Info {
	face, _ := doc["interface"].(map[string]any)
	repository, _ := doc["repository"].(map[string]any)
	network, _ := doc["network"].(map[string]any)
	return Info{
		Title:        clip(firstText(doc["displayName"], face["displayName"]), maxPluginName),
		License:      clip(text(doc["license"]), maxPluginName),
		Homepage:     clip(safeAddress(text(doc["homepage"])), maxPluginDescription),
		Repository:   clip(safeAddress(firstText(doc["repository"], repository["url"])), maxPluginDescription),
		Version:      clip(scalar(doc["version"]), maxPluginName),
		Author:       readAuthor(doc["author"]),
		Keywords:     clipped(textList(doc["keywords"]), maxKeywords),
		Network:      clipped(textList(network["hosts"]), maxKeywords),
		Options:      readOptions(doc),
		Engines:      readEngines(doc["engines"]),
		Dependencies: readDependencies(doc["dependencies"]),
	}
}

func readEngines(v any) map[string]string {
	engines, _ := v.(map[string]any)
	var out map[string]string
	for _, tool := range slices.Sorted(maps.Keys(engines))[:min(len(engines), maxKeywords)] {
		if out == nil {
			out = map[string]string{}
		}
		out[clip(tool, maxPluginName)] = clip(scalar(engines[tool]), maxPluginName)
	}
	return out
}

// readDependencies reads the dependencies, each a name or an object.
func readDependencies(v any) []Dependency {
	list, _ := v.([]any)
	var out []Dependency
	for _, item := range list[:min(len(list), maxKeywords)] {
		def, _ := item.(map[string]any)
		if name := firstText(item, def["name"]); name != "" {
			out = append(out, Dependency{
				Name: clip(name, maxPluginName), Marketplace: clip(text(def["marketplace"]), maxPluginName), Version: clip(scalar(def["version"]), maxPluginName),
			})
		}
	}
	return out
}

// scalar is a string, number or boolean as text.
func scalar(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64, bool:
		return fmt.Sprint(v)
	}
	return ""
}

func clipped(list []string, most int) []string {
	list = list[:min(len(list), most)]
	for i := range list {
		list[i] = clip(list[i], maxPluginDescription)
	}
	return list
}

func readAuthor(v any) Author {
	switch a := v.(type) {
	case string:
		name, _, _ := strings.Cut(a, "<")
		return Author{Name: clip(strings.TrimSpace(name), maxPluginName)}
	case map[string]any:
		return Author{Name: clip(text(a["name"]), maxPluginName), URL: clip(safeAddress(text(a["url"])), maxPluginDescription)}
	}
	return Author{}
}

// readOptions reads userConfig, the variables of Cursor, which are a JSON
// schema, and the settings of channels.
func readOptions(doc map[string]any) []Option {
	found := map[string]Option{}
	add := func(v any, required []string) {
		defs, _ := v.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(defs)) {
			def, ok := defs[key].(map[string]any)
			if ok && len(found) < maxOptions {
				found[key] = readOption(key, def, slices.Contains(required, key))
			}
		}
	}
	add(doc["userConfig"], nil)
	variables, _ := doc["variables"].(map[string]any)
	if properties, isSchema := variables["properties"].(map[string]any); isSchema {
		add(properties, textList(variables["required"]))
	} else {
		add(variables, nil)
	}
	channels, _ := doc["channels"].([]any)
	for _, c := range channels {
		channel, _ := c.(map[string]any)
		add(channel["userConfig"], nil)
	}
	var out []Option
	for _, key := range slices.Sorted(maps.Keys(found)) {
		out = append(out, found[key])
	}
	return out
}

func readOption(key string, def map[string]any, required bool) Option {
	o := Option{
		Key: clip(key, maxPluginName), Type: clip(cmp.Or(text(def["type"]), "string"), maxPluginName), Title: clip(text(def["title"]), maxPluginName),
		Description: clip(text(def["description"]), maxPluginDescription),
		Required:    required || def["required"] == true,
		Sensitive:   def["sensitive"] == true || def["secret"] == true || def["writeOnly"] == true || def["format"] == "password",
		Multiple:    def["multiple"] == true || def["type"] == "array",
		Choices:     []string{},
	}
	if low, ok := def["min"].(float64); ok {
		o.Min = &low
	}
	if high, ok := def["max"].(float64); ok {
		o.Max = &high
	}
	choices, _ := def["options"].([]any)
	if choices == nil {
		choices, _ = def["enum"].([]any)
	}
	for _, c := range choices[:min(len(choices), maxKeywords)] {
		named, _ := c.(map[string]any)
		if s := cmp.Or(scalar(c), scalar(named["value"])); s != "" {
			o.Choices = append(o.Choices, clip(s, maxPluginName))
		}
	}
	value := scalar(def["default"])
	// Many plugins do not say that a token is secret, so its name does.
	o.Sensitive = o.Sensitive || o.Type == "string" && (credentialName.MatchString(key) || isCredential("", value))
	if !o.Sensitive {
		o.Default = clip(value, maxPluginDescription)
	}
	return o
}

// componentKeys are the manifest and entry keys that declare components.
var componentKeys = []string{"commands", "agents", "rules", "hooks", "mcpServers", "lspServers", "outputStyles", "apps", "themes", "monitors", "extensions", "workflows", "evals", "channels"}

func declaredComponents(doc map[string]any) map[string]any {
	out := map[string]any{}
	experimental, _ := doc["experimental"].(map[string]any)
	for _, k := range componentKeys {
		v, ok := doc[k]
		if !ok {
			v, ok = experimental[k]
		}
		// Under "extensions" the Agent Plugins form keeps settings by vendor,
		// which are not components.
		if _, vendors := v.(map[string]any); ok && (k != "extensions" || !vendors) {
			out[k] = scrub(v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func withoutBOM(data []byte) []byte {
	return []byte(strings.TrimPrefix(string(data), "\ufeff"))
}
