package source

import (
	"maps"
	"testing"
)

func TestTOMLStrings(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		want map[string]string
	}{
		"empty":                {"", map[string]string{}},
		"basic and literal":    {"a = \"x\"\nb='y\\n'\n", map[string]string{"a": "x", "b": `y\n`}},
		"escapes":              {`a = "q\"\\\t\n\u00e9\U0001F600"`, map[string]string{"a": "q\"\\\t\n\u00e9\U0001F600"}},
		"hash in strings":      {"a = \"# no\" # yes\nb = '#'\nc = \"\"\"\n# kept\n\"\"\"", map[string]string{"a": "# no", "b": "#", "c": "# kept\n"}},
		"multi-line literal":   {"a = '''\nC:\\x\n\"\"\"\n'''\n", map[string]string{"a": "C:\\x\n\"\"\"\n"}},
		"quotes before end":    {`a = """say "x""""`, map[string]string{"a": `say "x"`}},
		"line ending":          {"a = \"\"\"one \\  \n\n   two\"\"\"", map[string]string{"a": "one two"}},
		"crlf":                 {"a = \"\"\"\r\nl1\r\nl2\"\"\"\r\nb = 'c'\r\n", map[string]string{"a": "l1\nl2", "b": "c"}},
		"byte order mark":      {"\ufeffa='x'", map[string]string{"a": "x"}},
		"stops at a table":     {"a='x'\n[t]\nb='y'\nc=\"", map[string]string{"a": "x"}},
		"other values":         {"n = 1\nb = true\nl = [\n \"]\", # ]\n [2],\n]\nt = { k = '}' }\na='x'", map[string]string{"a": "x"}},
		"dotted and quoted":    {"a.b = 'x'\n\"c\" = 'y'\n\"a.b\" = 'z'", map[string]string{"a.b": "x", "c": "y", `"a.b"`: "z"}},
		"unterminated":         {`a = "x`, nil},
		"unterminated literal": {"a = 'x\n'", nil},
		"unterminated long":    {"a = \"\"\"x\"\"", nil},
		"unterminated array":   {"a = [1,\nb = 'x'", nil},
		"unknown escape":       {`a = "\q"`, nil},
		"short unicode":        {`a = "\u00"`, nil},
		"surrogate":            {`a = "\ud800"`, nil},
		"text after a value":   {`a = "x" y`, nil},
		"set twice":            {"a='x'\na='y'", nil},
		"no value":             {"a = \n", nil},
		"no equals":            {"just text", nil},
		"markdown":             {"---\nname: x\n---\n", nil},
		"control byte":         {"a = 'x\x00'", nil},
		"not utf-8":            {"a = '\xff'", nil},
	} {
		got, err := tomlStrings([]byte(tc.in))
		if (err != nil) != (tc.want == nil) || !maps.Equal(got, tc.want) {
			t.Errorf("%s: %q, %v, want %q", name, got, err, tc.want)
		}
	}
}
