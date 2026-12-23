package workspacesearch

import (
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

// maxIgnoreFile is how much of one .gitignore is read.
const maxIgnoreFile = 64 << 10

// ignoreRule is one line of a .gitignore.
type ignoreRule struct {
	// base is the directory of the file, "." for the top one.
	base    string
	pattern *regexp.Regexp
	negated bool
	dirOnly bool
}

// ignoreStack holds the rules of the .gitignore files from the top down to one directory.
type ignoreStack []ignoreRule

// with adds the rules of dir's .gitignore.
func (s ignoreStack) with(root *os.Root, dir string) ignoreStack {
	name := path.Join(dir, ".gitignore")
	// Only a regular file is read: opening a pipe would block.
	if info, err := root.Lstat(name); err != nil || !info.Mode().IsRegular() {
		return s
	}
	f, err := root.Open(name)
	if err != nil {
		return s
	}
	defer func() { _ = f.Close() }()
	body, err := io.ReadAll(io.LimitReader(f, maxIgnoreFile))
	if err != nil {
		return s
	}
	out := slices.Clip(s)
	for line := range strings.SplitSeq(string(body), "\n") {
		if rule, ok := parseIgnoreLine(dir, line); ok {
			out = append(out, rule)
		}
	}
	return out
}

// ignored reports what the last matching rule says of rel.
func (s ignoreStack) ignored(rel string, isDir bool) bool {
	for _, rule := range slices.Backward(s) {
		sub := rel
		if rule.base != "." {
			sub = strings.TrimPrefix(rel, rule.base+"/")
		}
		if (isDir || !rule.dirOnly) && rule.pattern.MatchString(sub) {
			return !rule.negated
		}
	}
	return false
}

func parseIgnoreLine(base, line string) (ignoreRule, bool) {
	line = strings.TrimRight(line, " \r")
	if line == "" || strings.HasPrefix(line, "#") {
		return ignoreRule{}, false
	}
	rule := ignoreRule{base: base}
	line, rule.negated = strings.CutPrefix(line, "!")
	line, rule.dirOnly = strings.CutSuffix(line, "/")
	// A pattern with a slash is read from its file's directory, any other matches at every depth.
	anchored := strings.Contains(line, "/")
	line = strings.TrimPrefix(line, "/")
	if line == "" {
		return ignoreRule{}, false
	}
	pattern, err := regexp.Compile(globExpression(line, anchored))
	if err != nil {
		return ignoreRule{}, false
	}
	rule.pattern = pattern
	return rule, true
}

// globExpression is the regular expression of the pattern of a .gitignore line. An anchored pattern is read from
// its file's directory only.
func globExpression(line string, anchored bool) string {
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case strings.HasPrefix(line[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(line[i:], "**"):
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '[':
			end := strings.IndexByte(line[i+1:], ']')
			if end < 0 {
				b.WriteString(`\[`)
				continue
			}
			class := line[i+1 : i+1+end]
			if rest, ok := strings.CutPrefix(class, "!"); ok {
				class = "^" + rest
			}
			b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
			i += end + 1
		case c == '\\' && i+1 < len(line):
			i++
			b.WriteString(regexp.QuoteMeta(line[i : i+1]))
		default:
			b.WriteString(regexp.QuoteMeta(line[i : i+1]))
		}
	}
	b.WriteString("$")
	return b.String()
}
