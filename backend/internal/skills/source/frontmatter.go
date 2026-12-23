package source

import (
	"encoding/json"
	"regexp"
	"strings"

	"sigs.k8s.io/yaml"
)

// Field is one key of a Markdown file's frontmatter, its value as text.
type Field struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type frontmatter struct {
	fields []Field
	// values are the fields as decoded, only when the block is strict YAML.
	values    map[string]any
	bodyStart int
}

var topKey = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_.\-]*)\s*:(?:\s+(.*))?$`)

// Limits of one frontmatter block.
const (
	maxFields     = 50
	maxFieldValue = 4000
)

// Frontmatter returns the fields of a Markdown file's YAML frontmatter in file
// order and the offset of the text after it. Hand-written frontmatter is often
// not strict YAML, so then the lines are read as they are.
func Frontmatter(data []byte) ([]Field, int) {
	f := parseFrontmatter(data)
	return f.fields, f.bodyStart
}

// frontmatterBlock splits off the lines between the two "---" lines.
func frontmatterBlock(data []byte) (block []string, bodyStart int) {
	lines := strings.SplitAfter(string(data), "\n")
	if strings.TrimSpace(strings.TrimPrefix(lines[0], "\ufeff")) != "---" {
		return nil, 0
	}
	offset := len(lines[0])
	for _, line := range lines[1:] {
		offset += len(line)
		if strings.TrimSpace(line) == "---" {
			return block, offset
		}
		block = append(block, strings.TrimRight(line, "\r\n"))
	}
	return nil, 0
}

func parseFrontmatter(data []byte) frontmatter {
	block, start := frontmatterBlock(data)
	out := frontmatter{bodyStart: start}
	if start == 0 {
		return out
	}
	doc := map[string]any{}
	if yaml.Unmarshal([]byte(strings.Join(block, "\n")), &doc) == nil {
		out.values = doc
	}
	for i := 0; i < len(block) && len(out.fields) < maxFields; i++ {
		m := topKey.FindStringSubmatch(block[i])
		if m == nil {
			continue
		}
		end := i + 1
		for end < len(block) && !topKey.MatchString(block[end]) {
			end++
		}
		value := out.valueOf(m[1], strings.TrimSpace(m[2]), block[i+1:end])
		out.fields = append(out.fields, Field{Key: m[1], Value: clip(value, maxFieldValue)})
	}
	return out
}

func (f frontmatter) valueOf(key, line string, rest []string) string {
	switch v := f.values[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any, []any:
		// A flow value is shown as written.
		if strings.HasPrefix(line, "[") || strings.HasPrefix(line, "{") {
			return line
		}
		if data, err := json.Marshal(v); err == nil {
			return string(data)
		}
	}
	// Numbers and unreadable blocks are kept as written, so 1.10 stays 1.10.
	if line == "" || strings.HasPrefix(line, "|") || strings.HasPrefix(line, ">") {
		return dedent(rest)
	}
	return unquote(line)
}

func dedent(lines []string) string {
	trimmed := make([]string, len(lines))
	for i, l := range lines {
		trimmed[i] = strings.TrimSpace(l)
	}
	return strings.TrimSpace(strings.Join(trimmed, "\n"))
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

func (f frontmatter) str(key string) string {
	for _, field := range f.fields {
		if field.Key == key {
			return field.Value
		}
	}
	return ""
}

// list reads a value written as a YAML list or as one line. spaces says that a
// space separates items too.
func (f frontmatter) list(key string, spaces bool) []string {
	if v, ok := f.values[key].([]any); ok {
		return textList(v)
	}
	value := f.str(key)
	if strings.HasPrefix(value, "- ") {
		var out []string
		for line := range strings.SplitSeq(value, "\n") {
			out = append(out, unquote(strings.TrimSpace(strings.TrimPrefix(line, "- "))))
		}
		return out
	}
	if strings.HasPrefix(value, "[") {
		value = strings.TrimSuffix(value[1:], "]")
	}
	return splitItems(value, spaces && !strings.Contains(value, ","))
}

// splitItems splits on commas, or on spaces, outside brackets: "{a,b}" and
// "Bash(git add:*)" stay whole.
func splitItems(s string, onSpace bool) []string {
	var out []string
	depth, start := 0, 0
	flush := func(end int) {
		if item := unquote(strings.TrimSpace(s[start:end])); item != "" {
			out = append(out, item)
		}
		start = end + 1
	}
	separator := func(c byte) bool {
		if onSpace {
			return c == ' ' || c == '\t'
		}
		return c == ','
	}
	for i := range len(s) {
		switch c := s[i]; {
		case c == '(' || c == '{':
			depth++
		case (c == ')' || c == '}') && depth > 0:
			depth--
		case depth == 0 && separator(c):
			flush(i)
		}
	}
	flush(len(s))
	return out
}
