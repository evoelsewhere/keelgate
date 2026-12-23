package source

import (
	"fmt"
	"slices"
	"testing"
)

func TestReferences(t *testing.T) {
	files := []SkillFile{
		{Path: "SKILL.md", Data: []byte("---\nname: a\n---\n" +
			"See [guide](references/guide.md#top) and [gone](gone.md) and [up](../shared/x.md).\n" +
			"Run `python scripts/run.py --in x` then `references/missing.md`.\n" +
			"Not these: [web](https://e.example/a.md) [a](#x) `scripts/*.py` `scripts/<name>.py` `src/app.ts` `package.json`\n" +
			"`path/to/file.md` `~/x/y.md` `/etc/hosts.conf` `[x](nothing.md)` e.g. and/or ${HOME}/a.sh\n" +
			"Save the result to `scripts/result.json`.\n" +
			"```\n[code](sample.md) references/sample.md\n```\n" +
			"Also read references/guide.md first, and ${CLAUDE_SKILL_DIR}/scripts/run.py.\n")},
		{Path: "references/guide.md", Data: []byte("Back to [skill](../SKILL.md); see `scripts/run.py`.\n")},
		{Path: "scripts/run.py", Data: []byte("open('references/nothing.md')")},
	}
	var got []string
	for _, r := range References(files) {
		got = append(got, fmt.Sprintf("%s %s:%d %s", r.Path, r.From, r.Line, r.Status))
	}
	want := []string{
		"references/guide.md SKILL.md:4 ok",
		"gone.md SKILL.md:4 missing",
		"../shared/x.md SKILL.md:4 outside",
		"scripts/run.py SKILL.md:5 ok",
		"references/missing.md SKILL.md:5 missing",
		"SKILL.md references/guide.md:1 ok",
		"scripts/run.py references/guide.md:1 ok",
	}
	if !slices.Equal(got, want) {
		t.Errorf("references =\n%q\nwant\n%q", got, want)
	}
}

func TestFrontmatter(t *testing.T) {
	doc := "\ufeff---\nname: a\ndescription: Use when: x\nmetadata:\n  version: 1\ntags: [a, b]\n---\nbody"
	got, start := Frontmatter([]byte(doc))
	want := []Field{{"name", "a"}, {"description", "Use when: x"}, {"metadata", "version: 1"}, {"tags", "[a, b]"}}
	if !slices.Equal(got, want) || doc[start:] != "body" {
		t.Errorf("fields = %q, body = %q", got, doc[start:])
	}
	strict, _ := Frontmatter([]byte("---\nb: >\n  one\n  two\na:\n  c: 1\n---\n"))
	if !slices.Equal(strict, []Field{{"b", "one two"}, {"a", `{"c":1}`}}) {
		t.Errorf("fields = %q", strict)
	}
	if f, at := Frontmatter([]byte("no block")); f != nil || at != 0 {
		t.Errorf("fields = %q %d", f, at)
	}
}
