package source

// A small reader of TOML, for the agent files of Codex. It returns the string
// values of the keys above the first table header. It reads other values only
// to step over them. A file it cannot read is an error as a whole.

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

var errTOML = errors.New("not TOML that can be read")

type tomlReader struct {
	s   string
	pos int
}

// tomlStrings returns the top-level keys of data whose value is a string.
func tomlStrings(data []byte) (map[string]string, error) {
	s := strings.ReplaceAll(string(withoutBOM(data)), "\r\n", "\n")
	if !utf8.ValidString(s) || strings.IndexFunc(s, isControl) >= 0 {
		return nil, fmt.Errorf("%w: it holds a byte that is not text", errTOML)
	}
	r := &tomlReader{s: s}
	out, seen := map[string]string{}, map[string]bool{}
	for {
		r.skipBlank()
		if r.pos >= len(r.s) || r.s[r.pos] == '[' {
			return out, nil
		}
		key, err := r.key()
		if err != nil {
			return nil, r.fail(err)
		}
		if seen[key] {
			return nil, r.fail(fmt.Errorf("the key %q is set twice", clip(key, maxPluginName)))
		}
		seen[key] = true
		if r.pos < len(r.s) && (r.s[r.pos] == '"' || r.s[r.pos] == '\'') {
			value, err := r.str()
			if err != nil {
				return nil, r.fail(err)
			}
			out[key] = value
		} else if err := r.skipValue(); err != nil {
			return nil, r.fail(err)
		}
		if err := r.endOfLine(); err != nil {
			return nil, r.fail(err)
		}
	}
}

// isControl reports a control character that TOML allows nowhere.
func isControl(c rune) bool { return c != '\t' && c != '\n' && (c < 0x20 || c == 0x7f) }

func (r *tomlReader) fail(err error) error {
	line := 1 + strings.Count(r.s[:min(r.pos, len(r.s))], "\n")
	return fmt.Errorf("%w: line %d: %w", errTOML, line, err)
}

func (r *tomlReader) skipSpace() {
	for r.pos < len(r.s) && (r.s[r.pos] == ' ' || r.s[r.pos] == '\t') {
		r.pos++
	}
}

func (r *tomlReader) skipComment() {
	if r.pos >= len(r.s) || r.s[r.pos] != '#' {
		return
	}
	if end := strings.IndexByte(r.s[r.pos:], '\n'); end >= 0 {
		r.pos += end
		return
	}
	r.pos = len(r.s)
}

// skipBlank steps over spaces, comments and empty lines.
func (r *tomlReader) skipBlank() {
	for {
		r.skipSpace()
		r.skipComment()
		if r.pos >= len(r.s) || r.s[r.pos] != '\n' {
			return
		}
		r.pos++
	}
}

func (r *tomlReader) endOfLine() error {
	r.skipSpace()
	r.skipComment()
	if r.pos < len(r.s) && r.s[r.pos] != '\n' {
		return errors.New("there is text after a value")
	}
	return nil
}

// key reads a key and its "=". The parts of a dotted key stay joined by dots,
// with each part quoted again, so that "a.b" and a.b differ.
func (r *tomlReader) key() (string, error) {
	var parts []string
	for {
		r.skipSpace()
		start := r.pos
		var part string
		if r.pos < len(r.s) && (r.s[r.pos] == '"' || r.s[r.pos] == '\'') {
			p, err := r.str()
			if err != nil {
				return "", err
			}
			part = p
		} else {
			for r.pos < len(r.s) && isBareKey(r.s[r.pos]) {
				r.pos++
			}
			part = r.s[start:r.pos]
			if part == "" {
				return "", errors.New("a key is missing")
			}
		}
		if strings.Contains(part, ".") {
			part = strconv.Quote(part)
		}
		parts = append(parts, part)
		r.skipSpace()
		switch {
		case r.pos < len(r.s) && r.s[r.pos] == '.':
			r.pos++
		case r.pos < len(r.s) && r.s[r.pos] == '=':
			r.pos++
			r.skipSpace()
			return strings.Join(parts, "."), nil
		default:
			return "", errors.New(`a key has no "="`)
		}
	}
}

func isBareKey(c byte) bool {
	return c == '-' || c == '_' || ('0' <= c && c <= '9') || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

// str reads the string that starts at the reader, in any of the four forms.
func (r *tomlReader) str() (string, error) {
	quote := r.s[r.pos]
	long := strings.Repeat(string(quote), 3)
	multi := strings.HasPrefix(r.s[r.pos:], long)
	if multi {
		r.pos += len(long)
		// A newline right after the opening quotes is not part of the text.
		if r.pos < len(r.s) && r.s[r.pos] == '\n' {
			r.pos++
		}
	} else {
		r.pos++
	}
	var b strings.Builder
	for r.pos < len(r.s) {
		c := r.s[r.pos]
		switch {
		case c == quote && !multi:
			r.pos++
			return b.String(), nil
		case c == quote && strings.HasPrefix(r.s[r.pos:], long):
			r.closeLong(&b, long)
			return b.String(), nil
		case c == '\n' && !multi:
			return "", errors.New("a string is not closed")
		case c == '\\' && quote == '"':
			if err := r.escape(&b, multi); err != nil {
				return "", err
			}
		default:
			b.WriteByte(c)
			r.pos++
		}
	}
	return "", errors.New("a string is not closed")
}

// closeLong reads the quotes that close a multi-line string. Up to two quotes
// before the closing three are part of the text.
func (r *tomlReader) closeLong(b *strings.Builder, long string) {
	n := len(long)
	for n < len(long)+2 && r.pos+n < len(r.s) && r.s[r.pos+n] == long[0] {
		n++
	}
	b.WriteString(long[:n-len(long)])
	r.pos += n
}

var tomlEscapes = map[byte]byte{'b': '\b', 't': '\t', 'n': '\n', 'f': '\f', 'r': '\r', '"': '"', '\\': '\\'}

// escape reads the escape at the reader into b.
func (r *tomlReader) escape(b *strings.Builder, multi bool) error {
	rest := r.s[r.pos+1:]
	// A backslash that ends a line joins it with the next text.
	if multi {
		if after := strings.TrimLeft(rest, " \t"); strings.HasPrefix(after, "\n") {
			r.pos = len(r.s) - len(strings.TrimLeft(after, " \t\n"))
			return nil
		}
	}
	if rest == "" {
		return errors.New("a string is not closed")
	}
	if c, ok := tomlEscapes[rest[0]]; ok {
		b.WriteByte(c)
		r.pos += 2
		return nil
	}
	digits := map[byte]int{'u': 4, 'U': 8}[rest[0]]
	if digits == 0 || len(rest) <= digits {
		return errors.New("a string has an unknown escape")
	}
	n, err := strconv.ParseUint(rest[1:1+digits], 16, 32)
	if err != nil || n > utf8.MaxRune || !utf8.ValidRune(rune(n)) {
		return errors.New("a string has an unknown escape")
	}
	b.WriteRune(rune(n))
	r.pos += 2 + digits
	return nil
}

// skipValue steps over a value that is no string: a number, a boolean, a date,
// an array or an inline table. Arrays may cover several lines.
func (r *tomlReader) skipValue() error {
	start, depth := r.pos, 0
	for r.pos < len(r.s) {
		switch r.s[r.pos] {
		case '"', '\'':
			if depth == 0 {
				return errors.New("there is text after a value")
			}
			if _, err := r.str(); err != nil {
				return err
			}
			continue
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case '#':
			if depth == 0 {
				return r.valueRead(start, depth)
			}
			r.skipComment()
			continue
		case '\n':
			if depth == 0 {
				return r.valueRead(start, depth)
			}
		}
		r.pos++
	}
	return r.valueRead(start, depth)
}

func (r *tomlReader) valueRead(start, depth int) error {
	if depth != 0 || strings.TrimSpace(r.s[start:r.pos]) == "" {
		return errors.New("a value is missing or not closed")
	}
	return nil
}
