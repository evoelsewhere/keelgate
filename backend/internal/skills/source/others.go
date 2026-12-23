package source

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

// The kinds that no harness uses are read for their names and descriptions.

func (r *componentReader) lspServers() {
	const kind = skillsclient.KindLSPServer
	var docs []map[string]any
	var files []string
	read := func(p string) {
		if r.seen(kind, p) {
			return
		}
		if doc, ok := r.jsonFile(kind, p); ok {
			object, _ := doc.(map[string]any)
			docs, files = append(docs, object), append(files, p)
		}
	}
	if r.defaults("lspServers") {
		for _, p := range []string{".lsp.json", "lsp.json", copilotDir + "/lsp.json"} {
			if _, ok := r.t[p]; ok {
				read(p)
			}
		}
	}
	for _, v := range r.values("lspServers") {
		switch v := v.(type) {
		case map[string]any:
			docs, files = append(docs, v), append(files, r.man.Path)
		case string:
			if p, ok := r.declaredPath(kind, v); ok {
				read(p)
			}
		}
	}
	// The marketplace entry and the manifest often declare the same server. The
	// later one of a name counts.
	found := map[string]Component{}
	for i, doc := range docs {
		for name, v := range serverMap(doc, "lspServers") {
			if def, ok := v.(map[string]any); ok && !strings.HasPrefix(name, "$") {
				found[name] = Component{Kind: kind, Name: name, File: files[i], Description: scrubText(text(def["command"])), Options: r.usedBy(def)}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		r.add(found[name])
	}
}

func (r *componentReader) otherKinds() {
	r.documents(skillsclient.KindOutputStyle, "outputStyles", "output-styles", ".md")
	r.documents(skillsclient.KindTheme, "themes", "themes", ".json")
	r.documents(skillsclient.KindWorkflow, "workflows", "workflows", ".js")
	r.apps()
	r.monitors()
	r.channels()
	r.folderEntries(skillsclient.KindEval, "evals", "evals")
	if r.format != FormatClaude {
		r.folderEntries(skillsclient.KindExtension, "extensions", "extensions", copilotDir+"/extensions")
		return
	}
	r.folderEntries(skillsclient.KindExtension, "extensions")
	if !r.onlyDeclared {
		for _, f := range r.under("bin", "") {
			r.add(Component{Kind: skillsclient.KindBin, Name: joined(f.rel), File: f.path})
		}
	}
}

var scriptDescription = regexp.MustCompile("\\bdescription\\s*:\\s*[\"'`]([^\"'`\\n]+)")

// documents are parts that are one file each.
func (r *componentReader) documents(kind, key, dir, suffix string) {
	// Claude Code alone has these folders, so another plugin's folder of the
	// same name is something else.
	dirs := []string{dir}
	if r.format != FormatClaude {
		dirs = nil
	}
	for _, f := range r.files(kind, key, dirs, suffix) {
		c := Component{Kind: kind, Name: joined(f.rel, suffix), File: f.path}
		data, why := r.content(f.path)
		c.Problem = why
		switch suffix {
		case ".md":
			c.Description = parseFrontmatter(data).str("description")
		case ".js":
			if m := scriptDescription.FindSubmatch(data); m != nil {
				c.Description = string(m[1])
			}
		}
		r.add(c)
	}
}

// folderEntries are parts that are one file or folder each, directly below a
// declared or default folder.
func (r *componentReader) folderEntries(kind, key string, defaultDirs ...string) {
	var roots []string
	if r.defaults(key) && (r.format == FormatClaude || kind == skillsclient.KindExtension) {
		roots = defaultDirs
	}
	for _, v := range r.values(key) {
		if raw, ok := v.(string); ok {
			if p, found := r.declaredPath(kind, raw); found {
				roots = append(roots, p)
			}
		}
	}
	for _, root := range roots {
		_, isFile := r.t[root]
		for _, f := range r.under(root, "") {
			name, _, nested := strings.Cut(f.rel, "/")
			at := path.Join(root, name)
			if isFile {
				at = root
			}
			if !nested {
				name = stemOf(name, path.Ext(name))
			}
			if !r.seen(kind, at) {
				r.add(Component{Kind: kind, Name: name, File: at})
			}
		}
	}
}

func (r *componentReader) apps() {
	const file = ".app.json"
	if _, ok := r.t[file]; !ok || r.onlyDeclared {
		return
	}
	doc, ok := r.jsonFile(skillsclient.KindApp, file)
	if !ok {
		return
	}
	object, _ := doc.(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(serverMap(object, "apps"))) {
		r.add(Component{Kind: skillsclient.KindApp, Name: name, File: file})
	}
}

func (r *componentReader) monitor(v any, file string) {
	if def, ok := v.(map[string]any); ok {
		r.add(Component{
			Kind: skillsclient.KindMonitor, Name: firstText(def["name"], "monitor"), File: file,
			Description: scrubText(firstText(def["description"], def["command"])), Options: r.usedBy(def),
		})
	}
}

func (r *componentReader) monitorFile(p string) {
	const kind = skillsclient.KindMonitor
	if r.seen(kind, p) {
		return
	}
	doc, ok := r.jsonFile(kind, p)
	if !ok {
		return
	}
	items, isList := doc.([]any)
	if object, isObject := doc.(map[string]any); !isList && isObject {
		items, _ = object["monitors"].([]any)
	}
	for _, item := range items {
		r.monitor(item, p)
	}
}

func (r *componentReader) monitors() {
	const file = "monitors/monitors.json"
	if _, ok := r.t[file]; ok && r.defaults("monitors") {
		r.monitorFile(file)
	}
	for _, v := range r.values("monitors") {
		raw, isPath := v.(string)
		if !isPath {
			r.monitor(v, r.man.Path)
		} else if p, ok := r.declaredPath(skillsclient.KindMonitor, raw); ok {
			r.monitorFile(p)
		}
	}
}

// channels are sources of messages that a plugin's server pushes into a session.
func (r *componentReader) channels() {
	for _, v := range r.values("channels") {
		def, _ := v.(map[string]any)
		if name := firstText(def["server"], def["name"], v); name != "" {
			r.add(Component{
				Kind: skillsclient.KindChannel, Name: name, File: r.man.Path,
				Description: scrubText(firstText(def["description"], def["displayName"])), Options: r.usedBy(def),
			})
		}
	}
}
