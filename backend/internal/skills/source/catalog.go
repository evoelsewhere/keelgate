package source

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Format is the tool a catalog or plugin was written for.
type Format string

// The formats read.
const (
	FormatClaude  Format = "claude"
	FormatCodex   Format = "codex"
	FormatCursor  Format = "cursor"
	FormatCopilot Format = "copilot"
	FormatGeneric Format = "generic"
)

// catalogPaths are where catalogs are looked for, in order.
var catalogPaths = []struct {
	path   string
	format Format
}{
	{".claude-plugin/marketplace.json", FormatClaude},
	{".agents/plugins/marketplace.json", FormatCodex},
	{".cursor-plugin/marketplace.json", FormatCursor},
	{".github/plugin/marketplace.json", FormatCopilot},
	{".plugin/marketplace.json", FormatGeneric},
	{"marketplace.json", FormatGeneric},
}

// manifestPaths are where a plugin's manifest is looked for, in order.
var manifestPaths = []struct {
	path   string
	format Format
}{
	{".claude-plugin/plugin.json", FormatClaude},
	{".codex-plugin/plugin.json", FormatCodex},
	{".cursor-plugin/plugin.json", FormatCursor},
	{".github/plugin/plugin.json", FormatCopilot},
	{".plugin/plugin.json", FormatGeneric},
	{"plugin.json", FormatGeneric},
}

// isManifest reports whether p can be a catalog or plugin manifest.
func isManifest(p string) bool {
	return p == "marketplace.json" || strings.HasSuffix(p, "/marketplace.json") || p == "plugin.json" || strings.HasSuffix(p, "/plugin.json")
}

// The kinds of plugin source.
const (
	// SourceLocal is a folder of the catalog's own commit.
	SourceLocal = "local"
	// SourceRepository is another repository on the same host.
	SourceRepository = "repository"
)

// PluginSource says where a plugin's files are.
type PluginSource struct {
	Kind  string `json:"kind"`
	Path  string `json:"path,omitempty"`
	Owner string `json:"owner,omitempty"`
	Repo  string `json:"repo,omitempty"`
	Ref   string `json:"ref,omitempty"`
	SHA   string `json:"sha,omitempty"`
}

// Entry is one plugin of a catalog in any format. Reason says why it cannot be
// imported. Skills lists the skill folders the entry names, and HasSkills
// whether it has the key at all.
type Entry struct {
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Source      PluginSource `json:"source"`
	Skills      []string     `json:"skills,omitempty"`
	HasSkills   bool         `json:"hasSkills,omitempty"`
	// Parts names the components other than skills that the entry declares.
	Parts []string `json:"parts,omitempty"`
	// Without a plugin.json the entry is the manifest, so it may hold any of
	// its fields.
	Info *Info `json:"info,omitempty"`
	// Declared holds the component keys of the entry, credentials removed.
	Declared map[string]any `json:"declared,omitempty"`
	// Strict is false for an entry that defines its plugin itself.
	Strict *bool  `json:"strict,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// Catalog is a parsed marketplace file.
type Catalog struct {
	Path        string  `json:"path"`
	Format      Format  `json:"format"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	Plugins     []Entry `json:"plugins"`
}

// Limits of one catalog.
const (
	maxPlugins           = 2000
	maxPluginName        = 100
	maxPluginDescription = 1000
)

// ErrCatalog is a file that is not a catalog.
var ErrCatalog = errors.New("not a marketplace catalog")

// Catalogs returns every catalog of t that parses, the one to show first: the
// one with the most plugins, then the earlier path.
func Catalogs(t Tree, host string) []Catalog {
	var out []Catalog
	for _, c := range catalogPaths {
		f, ok := t[c.path]
		if !ok || f.Data == nil {
			continue
		}
		cat, err := parseCatalog(c.path, c.format, f.Data, host)
		if err == nil {
			out = append(out, cat)
		}
	}
	slices.SortStableFunc(out, func(a, b Catalog) int { return len(b.Plugins) - len(a.Plugins) })
	return out
}

func parseCatalog(p string, format Format, data []byte, host string) (Catalog, error) {
	var doc struct {
		Name      any `json:"name"`
		Interface struct {
			DisplayName any `json:"displayName"`
		} `json:"interface"`
		Description any `json:"description"`
		Metadata    struct {
			Description any `json:"description"`
			PluginRoot  any `json:"pluginRoot"`
		} `json:"metadata"`
		Plugins []json.RawMessage `json:"plugins"`
	}
	// A field of an unexpected type leaves that field unset.
	var typeErr *json.UnmarshalTypeError
	if err := json.Unmarshal(data, &doc); err != nil && !errors.As(err, &typeErr) {
		return Catalog{}, fmt.Errorf("%w: %s: %w", ErrCatalog, p, err)
	}
	if doc.Plugins == nil {
		return Catalog{}, fmt.Errorf("%w: %s lists no plugins", ErrCatalog, p)
	}
	cat := Catalog{
		Path: p, Format: format,
		Name:        clip(text(doc.Name), maxPluginName),
		Description: clip(firstText(doc.Description, doc.Metadata.Description), maxPluginDescription),
	}
	root := text(doc.Metadata.PluginRoot)
	seen := map[string]bool{}
	for i, raw := range doc.Plugins[:min(len(doc.Plugins), maxPlugins)] {
		e := parseEntry(raw, root, host)
		if e.Name == "" {
			e.Name = fmt.Sprintf("entry-%d", i+1)
			e.Reason = "the entry has no name"
		}
		if seen[e.Name] {
			continue
		}
		seen[e.Name] = true
		cat.Plugins = append(cat.Plugins, e)
	}
	return cat, nil
}

func parseEntry(raw json.RawMessage, pluginRoot, host string) Entry {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return Entry{Reason: "the entry is not an object"}
	}
	e := Entry{
		Name:        clip(strings.TrimSpace(text(doc["name"])), maxPluginName),
		Description: clip(text(doc["description"]), maxPluginDescription),
		Parts:       declaredParts(doc),
		Declared:    declaredComponents(doc),
	}
	if info := readInfo(doc); !info.empty() {
		e.Info = &info
	}
	if strict, ok := doc["strict"].(bool); ok {
		e.Strict = &strict
	}
	if v, ok := doc["skills"]; ok {
		e.HasSkills, e.Skills = true, textList(v)
	}
	e.Source, e.Reason = parsePluginSource(doc["source"], pluginRoot, host)
	// A name is part of an address of the API.
	if strings.ContainsAny(e.Name, "/\\?#%") || e.Name == "." || e.Name == ".." {
		e.Reason = "the plugin name cannot be used"
	}
	return e
}

// parsePluginSource reads the source of an entry. The reason is set for a
// source that is not read.
func parsePluginSource(v any, pluginRoot, host string) (PluginSource, string) {
	switch s := v.(type) {
	case string:
		return localSource(s, pluginRoot)
	case map[string]any:
		kind := firstText(s["source"], s["type"])
		sha := strings.ToLower(firstText(s["sha"], s["commit"]))
		ref := text(s["ref"])
		sub := text(s["path"])
		var repo string
		switch kind {
		case "", "local":
			if sub == "" {
				return PluginSource{}, "the source is not supported"
			}
			if text(s["repo"]) != "" || text(s["url"]) != "" {
				return PluginSource{}, "the source is not supported"
			}
			return localSource(sub, pluginRoot)
		case "github":
			repo = text(s["repo"])
		case "url", "git-subdir", "git":
			repo = firstText(s["url"], s["repo"])
		default:
			return PluginSource{}, fmt.Sprintf("sources of kind %q are not supported", clip(kind, 40))
		}
		owner, name, ok := repositoryOf(repo, host)
		if !ok {
			return PluginSource{}, "only repositories on " + host + " are read"
		}
		clean, inside := CleanPath(strings.TrimPrefix(sub, "./"))
		if !inside {
			return PluginSource{}, "the path leaves its repository"
		}
		if sha != "" && !IsCommit(sha) {
			return PluginSource{}, "the commit is not a full SHA"
		}
		if ref != "" && !validRef(ref) {
			return PluginSource{}, "the reference is not a branch or tag name"
		}
		return PluginSource{Kind: SourceRepository, Owner: owner, Repo: name, Path: clean, Ref: ref, SHA: sha}, ""
	default:
		return PluginSource{}, "the entry has no source that is understood"
	}
}

func localSource(p, pluginRoot string) (PluginSource, string) {
	if strings.Contains(p, "://") {
		return PluginSource{}, "the source is not supported"
	}
	p = strings.TrimPrefix(p, "./")
	// pluginRoot prefixes the names that do not start with "./" themselves.
	if root := strings.TrimPrefix(pluginRoot, "./"); root != "" && root != "." &&
		!strings.HasPrefix(p+"/", strings.TrimSuffix(root, "/")+"/") {
		p = strings.TrimSuffix(root, "/") + "/" + p
	}
	clean, ok := CleanPath(p)
	if !ok {
		return PluginSource{}, "the path leaves its repository"
	}
	return PluginSource{Kind: SourceLocal, Path: clean}, ""
}

// repositoryOf reads owner/repo, or a link or SSH address on host.
func repositoryOf(raw, host string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(raw, "git@"+host+":"); ok {
		raw = rest
	} else if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "ssh") || !strings.EqualFold(u.Hostname(), hostname(host)) {
			return "", "", false
		}
		raw = strings.Trim(u.Path, "/")
	}
	owner, repo, ok := strings.Cut(strings.TrimSuffix(strings.TrimSuffix(raw, "/"), ".git"), "/")
	if !ok || !ValidRepository(owner, repo) {
		return "", "", false
	}
	return owner, repo, true
}

func hostname(host string) string {
	name, _, _ := strings.Cut(host, ":")
	return name
}

// partKeys are the manifest keys of components that are not imported.
var partKeys = []string{"hooks", "commands", "agents", "mcpServers", "lspServers", "rules", "outputStyles", "apps"}

func declaredParts(doc map[string]any) []string {
	var out []string
	for _, k := range partKeys {
		if _, ok := doc[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

func firstText(values ...any) string {
	for _, v := range values {
		if s := text(v); s != "" {
			return s
		}
	}
	return ""
}

// textList reads a string or a list of strings.
func textList(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, item := range v {
			if s := text(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
