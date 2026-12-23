package software

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const repository = "../../../.."

// TestToolImages holds tools.yaml to what builds the images: a folder software/<name>/<version> with its locks, the
// commands the image exports and the target of docker-bake.hcl.
func TestToolImages(t *testing.T) {
	t.Parallel()
	bake, err := os.ReadFile(filepath.Join(repository, "docker-bake.hcl"))
	if err != nil {
		t.Fatal(err)
	}
	var want, got, built []string
	for _, m := range regexp.MustCompile(`\{ name = "([^"]+)", version = "([^"]+)" \}`).FindAllStringSubmatch(string(bake), -1) {
		built = append(built, m[1]+"/"+m[2])
	}
	for _, e := range Default().Entries() {
		if e.Kind != KindTool {
			continue
		}
		commands, err := os.ReadFile(filepath.Join(repository, "software", e.Name, "tool", "commands"))
		if err != nil {
			t.Errorf("%s: %v", e.Name, err)
		}
		if !slices.Equal(strings.Fields(string(commands)), e.Commands) {
			t.Errorf("%s: the image exports %q, tools.yaml names %q", e.Name, strings.Fields(string(commands)), e.Commands)
		}
		for _, v := range e.Versions {
			want = append(want, e.Name+"/"+v.Version)
			if v.DownloadMB <= 0 {
				t.Errorf("%s %s: download_mb is not measured", e.Name, v.Version)
			}
		}
	}
	folders, err := filepath.Glob(filepath.Join(repository, "software", "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		info, err := os.Stat(folder)
		if err != nil {
			t.Fatal(err)
		}
		if !info.IsDir() || info.Name() == "tool" || filepath.Base(filepath.Dir(folder)) == "__pycache__" {
			continue
		}
		name := filepath.Base(filepath.Dir(folder)) + "/" + info.Name()
		got = append(got, name)
		checkLocks(t, name, folder)
	}
	slices.Sort(want)
	slices.Sort(got)
	slices.Sort(built)
	if !slices.Equal(want, got) {
		t.Errorf("folders of software/ %q, versions of tools.yaml %q", got, want)
	}
	if !slices.Equal(want, built) {
		t.Errorf("targets of docker-bake.hcl %q, versions of tools.yaml %q", built, want)
	}
}

// checkLocks refuses a tool that pins nothing for an architecture, or an input without a sha256.
func checkLocks(t *testing.T, name, folder string) {
	t.Helper()
	entry := map[string]*regexp.Regexp{
		"":              regexp.MustCompile(`^https://conda\.anaconda\.org/conda-forge/\S+#sha256:[0-9a-f]{64}$`),
		"files-":        regexp.MustCompile(`^[0-9a-f]{64} https://\S+ \S+$`),
		"requirements-": regexp.MustCompile(`--hash=sha256:[0-9a-f]{64}`),
	}
	inputs := map[string][]string{
		"": {"conda.txt"}, "files-": {"sources.txt", "debs.txt"}, "requirements-": {"requirements.txt"},
	}
	for prefix, sources := range inputs {
		if !slices.ContainsFunc(sources, func(source string) bool {
			_, err := os.Stat(filepath.Join(folder, source))
			return err == nil
		}) {
			continue
		}
		for _, platform := range []string{"linux-64", "linux-aarch64"} {
			data, err := os.ReadFile(filepath.Join(folder, prefix+platform+".lock"))
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			pinned := 0
			for line := range strings.Lines(string(data)) {
				line = strings.TrimSpace(line)
				switch {
				case prefix == "requirements-":
					pinned += len(entry[prefix].FindAllString(line, -1))
				case line == "@EXPLICIT":
				case entry[prefix].MatchString(line):
					pinned++
				default:
					t.Errorf("%s: %s%s.lock: %q has no sha256", name, prefix, platform, line)
				}
			}
			if pinned == 0 {
				t.Errorf("%s: %s%s.lock pins nothing", name, prefix, platform)
			}
		}
	}
}
