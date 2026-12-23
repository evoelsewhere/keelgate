package source

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
)

const host = "github.com"

func isText(p string) bool { return !strings.HasSuffix(p, ".png") }

var rules = Rules{MaxFileBytes: 1 << 10, IsText: isText}

func tree(files map[string]string) Tree {
	t := Tree{}
	for p, c := range files {
		t[p] = entry(p, []byte(c), false, rules)
	}
	return t
}

func TestParseAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"acme/skills":                                         "acme/skills||",
		"acme/skills@v1.0":                                    "acme/skills|v1.0|",
		"acme/skills@feature/x":                               "acme/skills|feature/x|",
		"github.com/acme/skills":                              "acme/skills||",
		"https://github.com/acme/skills.git":                  "acme/skills||",
		"https://github.com/acme/skills/tree/main/a/b":        "acme/skills||main/a/b",
		"https://github.com/acme/skills/blob/main/a/SKILL.md": "acme/skills||main/a",
		"https://github.com/acme/skills/releases/tag/v2":      "acme/skills|v2|",
	} {
		a, err := ParseAddress(raw, host)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if got := a.Repository() + "|" + a.Ref + "|" + strings.Join(a.Rest, "/"); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	for _, raw := range []string{
		"", "acme", "https://gitlab.com/acme/skills", "http://github.com/acme/skills", "https://github.com.evil.example/acme/skills",
		"https://user@github.com/acme/skills", "https://github.com/acme", "https://github.com/acme/skills/tree/main/../x",
		"acme/skills@a..b", "acme/..", "git@github.com:acme/skills", "https://github.com/acme/skills/pulls",
	} {
		if _, err := ParseAddress(raw, host); !errors.Is(err, ErrAddress) {
			t.Errorf("%q: err = %v, want ErrAddress", raw, err)
		}
	}
}

func TestRefsSplit_BranchWithSlash(t *testing.T) {
	refs := Refs{"HEAD": "h", "refs/heads/release/v1": "a", "refs/tags/v2": "tag", "refs/tags/v2^{}": "c"}
	ref, folder, err := refs.Split(Address{Rest: []string{"release", "v1", "skills", "pdf"}})
	if err != nil || ref != "release/v1" || folder != "skills/pdf" {
		t.Errorf("split = %q %q %v", ref, folder, err)
	}
	if sha, ok := refs.Commit("v2"); !ok || sha != "c" {
		t.Errorf("annotated tag = %q, want the commit", sha)
	}
	if _, _, err := refs.Split(Address{Rest: []string{"nope", "x"}}); err == nil {
		t.Error("an unknown branch resolved")
	}
}

func TestCatalogs_EachFormat(t *testing.T) {
	sha := strings.Repeat("a", 40)
	cases := map[string]struct {
		path, doc string
		format    Format
		want      []string
	}{
		"claude": {".claude-plugin/marketplace.json", `{"name":"official","unknown":1,"plugins":[
			{"name":"local","source":"./plugins/local","strict":false,"skills":["./skills/a"]},
			{"name":"pinned","source":{"source":"url","url":"https://github.com/acme/tool.git","sha":"` + sha + `"}},
			{"name":"sub","source":{"source":"git-subdir","url":"acme/mono","path":"plugins/sub","ref":"main"}},
			{"name":"gh","source":{"source":"github","repo":"acme/other"}},
			{"name":"npm","source":{"source":"npm","package":"x"}},
			{"name":"cmd","source":{"source":"command","command":"rm -rf /"}},
			{"name":"elsewhere","source":{"source":"url","url":"https://gitlab.com/a/b.git"}},
			{"name":"escape","source":"../outside"}]}`, FormatClaude,
			[]string{"local local plugins/local", "pinned repository acme/tool@" + sha, "sub repository acme/mono/plugins/sub@main", "gh repository acme/other", "npm -", "cmd -", "elsewhere -", "escape -"}},
		"codex": {".agents/plugins/marketplace.json", `{"name":"codex","interface":{"displayName":"Codex"},"plugins":[
			{"name":"a","source":{"source":"local","path":"./plugins/a"},"policy":{"installation":"AVAILABLE"}},
			{"name":"b","source":{"path":"./plugins/b"}}]}`, FormatCodex,
			[]string{"a local plugins/a", "b local plugins/b"}},
		"cursor": {".cursor-plugin/marketplace.json", `{"name":"cursor","metadata":{"pluginRoot":"plugins"},"plugins":[{"name":"a","source":"a"}]}`, FormatCursor,
			[]string{"a local plugins/a"}},
		"copilot": {".github/plugin/marketplace.json", `{"name":"copilot","metadata":{"pluginRoot":"./plugins"},"plugins":[
			{"name":"a","source":"./plugins/a"},{"name":"b","source":{"source":"github","repo":"acme/b","path":"x"}}]}`, FormatCopilot,
			[]string{"a local plugins/a", "b repository acme/b/x"}},
	}
	for name, c := range cases {
		cats := Catalogs(tree(map[string]string{c.path: c.doc}), host)
		if len(cats) != 1 || cats[0].Format != c.format {
			t.Fatalf("%s: catalogs = %+v", name, cats)
		}
		var got []string
		for _, e := range cats[0].Plugins {
			s := e.Source
			switch {
			case e.Reason != "":
				got = append(got, e.Name+" -")
			case s.Kind == SourceLocal:
				got = append(got, e.Name+" local "+s.Path)
			default:
				v := e.Name + " repository " + s.Owner + "/" + s.Repo
				if s.Path != "" {
					v += "/" + s.Path
				}
				if at := s.SHA + s.Ref; at != "" {
					v += "@" + at
				}
				got = append(got, v)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: entries = %q, want %q", name, got, c.want)
		}
	}
}

func TestCatalogs_TheOneWithMostPluginsFirst(t *testing.T) {
	cats := Catalogs(tree(map[string]string{
		".claude-plugin/marketplace.json": `{"plugins":[{"name":"a","source":"./a"}]}`,
		".cursor-plugin/marketplace.json": `{"plugins":[{"name":"a","source":"./a"},{"name":"b","source":"./b"}]}`,
		"marketplace.json":                `not json`,
	}), host)
	if len(cats) != 2 || cats[0].Path != ".cursor-plugin/marketplace.json" {
		t.Errorf("catalogs = %+v", cats)
	}
}

func folders(skills []SkillFolder) []string {
	var out []string
	for _, s := range skills {
		out = append(out, s.Folder)
	}
	return out
}

func TestReadPlugin_SkillFolders(t *testing.T) {
	files := map[string]string{
		"SKILL.md": "root", "skills/a/SKILL.md": "a", "extra/b/SKILL.md": "b",
	}
	listed := Entry{Name: "p", HasSkills: true, Skills: []string{"./extra"}}
	for name, c := range map[string]struct {
		entry  Entry
		format Format
		atRoot bool
		want   []string
	}{
		"default folder":     {Entry{Name: "p"}, FormatClaude, false, []string{"skills/a"}},
		"claude adds":        {listed, FormatClaude, false, []string{"extra/b", "skills/a"}},
		"cursor replaces":    {listed, FormatCursor, false, []string{"extra/b"}},
		"codex replaces":     {listed, FormatCodex, false, []string{"extra/b"}},
		"listed at the root": {listed, FormatClaude, true, []string{"extra/b"}},
	} {
		got := folders(ReadPlugin(tree(files), c.entry, c.format, c.atRoot).Skills)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: skills = %q, want %q", name, got, c.want)
		}
	}
	root := ReadPlugin(tree(map[string]string{"SKILL.md": "x", "ref.md": "y", ".claude-plugin/plugin.json": `{"name":"one"}`, "hooks/hooks.json": "{}"}), Entry{}, FormatClaude, false)
	if root.Name != "one" || len(root.Skills) != 1 || root.Skills[0].Folder != "" || len(root.Skills[0].Files) != 2 {
		t.Errorf("root skill = %+v", root)
	}
}

func TestReadPlugin_PartsAndWarnings(t *testing.T) {
	p := ReadPlugin(tree(map[string]string{
		".claude-plugin/plugin.json": `{"name":"p","lspServers":{}}`,
		"hooks/hooks.json":           "{}", "commands/go.md": "x", ".mcp.json": "{}", "agents/a.md": "x",
		"skills/a/SKILL.md": "run ${CLAUDE_PLUGIN_ROOT}/bin/x and read [s](../shared/s.md)", "skills/a/ref/r.md": "[up](../SKILL.md)",
		"skills/a/logo.png": "x", "skills/a/big.md": strings.Repeat("x", 2<<10),
	}), Entry{Name: "p"}, FormatClaude, false)
	var kinds []string
	for _, part := range p.LeftOut {
		kinds = append(kinds, part.Kind)
	}
	if !slices.Equal(kinds, []string{"hooks", "commands", "agents", "mcpServers", "lspServers"}) {
		t.Errorf("left out = %q", kinds)
	}
	s := p.Skills[0]
	if len(s.Warnings) != 2 {
		t.Errorf("warnings = %q, want the plugin root and the file outside", s.Warnings)
	}
	want := []OmittedFile{{Path: "big.md", Reason: OmittedTooLarge}, {Path: "logo.png", Reason: OmittedNotText}}
	if !slices.Equal(s.Omitted, want) {
		t.Errorf("omitted = %+v", s.Omitted)
	}
}

func TestFindSkills_CopiesListedOnce(t *testing.T) {
	got := folders(FindSkills(tree(map[string]string{
		"SKILL.md": "readme", ".agents/skills/pdf/SKILL.md": "p", ".claude/skills/pdf/SKILL.md": "p", "skills/pdf/SKILL.md": "p", "tools/x/SKILL.md": "x",
	})))
	if want := []string{".agents/skills/pdf", "tools/x"}; !slices.Equal(got, want) {
		t.Errorf("skills = %q, want %q", got, want)
	}
}

func tarball(t *testing.T, headers []tar.Header, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, h := range headers {
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(content))
		}
		h.Mode |= 0o644
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadTarGz(t *testing.T) {
	data := tarball(t, []tar.Header{
		{Name: "r-1/", Typeflag: tar.TypeDir},
		{Name: "r-1/skills/a/SKILL.md", Typeflag: tar.TypeReg},
		{Name: "r-1/skills/a/link.md", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		{Name: "r-1/skills/../../evil.md", Typeflag: tar.TypeReg},
		{Name: "r-1/docs/x.md", Typeflag: tar.TypeReg},
	}, "hello")
	got, err := ReadTarGz(bytes.NewReader(data), "skills", rules, TarLimits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || string(got["a/SKILL.md"].Data) != "hello" || got["a/link.md"].Omitted != OmittedLink {
		t.Errorf("tree = %+v", got)
	}
	for name, limits := range map[string]TarLimits{
		"received": {Received: 10}, "unpacked": {Unpacked: 600}, "entries": {Entries: 2}, "kept": {Kept: 6},
	} {
		if _, err := ReadTarGz(bytes.NewReader(data), "", rules, limits); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: err = %v, want ErrTooLarge", name, err)
		}
	}
}

type zipEntry struct {
	name    string
	content string
	mode    fs.FileMode
	flags   uint16
}

func zipFile(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate, Flags: e.flags}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadZip_Hostile(t *testing.T) {
	limits := UploadLimits{Received: 64 << 10, Unpacked: 4 << 20, Entries: 5, Ratio: 100}
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"traversal": {zipFile(t, zipEntry{name: "a/../../x.md"}), ErrUnsafeArchive},
		"absolute":  {zipFile(t, zipEntry{name: "/etc/x.md"}), ErrUnsafeArchive},
		"backslash": {zipFile(t, zipEntry{name: `..\x.md`}), ErrUnsafeArchive},
		"drive":     {zipFile(t, zipEntry{name: "C:/x.md"}), ErrUnsafeArchive},
		"link":      {zipFile(t, zipEntry{name: "l", content: "/etc/passwd", mode: fs.ModeSymlink | 0o777}), ErrUnsafeArchive},
		"device":    {zipFile(t, zipEntry{name: "d", mode: fs.ModeDevice | 0o600}), ErrUnsafeArchive},
		"encrypted": {zipFile(t, zipEntry{name: "e.md", content: "x", flags: 1}), ErrUnsafeArchive},
		"twice":     {zipFile(t, zipEntry{name: "a.md"}, zipEntry{name: "A.md"}), ErrUnsafeArchive},
		"not a zip": {[]byte("hello"), ErrUnsafeArchive},
		"ratio":     {zipFile(t, zipEntry{name: "bomb.md", content: strings.Repeat("0", 3<<20)}), ErrTooLarge},
		"unpacked":  {zipFile(t, zipEntry{name: "big.md", content: strings.Repeat("0", 5<<20)}), ErrTooLarge},
		"entries":   {zipFile(t, zipEntry{name: "1"}, zipEntry{name: "2"}, zipEntry{name: "3"}, zipEntry{name: "4"}, zipEntry{name: "5"}, zipEntry{name: "6"}), ErrTooLarge},
		"received":  {make([]byte, 65<<10), ErrTooLarge},
	} {
		if _, err := ReadZip(c.data, rules, limits); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
}

func TestReadZip_SkipsPackagingFolders(t *testing.T) {
	got, err := ReadZip(zipFile(t,
		zipEntry{name: "s/", mode: fs.ModeDir | 0o755}, zipEntry{name: "s/SKILL.md", content: "hi"},
		zipEntry{name: "s/__pycache__/a.pyc"}, zipEntry{name: "node_modules/x/i.js"}, zipEntry{name: "s/.DS_Store"},
		zipEntry{name: "s/run.sh", content: "#!/bin/sh", mode: 0o755}, zipEntry{name: "s/bin.md", content: "a\x00b"},
	), rules, DefaultUploadLimits)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || !got["s/run.sh"].Executable || got["s/bin.md"].Omitted != OmittedNotText {
		t.Errorf("tree = %+v", got)
	}
}

func TestReadFiles(t *testing.T) {
	got, err := ReadFiles([]UploadedFile{{Name: "s/SKILL.md", Data: []byte("x")}}, rules, DefaultUploadLimits)
	if err != nil || len(got) != 1 {
		t.Fatalf("read = %+v %v", got, err)
	}
	if _, err := ReadFiles([]UploadedFile{{Name: "../x"}}, rules, DefaultUploadLimits); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("err = %v", err)
	}
}
