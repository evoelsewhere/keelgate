package source

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

// serverFiles are the default files of a plugin's MCP servers. A later one wins.
var serverFiles = []string{".github/mcp.json", "mcp.json", ".mcp.json"}

// servers reads the MCP servers of a plugin. A later definition of a name
// replaces an earlier one.
func (r *componentReader) servers() {
	const kind = skillsclient.KindMCPServer
	if r.defaults("mcpServers") {
		for _, p := range serverFiles {
			if _, ok := r.t[p]; ok {
				r.serverFile(p)
			}
		}
	}
	for _, v := range r.values("mcpServers") {
		switch v := v.(type) {
		case map[string]any:
			r.serverDoc(v, r.man.Path)
		case string:
			if ext := path.Ext(v); strings.Contains(v, "://") || ext == ".mcpb" || ext == ".dxt" {
				r.problem(kind, stemOf(path.Base(v), ".mcpb", ".dxt"), "", "It is a packaged server, which is not read.")
			} else if p, ok := r.declaredPath(kind, v); ok {
				r.serverFile(p)
			}
		}
	}
}

func (r *componentReader) serverFile(p string) {
	if r.seen(skillsclient.KindMCPServer, p) {
		return
	}
	doc, ok := r.jsonFile(skillsclient.KindMCPServer, p)
	if !ok {
		return
	}
	if object, ok := doc.(map[string]any); ok {
		r.serverDoc(object, p)
	}
}

// serverMap is the map of servers of a document, wrapped or bare.
func serverMap(doc map[string]any, key string) map[string]any {
	if wrapped, ok := doc[key].(map[string]any); ok {
		return wrapped
	}
	return doc
}

func (r *componentReader) serverDoc(doc map[string]any, file string) {
	servers := serverMap(doc, "mcpServers")
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		def, ok := servers[name].(map[string]any)
		if !ok || strings.HasPrefix(name, "$") {
			continue
		}
		part, why := serverPart(def, r.refs)
		c := Component{Kind: skillsclient.KindMCPServer, Name: safeName(name), File: file, Problem: why, Server: part, Options: r.usedBy(def)}
		c.ID = c.Kind + ":" + c.Name
		c.Description = clip(text(def["description"]), maxPluginDescription)
		if r.format == FormatClaude && r.name != "" {
			c.NativeName = "plugin:" + r.name + ":" + c.Name
		}
		if at, taken := r.index[c.ID]; taken {
			r.out[at] = c
			continue
		}
		r.add(c)
	}
}

func transportOf(def map[string]any) string {
	switch t := strings.ToLower(firstText(def["type"], def["transport"])); t {
	case "http", "streamable-http", "streamable_http", "remote":
		return skillsclient.TransportHTTP
	case "stdio", "local":
		return skillsclient.TransportStdio
	case "":
		if text(def["url"]) != "" {
			return skillsclient.TransportHTTP
		}
		return skillsclient.TransportStdio
	default:
		return t
	}
}

func serverPart(def map[string]any, refs optionRefs) (*ServerPart, string) {
	part := &ServerPart{Transport: clip(transportOf(def), maxPluginName)}
	var why string
	switch part.Transport {
	case skillsclient.TransportStdio:
		why = stdioPart(part, def, refs)
	case skillsclient.TransportHTTP, skillsclient.TransportSSE:
		why = remotePart(part, def, refs)
	default:
		why = "This kind of connection is not supported."
	}
	part.Placeholders = serverPlaceholders(part, def)
	return part, why
}

func stdioPart(part *ServerPart, def map[string]any, refs optionRefs) string {
	words := textList(def["command"])
	args := textList(def["args"])
	if len(words) > 0 {
		args = slices.Concat(words[1:], args)
		part.Command = scrubText(words[0])
	}
	part.Args = scrubArgs(args[:min(len(args), maxListed)])
	part.Cwd = clip(text(def["cwd"]), maxPluginDescription)
	part.Env = serverValues(def["env"], refs)
	nameVariables(part.Env, def["env"])
	for _, name := range textList(def["env_vars"]) {
		part.Env = append(part.Env, ServerValue{Name: clip(name, maxPluginName), Credential: true})
	}
	switch {
	case part.Command == "":
		return "It has no command."
	case len(part.Command)+len(strings.Join(part.Args, " ")) > maxCommandBytes:
		part.Command, part.Args = "", nil
		return "Its command is over the size limit."
	}
	return ""
}

func remotePart(part *ServerPart, def map[string]any, refs optionRefs) string {
	raw := text(def["url"])
	part.URL = safeAddress(raw)
	part.Headers = append(serverValues(def["headers"], refs), serverValues(def["http_headers"], refs)...)
	// Codex names the variables that hold a header's value.
	if text(def["bearer_token_env_var"]) != "" {
		part.Headers = append(part.Headers, ServerValue{Name: "Authorization", Prefix: "Bearer ", Credential: true})
	}
	fromEnv, _ := def["env_http_headers"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(fromEnv)) {
		part.Headers = append(part.Headers, ServerValue{Name: clip(name, maxPluginName), Credential: true})
	}
	switch {
	case part.URL == "":
		return "It has no address."
	case len(part.URL) > maxCommandBytes:
		part.URL = ""
		return "Its address is over the size limit."
	case userInfo.MatchString(raw):
		return "Its address held a user name or password, which was removed."
	case isOwnComputer(part.URL):
		return "It points at the author's own computer."
	}
	return ""
}

// serverValues reads an environment or header map. A credential keeps its name
// and its scheme only.
func serverValues(v any, refs optionRefs) []ServerValue {
	values, _ := v.(map[string]any)
	var out []ServerValue
	for _, name := range slices.Sorted(maps.Keys(values))[:min(len(values), maxListed)] {
		out = append(out, serverValue(clip(name, maxPluginName), fmt.Sprint(values[name]), refs))
	}
	return out
}

func serverValue(name, value string, refs optionRefs) ServerValue {
	s := ServerValue{Name: name}
	if key, ok := refs.onlyOption(value); ok {
		s.Option = key
		// Under the name of a credential, only a scheme may stand beside the option.
		bare := strings.HasPrefix(strings.TrimPrefix(value, prefixOf(value)), "${") && strings.HasSuffix(value, "}")
		if !refs.secret(key) && (bare || !credentialName.MatchString(name)) {
			s.Value = clip(value, maxCommandBytes)
			return s
		}
	}
	if s.Option != "" || isCredential(name, value) {
		s.Credential, s.Prefix = true, prefixOf(value)
		return s
	}
	s.Value = clip(value, maxCommandBytes)
	return s
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// nameVariables keeps, for an environment entry whose value is one placeholder
// and no option, the variable to take it from. The value itself is not kept.
func nameVariables(env []ServerValue, v any) {
	values, _ := v.(map[string]any)
	byName := map[string]string{}
	for name, value := range values {
		byName[clip(name, maxPluginName)] = fmt.Sprint(value)
	}
	for i, e := range env {
		value := byName[e.Name]
		m := variable.FindStringSubmatch(value)
		if !e.Credential || e.Option != "" || m == nil || m[0] != value {
			continue
		}
		if name := variableName(m[1]); envName.MatchString(name) && !slices.Contains(rootVarNames, name) {
			env[i].Variable = name
		}
	}
}

// serverPlaceholders are the variables of the definition that someone has to fill.
func serverPlaceholders(part *ServerPart, def map[string]any) []string {
	texts := slices.Concat([]string{part.Command, part.Cwd, part.URL}, part.Args)
	for _, key := range []string{"env", "headers", "http_headers"} {
		values, _ := def[key].(map[string]any)
		for _, v := range values {
			texts = append(texts, fmt.Sprint(v))
		}
	}
	var out []string
	for _, s := range texts {
		out = append(out, placeholdersOf(s)...)
	}
	out = append(out, textList(def["env_vars"])...)
	if name := text(def["bearer_token_env_var"]); name != "" {
		out = append(out, name)
	}
	fromEnv, _ := def["env_http_headers"].(map[string]any)
	for _, v := range fromEnv {
		out = append(out, text(v))
	}
	slices.Sort(out)
	out = slices.Compact(out)
	return out[:min(len(out), maxListed)]
}
