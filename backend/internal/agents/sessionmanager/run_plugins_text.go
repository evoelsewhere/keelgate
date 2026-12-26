package sessionmanager

// How a plugin's text reaches the config files of the harnesses.

import (
	"encoding/json"
	"maps"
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
	maps.Copy(values, set)
	return withFrontmatter(values, body)
}

// frontmatterList is the value of key as a list, which is written as one or as
// names with commas or spaces between them. Hand-written frontmatter is often
// not strict YAML, for a ": " in the description, so the key is then read alone:
// a tool limit that cannot be read would be no limit.
func frontmatterList(front, key string) []string {
	var values map[string]any
	if yaml.Unmarshal([]byte(front), &values) != nil {
		lines := frontmatterLines(front, key)
		values = nil
		if yaml.Unmarshal([]byte(lines), &values) != nil {
			_, text, _ := strings.Cut(lines, ":")
			return splitNames(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(text), "["), "]"))
		}
	}
	var out []string
	switch v := values[key].(type) {
	case string:
		return splitNames(v)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// frontmatterLines are the line of a top-level key and those that go on with its value.
func frontmatterLines(front, key string) string {
	var out strings.Builder
	for line := range strings.SplitAfterSeq(front, "\n") {
		if out.Len() > 0 {
			if strings.TrimSpace(line) != "" && !strings.ContainsAny(line[:1], " \t-#") {
				break
			}
			out.WriteString(line)
			continue
		}
		if name, _, ok := strings.Cut(line, ":"); ok && strings.TrimRight(name, " \t") == key {
			out.WriteString(line)
		}
	}
	return out.String()
}

// splitNames splits on the commas outside brackets, or on spaces when there are
// none, so that Bash(git log, git diff) stays whole.
func splitNames(s string) []string {
	split := func(separators string) []string {
		depth := 0
		return strings.FieldsFunc(s, func(r rune) bool {
			switch r {
			case '(':
				depth++
			case ')':
				depth = max(depth-1, 0)
			}
			return depth == 0 && strings.ContainsRune(separators, r)
		})
	}
	names := split(",")
	if len(names) == 1 {
		names = split(" \t\r\n")
	}
	var out []string
	for _, name := range names {
		if name = strings.Trim(strings.TrimSpace(name), `"'`); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// personOnlyKey marks a command or a skill that the model must not start by itself.
const personOnlyKey = "disable-model-invocation"

// frontmatterTrue reports whether key is true.
func frontmatterTrue(front, key string) bool {
	var values map[string]any
	if yaml.Unmarshal([]byte(front), &values) != nil {
		return frontmatterLine(front, key) == "true"
	}
	value, _ := values[key].(string)
	return values[key] == true || strings.EqualFold(value, "true")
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
