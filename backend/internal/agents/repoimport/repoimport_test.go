package repoimport

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

type file struct{ name, content string }

func open(t *testing.T, files ...file) Open {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{Name: "acme-agents-abc/" + f.name, Typeflag: tar.TypeReg, Size: int64(len(f.content)), Mode: 0o644}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	return func(read func(io.Reader) error) error { return read(bytes.NewReader(buf.Bytes())) }
}

const (
	head  = "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\n"
	env   = head + "kind: Environment\nmetadata: {name: dev}\nspec: {displayName: Dev}\n"
	agent = head + "kind: Agent\nmetadata: {name: po}\nspec: {displayName: PO, model: {family: anthropic, name: sonnet}, environments: [{name: dev}]}\n"
	role  = head + "kind: PolicyRole\nmetadata: {name: admin}\nspec: {name: admin, scopes: [\"agents:runs:write\"]}\n"
	index = "version: 1\nname: Factory\nresources: [keelgate]\n"
)

func TestRead(t *testing.T) {
	b, err := Read(open(t,
		file{"README.md", "# hi"}, file{"compose.yaml", "services: {}"},
		file{"keelgate/agents.yaml", agent}, file{"keelgate/deep/env.yml", env}, file{"keelgate/.draft.yaml", "not: [yaml"},
		file{"keelgate.yml", index}), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "Factory" || len(b.Items) != 2 || b.Items[0].Kind != declarative.KindEnvironments || b.Items[1].Kind != declarative.KindAgents || b.Items[1].Resource.Tenant != "acme" {
		t.Errorf("bundle = %+v, want the environment before the agent that needs it", b)
	}
}

func TestReadRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		files []file
		is    error
		says  string
	}{
		"no keelgate.yml":           {[]file{{"keelgate/env.yaml", env}}, ErrNoFile, "no keelgate.yml"},
		"only one below the root":   {[]file{{"sub/keelgate.yml", index}}, ErrNoFile, "no keelgate.yml"},
		"a newer version":           {[]file{{"keelgate.yml", "version: 2\nresources: [keelgate]\n"}}, ErrInvalid, "version 2"},
		"no version":                {[]file{{"keelgate.yml", "resources: [keelgate]\n"}}, ErrInvalid, "version 0"},
		"an unknown field":          {[]file{{"keelgate.yml", index + "folder: x\n"}}, ErrInvalid, "folder"},
		"no resources":              {[]file{{"keelgate.yml", "version: 1\n"}}, ErrInvalid, "lists no resources"},
		"a path outside":            {[]file{{"keelgate.yml", "version: 1\nresources: [../x]\n"}}, ErrInvalid, "../x"},
		"the whole repository":      {[]file{{"keelgate.yml", "version: 1\nresources: [.]\n"}}, ErrInvalid, "below the root"},
		"a path that is missing":    {[]file{{"keelgate/env.yaml", env}, {"keelgate.yml", "version: 1\nresources: [keelgate, more]\n"}}, ErrInvalid, `"more"`},
		"a file that does not read": {[]file{{"keelgate/env.yaml", "a: [b"}, {"keelgate.yml", index}}, ErrInvalid, "keelgate/env.yaml"},
		"no item":                   {[]file{{"keelgate/env.yaml", "# later"}, {"keelgate.yml", index}}, ErrInvalid, "names no environment"},
		"another kind":              {[]file{{"keelgate/r.yaml", role}, {"keelgate.yml", index}}, ErrInvalid, "PolicyRole"},
		"a namespace":               {[]file{{"keelgate/e.yaml", strings.Replace(env, "{name: dev}", "{name: dev, namespace: other}", 1)}, {"keelgate.yml", index}}, ErrInvalid, "metadata.namespace"},
		"an environment it lacks":   {[]file{{"keelgate/a.yaml", agent}, {"keelgate.yml", index}}, ErrInvalid, `"dev" of the environments`},
		"a trigger of a delegated agent": {[]file{{"keelgate/a.yaml", env + "---\n" + strings.Replace(agent, "displayName: PO", "displayName: PO, identityMode: delegated", 1)},
			{"keelgate/t.yaml", head + "kind: Trigger\nmetadata: {name: nightly}\nspec: {kind: scheduled, agent: po, promptTemplate: go, schedule: {cronExpression: '0 1 * * *'}}\n"}, {"keelgate.yml", index}}, ErrInvalid, "delegated agent"},
		"a name twice":    {[]file{{"keelgate/a.yaml", env}, {"keelgate/b.yaml", env}, {"keelgate.yml", index}}, ErrInvalid, "also declared"},
		"two index files": {[]file{{"keelgate.yaml", index}, {"keelgate.yml", index}}, ErrInvalid, "Keep one"},
	} {
		t.Run(name, func(t *testing.T) {
			b, err := Read(open(t, tc.files...), "acme")
			if !errors.Is(err, tc.is) || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("Read = %+v, %v; want %v that says %q", b, err, tc.is, tc.says)
			}
		})
	}
}

// Only what keelgate.yml names changes the fingerprint, so another merge applies nothing.
func TestFingerprint(t *testing.T) {
	read := func(files ...file) string {
		t.Helper()
		b, err := Read(open(t, files...), "acme")
		if err != nil {
			t.Fatal(err)
		}
		return b.Fingerprint
	}
	first := read(file{"keelgate/env.yaml", env}, file{"keelgate.yml", index}, file{"main.go", "a"})
	if again := read(file{"keelgate/env.yaml", env}, file{"keelgate.yml", index}, file{"main.go", "b"}); again != first {
		t.Error("a file that is not listed changed the fingerprint")
	}
	if changed := read(file{"keelgate/env.yaml", env + "# x\n"}, file{"keelgate.yml", index}); changed == first {
		t.Error("a listed file did not change the fingerprint")
	}
}

// The factory of this repository can be imported.
func TestReadThisRepository(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	var files []file
	for _, name := range []string{"factory/keelgate/agents.yaml", "factory/keelgate/environments.yaml", "factory/keelgate/triggers.yaml", FileName} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file{name, string(data)})
	}
	b, err := Read(open(t, files...), "acme")
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, item := range b.Items {
		count[item.Kind]++
	}
	if count[declarative.KindEnvironments] != 2 || count[declarative.KindAgents] != 9 || count[declarative.KindTriggers] != 11 {
		t.Errorf("items = %v", count)
	}
}
