package sessionmanager

// How a plugin's text reaches the config files of the harnesses.

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"
)

// forbiddenKeys are the frontmatter keys that would start a program, change
// what the agent may do, name a model the run may not use, or set its effort,
// which is the agent's setting.
var forbiddenKeys = []string{"hooks", "mcpServers", "permissionMode", "model", "effort"}

var codexArgument = regexp.MustCompile(`\$ARGUMENTS(?:\[([0-9]+)\])?|\$([1-9][0-9]*)\b`)

// codexArguments is a command's body for Codex, which fills no argument: it says
// where they are, and words stand where Claude Code would have put them.
func codexArguments(invocation, body string) string {
	body = codexArgument.ReplaceAllStringFunc(body, func(ref string) string {
		m := codexArgument.FindStringSubmatch(ref)
		switch {
		case m[2] != "":
			return "(argument " + m[2] + ")"
		case m[1] != "":
			// $ARGUMENTS[0] is the first one.
			n, err := strconv.Atoi(m[1])
			if err != nil {
				return ref
			}
			return "(argument " + strconv.Itoa(n+1) + ")"
		}
		return "(the arguments)"
	})
	return "The text after `" + invocation + "` in the user's message is this command's arguments.\n\n" + body
}

// splitFrontmatter is the YAML block at the top of text, and what follows it.
// A text without one is all body.
func splitFrontmatter(text string) (front, body string) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return "", text
	}
	lines := strings.SplitAfter(rest, "\n")
	length := 0
	for _, line := range lines {
		if strings.TrimRight(line, " \t\n") == "---" {
			return rest[:length], rest[length+len(line):]
		}
		length += len(line)
	}
	return "", text
}

// cleanFrontmatter rewrites text's frontmatter from what it parses to, without
// forbiddenKeys and with set. Writing it anew leaves no spelling a harness reads
// otherwise. A block that does not parse is dropped. The result always starts
// with a block, so that nothing after it can be read as one.
func cleanFrontmatter(text string, set map[string]any) string {
	front, body := splitFrontmatter(text)
	values := map[string]any{}
	if front != "" {
		if err := yaml.Unmarshal([]byte(front), &values); err != nil || values == nil {
			values = map[string]any{}
			if d := frontmatterLine(front, "description"); d != "" {
				values["description"] = d
			}
		}
	}
	for _, key := range forbiddenKeys {
		delete(values, key)
	}
	for k, v := range set {
		values[k] = v
	}
	return withFrontmatter(values, body)
}

// frontmatterList is the value of key as a list, which is written as one or as
// names with commas between them.
func frontmatterList(front, key string) []string {
	var values map[string]any
	if yaml.Unmarshal([]byte(front), &values) != nil {
		return nil
	}
	var out []string
	switch v := values[key].(type) {
	case string:
		for item := range strings.SplitSeq(v, ",") {
			out = append(out, strings.TrimSpace(item))
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// frontmatterLine is the value of a plain `key: value` line.
func frontmatterLine(front, key string) string {
	for line := range strings.SplitSeq(front, "\n") {
		if v, ok := strings.CutPrefix(line, key+":"); ok {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}

// withFrontmatter puts values above body. Each value is written as JSON, which
// YAML reads as it stands, so no value can add a key.
func withFrontmatter(values map[string]any, body string) string {
	var b strings.Builder
	b.WriteString("---\n")
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		data, err := json.Marshal(values[k])
		if err != nil {
			continue
		}
		name := k
		if !envName.MatchString(strings.ReplaceAll(k, "-", "_")) {
			quoted, _ := json.Marshal(k)
			name = string(quoted)
		}
		b.WriteString(name + ": " + string(data) + "\n")
	}
	b.WriteString("---\n")
	b.WriteString(body)
	return b.String()
}

// tomlString is s as a TOML basic string. A JSON string is one, but for DEL.
func tomlString(s string) string {
	data, _ := json.Marshal(s) // a string cannot fail
	return strings.ReplaceAll(string(data), "\x7f", `\u007f`)
}

// openCodeSubstitutions are what OpenCode replaces in its config, with the text
// of an environment variable or a file.
var openCodeSubstitutions = []string{"{env:", "{file:"}

// escapeOpenCodeConfig writes the brace of each substitution in marshaled JSON
// as an escape, which OpenCode leaves alone and reads back as the brace.
func escapeOpenCodeConfig(config []byte) []byte {
	s := string(config)
	for _, sub := range openCodeSubstitutions {
		s = strings.ReplaceAll(s, sub, `\u007b`+sub[1:])
	}
	return []byte(s)
}
