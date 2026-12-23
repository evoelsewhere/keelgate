package source

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

// Limits of one plugin's components.
const (
	maxComponents = 200
	maxListed     = 100
)

// copilotDir is where a plugin of the Agent Plugins form keeps what only Copilot reads.
const copilotDir = "com.github.copilot"

// readerConfig is what the plugin's parts are read by.
type readerConfig struct {
	format Format
	// name is the plugin's, which the tools put before the name of a part.
	name  string
	man   Manifest
	entry Entry
	refs  optionRefs
	// onlyDeclared reads no default folder.
	onlyDeclared bool
}

// componentReader gathers the parts of one plugin.
type componentReader struct {
	*readerConfig
	// t is the plugin's files and the generated ones, and known its paths.
	t     Tree
	known map[string]bool
	paths []string
	out   []Component
	// cut says that parts past maxComponents were left out.
	cut bool
	// written are the generated files: commands whose text the manifest holds
	// and agents made from TOML.
	written   map[string][]byte
	index     map[string]int
	seenFiles map[string]bool
	hookCount map[string]int
	hookSeen  map[string]bool
}

func readComponents(t Tree, known map[string]bool, cfg *readerConfig) (parts []Component, written map[string][]byte, cut bool) {
	r := &componentReader{
		readerConfig: cfg, t: maps.Clone(t), known: known, paths: slices.Sorted(maps.Keys(t)), written: map[string][]byte{},
		index: map[string]int{}, seenFiles: map[string]bool{}, hookCount: map[string]int{}, hookSeen: map[string]bool{},
	}
	r.badManifests()
	r.commands()
	r.agents()
	r.rules()
	r.hooks()
	r.servers()
	r.lspServers()
	r.otherKinds()
	return r.out, r.written, r.cut
}

// full reports, and remembers, that no more parts are taken, so that a plugin
// of many thousand files is not read to the end for nothing.
func (r *componentReader) full() bool {
	r.cut = r.cut || len(r.out) >= maxComponents
	return r.cut
}

// add takes a part. Its name is made unique within its kind.
func (r *componentReader) add(c Component) {
	c.Name = safeName(c.Name)
	name := c.Name
	for n := 2; ; n++ {
		c.ID = c.Kind + ":" + c.Name
		if _, taken := r.index[c.ID]; !taken {
			break
		}
		c.Name = fmt.Sprintf("%s-%d", name, n)
	}
	if r.full() {
		return
	}
	c.Description = clip(c.Description, maxPluginDescription)
	if c.Options == nil && isProse(c.File) {
		c.Options = r.refs.keys(string(r.t[c.File].Data))
	}
	r.index[c.ID] = len(r.out)
	r.out = append(r.out, c)
}

// isProse reports whether a file holds one part, so that what it refers to is
// what the part uses.
func isProse(p string) bool {
	return slices.Contains([]string{".md", ".mdc", ".txt", ".js"}, path.Ext(p))
}

// usedBy returns the option keys that a definition refers to.
func (r *componentReader) usedBy(def any) []string {
	data, err := json.Marshal(def)
	if err != nil {
		return nil
	}
	return r.refs.keys(string(data))
}

func (r *componentReader) problem(kind, name, file, why string) {
	r.add(Component{Kind: kind, Name: name, File: file, Problem: why, Options: []string{}})
}

// native is the name Claude Code shows a part of a plugin by.
func (r *componentReader) native(parts ...string) string {
	if r.format != FormatClaude || r.name == "" {
		return ""
	}
	return clip(strings.Join(append([]string{r.name}, parts...), ":"), maxPluginDescription)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.\-]+`)

// safeName makes a name usable as one element of a path and of an address.
func safeName(s string) string {
	s = strings.Trim(clip(unsafeName.ReplaceAllString(s, "-"), maxPluginName), "-.")
	if s == "" {
		return "part"
	}
	return s
}

// content returns a file of the plugin, or why it cannot be used.
func (r *componentReader) content(p string) ([]byte, string) {
	f := r.t[p]
	switch {
	case f.Omitted == OmittedLink:
		return nil, "It is a link."
	case f.Omitted == OmittedTooLarge:
		return nil, "It is over the size limit of a file."
	case f.Omitted != "":
		return nil, "It was not read."
	case f.Binary:
		return nil, "It is not a text file."
	}
	return f.Data, ""
}

// jsonFile reads a JSON file of parts. A file that cannot be read is one part
// of kind with the reason.
func (r *componentReader) jsonFile(kind, p string) (any, bool) {
	data, why := r.content(p)
	var doc any
	if why == "" && json.Unmarshal(withoutBOM(data), &doc) != nil {
		why = p + " is not valid JSON."
	}
	if why != "" {
		r.problem(kind, path.Base(p), p, why)
		return nil, false
	}
	return doc, true
}

// values are the values the manifest and then the entry give a key.
func (r *componentReader) values(key string) []any {
	var out []any
	for _, declared := range []map[string]any{r.man.Declared, r.entry.Declared} {
		if v, ok := declared[key]; ok {
			if list, isList := v.([]any); isList {
				out = append(out, list...)
			} else {
				out = append(out, v)
			}
		}
	}
	return out
}

func (r *componentReader) declares(key string) bool {
	_, inManifest := r.man.Declared[key]
	_, inEntry := r.entry.Declared[key]
	return inManifest || inEntry
}

// defaults reports whether the default places of a key are read. Claude Code
// adds hooks and servers to its defaults and replaces the rest; the other
// tools replace.
func (r *componentReader) defaults(key string) bool {
	if r.onlyDeclared {
		return false
	}
	merges := r.format == FormatClaude && (key == "hooks" || key == "mcpServers" || key == "lspServers")
	return merges || !r.declares(key)
}

// declaredPath resolves a path of a manifest. A path that leaves the plugin or
// names nothing is a part with that problem.
func (r *componentReader) declaredPath(kind, raw string) (string, bool) {
	clean, ok := CleanPath(strings.TrimPrefix(raw, "./"))
	switch {
	case !ok:
		r.problem(kind, path.Base(raw), "", clip(raw, maxPluginName)+" leaves the plugin folder.")
	case !r.known[clean]:
		r.problem(kind, path.Base(raw), "", clip(raw, maxPluginName)+" is not in the plugin.")
	default:
		return clean, true
	}
	return "", false
}

// partFile is a file of parts, with its path below the folder it was found in.
type partFile struct{ path, rel string }

// under lists the files of root with one of the suffixes; root may be a file.
func (r *componentReader) under(root string, suffixes ...string) []partFile {
	if _, isFile := r.t[root]; isFile {
		return []partFile{{root, path.Base(root)}}
	}
	prefix := root + "/"
	if root == "" {
		prefix = ""
	}
	var out []partFile
	for _, p := range r.paths {
		rel, ok := strings.CutPrefix(p, prefix)
		base := path.Base(p)
		if !ok || packaging(p) || strings.EqualFold(base, "README.md") || base == SkillFileName {
			continue
		}
		if slices.ContainsFunc(suffixes, func(s string) bool { return strings.HasSuffix(base, s) }) {
			out = append(out, partFile{p, rel})
		}
	}
	return out
}

// files lists the part files of a key: the declared ones and those of the
// default folders, each once.
func (r *componentReader) files(kind, key string, dirs []string, suffixes ...string) []partFile {
	var out []partFile
	for _, v := range r.values(key) {
		if raw, ok := v.(string); ok {
			if root, found := r.declaredPath(kind, raw); found {
				out = append(out, r.under(root, suffixes...)...)
			}
		}
	}
	if r.defaults(key) {
		for _, dir := range dirs {
			out = append(out, r.under(dir, suffixes...)...)
		}
	}
	return slices.DeleteFunc(out, func(f partFile) bool { return r.seen(kind, f.path) })
}

// seen reports whether a file was already read for a kind, and marks it.
func (r *componentReader) seen(kind, p string) bool {
	key := kind + " " + p
	was := r.seenFiles[key]
	r.seenFiles[key] = true
	return was
}

// stemOf drops the first of the suffixes that rel ends with.
func stemOf(rel string, suffixes ...string) string {
	for _, s := range suffixes {
		if stem, ok := strings.CutSuffix(rel, s); ok {
			return stem
		}
	}
	return rel
}

// joined is a part's name from its path: nested folders joined with "-".
func joined(rel string, suffixes ...string) string {
	return strings.ReplaceAll(stemOf(rel, suffixes...), "/", "-")
}

// firstLine is the first line of text, without heading marks.
func firstLine(body []byte) string {
	for line := range strings.Lines(string(body)) {
		if line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#")); line != "" && line != "---" {
			return line
		}
	}
	return ""
}

func (r *componentReader) commands() {
	const kind = skillsclient.KindCommand
	suffixes := []string{".md"}
	if r.format == FormatCursor {
		suffixes = append(suffixes, ".txt")
	}
	found := r.files(kind, "commands", []string{"commands", copilotDir + "/commands"}, suffixes...)
	if r.format == FormatCopilot && !r.onlyDeclared {
		found = append(found, r.under("prompts", ".prompt.md")...)
	}
	for _, f := range found {
		if r.full() {
			return
		}
		stem := stemOf(f.rel, ".prompt.md", ".md", ".txt")
		r.command(strings.ReplaceAll(stem, "/", "-"), r.native(strings.Split(stem, "/")...), f.path, commandFields{})
	}
	r.namedCommands()
}

// commandFields are what the object form of the commands key says of a command.
type commandFields struct {
	description, argumentHint string
	tools                     []string
}

func (r *componentReader) command(name, native, p string, said commandFields) {
	data, why := r.content(p)
	if why != "" {
		r.problem(skillsclient.KindCommand, name, p, why)
		return
	}
	fm := parseFrontmatter(data)
	tools := said.tools
	if len(tools) == 0 {
		tools = fm.list("allowed-tools", true)
	}
	hint := said.argumentHint
	if hint == "" {
		hint = fm.str("argument-hint")
	}
	c := Component{
		Kind: skillsclient.KindCommand, Name: name, NativeName: native, File: p, Description: said.description,
		Command: &CommandPart{ArgumentHint: clip(hint, maxPluginName), Tools: clipped(tools, maxListed), BodyStart: fm.bodyStart},
	}
	if c.Description == "" {
		c.Description = fm.str("description")
	}
	if c.Description == "" {
		c.Description = firstLine(data[fm.bodyStart:])
	}
	if c.Description == "" {
		c.Problem = "It has no text."
	}
	r.add(c)
}

// namedCommands reads the object form of the commands key, by name. A command
// written in the manifest becomes a file of the plugin.
func (r *componentReader) namedCommands() {
	for _, v := range r.values("commands") {
		named, _ := v.(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(named)) {
			if r.full() {
				return
			}
			def, _ := named[name].(map[string]any)
			said := commandFields{description: text(def["description"]), argumentHint: text(def["argumentHint"]), tools: textList(def["allowedTools"])}
			p, ok := "", false
			switch {
			case text(def["source"]) != "":
				p, ok = r.declaredPath(skillsclient.KindCommand, text(def["source"]))
			case text(def["content"]) != "":
				p, ok = r.write(name, def), true
			default:
				r.problem(skillsclient.KindCommand, name, r.man.Path, "It has no text.")
			}
			if ok {
				r.command(name, r.native(name), p, said)
			}
		}
	}
}

// write makes the file of a command whose text the manifest holds.
func (r *componentReader) write(name string, def map[string]any) string {
	head := map[string]string{}
	for field, key := range map[string]string{"description": "description", "argumentHint": "argument-hint", "model": "model"} {
		if s := text(def[field]); s != "" {
			head[key] = s
		}
	}
	if tools := textList(def["allowedTools"]); len(tools) > 0 {
		head["allowed-tools"] = strings.Join(tools, ", ")
	}
	body, _ := markdown(head, text(def["content"]))
	return r.generate("commands/"+safeName(name), ".md", body)
}

func (r *componentReader) agents() {
	for _, f := range r.files(skillsclient.KindAgent, "agents", []string{"agents", copilotDir + "/agents"}, ".md", ".toml") {
		if r.full() {
			return
		}
		r.agent(f)
	}
}

func (r *componentReader) agent(f partFile) {
	const kind = skillsclient.KindAgent
	stem := stemOf(f.rel, ".agent.md", ".md", ".toml")
	data, why := r.content(f.path)
	if why != "" {
		r.problem(kind, strings.ReplaceAll(stem, "/", "-"), f.path, why)
		return
	}
	if strings.HasSuffix(f.path, ".toml") {
		r.tomlAgent(f.path, stem, data)
		return
	}
	fm := parseFrontmatter(data)
	c := r.agentComponent(stem, fm.str("name"))
	c.File, c.Description = f.path, fm.str("description")
	c.Agent = &AgentPart{Tools: clipped(fm.list("tools", true), maxListed), Model: clip(fm.str("model"), maxPluginName), Format: string(r.format), BodyStart: fm.bodyStart}
	if c.Description == "" {
		c.Problem = "It has no description."
	}
	r.add(c)
}

// agentComponent is an agent with its names. A declared name that is not an
// identifier is a title, not a name.
func (r *componentReader) agentComponent(stem, declared string) Component {
	folders := strings.Split(stem, "/")
	own := folders[len(folders)-1]
	name := strings.ReplaceAll(stem, "/", "-")
	if declared != "" && safeName(declared) == declared {
		name, own = declared, declared
	}
	return Component{Kind: skillsclient.KindAgent, Name: name, NativeName: r.native(append(folders[:len(folders)-1], own)...)}
}

// tomlAgent reads an agent of Codex and makes a Markdown agent file of it, so
// that it is delivered as any other agent. Only its name, description, model
// and instructions are taken: its sandbox, its servers and every other setting
// are dropped.
func (r *componentReader) tomlAgent(p, stem string, data []byte) {
	values, err := tomlStrings(data)
	if err != nil {
		r.problem(skillsclient.KindAgent, strings.ReplaceAll(stem, "/", "-"), p, "It is "+err.Error()+".")
		return
	}
	c := r.agentComponent(stem, values["name"])
	description := clip(strings.TrimSpace(values["description"]), maxPluginDescription)
	body := values["developer_instructions"]
	switch {
	case description == "":
		r.problem(skillsclient.KindAgent, c.Name, p, "It has no description.")
		return
	case strings.TrimSpace(body) == "":
		r.problem(skillsclient.KindAgent, c.Name, p, "It has no developer_instructions.")
		return
	}
	model := clip(values["model"], maxPluginName)
	head := map[string]string{"name": c.Name, "description": description}
	if model != "" {
		head["model"] = model
	}
	text, start := markdown(head, body)
	// The name of the file says what it was made from.
	c.File, c.SourceFile, c.Description = r.generate(p, ".md", text), p, description
	c.Agent = &AgentPart{Model: model, Format: string(r.format), BodyStart: start}
	r.add(c)
}

// markdown is body below head as frontmatter, and where the body starts.
func markdown(head map[string]string, body string) (text string, bodyStart int) {
	if len(head) == 0 {
		return body, 0
	}
	block, err := yaml.Marshal(head) // strings only
	if err != nil {
		return body, 0
	}
	top := "---\n" + string(block) + "---\n"
	return top + body, len(top)
}

// generate adds a file of the plugin at stem+ext, with a number when a file
// holds that path, and returns its path.
func (r *componentReader) generate(stem, ext, text string) string {
	p := stem + ext
	for n := 2; r.known[p]; n++ {
		p = fmt.Sprintf("%s-%d%s", stem, n, ext)
	}
	r.written[p] = []byte(text)
	r.t[p], r.known[p] = File{Size: int64(len(text)), Data: r.written[p]}, true
	return p
}

func (r *componentReader) rules() {
	const kind = skillsclient.KindRule
	for _, f := range r.files(kind, "rules", []string{"rules", copilotDir + "/rules"}, ".mdc", ".md") {
		if r.full() {
			return
		}
		name := joined(f.rel, ".instructions.md", ".mdc", ".md")
		data, why := r.content(f.path)
		if why != "" {
			r.problem(kind, name, f.path, why)
			continue
		}
		fm := parseFrontmatter(data)
		r.add(Component{
			Kind: kind, Name: name, File: f.path, Description: fm.str("description"),
			Rule: &RulePart{Always: strings.EqualFold(fm.str("alwaysApply"), "true"), Globs: clipped(fm.list("globs", false), maxListed), BodyStart: fm.bodyStart},
		})
	}
}

// badManifests names the manifests that cannot be read.
func (r *componentReader) badManifests() {
	for _, m := range manifestPaths {
		if _, ok := r.t[m.path]; !ok {
			continue
		}
		if _, _, ok := manifestDoc(r.t, m.path); !ok {
			r.problem(skillsclient.KindOther, m.path, m.path, m.path+" is not valid JSON.")
		}
	}
}
