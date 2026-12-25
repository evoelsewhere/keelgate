package software

import (
	"errors"
	"strings"
	"testing"
)

// TestCatalogueFiles loads the files of the release. Every rule of Load holds for them.
func TestCatalogueFiles(t *testing.T) {
	t.Parallel()
	c, err := Load(servicesYAML, toolsYAML, templatesYAML)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range c.Entries() {
		for _, v := range e.Versions {
			r, err := c.Resolve([]Selection{{Name: e.Name, Version: v.Version}})
			if err != nil {
				t.Errorf("%s %s: %v", e.Name, v.Version, err)
				continue
			}
			if r.Guide("secret", nil) == "" || strings.Contains(r.Guide("secret", nil), "{{") {
				t.Errorf("%s: guide %q", e.Name, r.Guide("secret", nil))
			}
		}
		if e.Kind == KindService {
			// ClickHouse listens on the loopback by default, once the image's override is hidden.
			if e.Name != "clickhouse" && !bindsLoopback(e) {
				t.Errorf("%s: nothing in its command or env binds 127.0.0.1", e.Name)
			}
		}
	}
}

// bindsLoopback reports that the entry names the loopback address somewhere in what starts it. The driver proves
// the rest on a running service.
func bindsLoopback(e Entry) bool {
	all := append(append([]string{}, e.Entrypoint...), e.Command...)
	for _, v := range e.Env {
		all = append(all, v)
	}
	s := strings.Join(all, " ")
	return strings.Contains(s, "127.0.0.1") || strings.Contains(s, "localhost")
}

const toolDoc = `
- {name: cli, label: CLI, group: databases, description: d, default: "1", versions: [{version: "1"}], commands: [c], variables: {CLI_HOME: /x}, usage: u}
`

func service(name, extra string) string {
	return `
- name: ` + name + `
  label: ` + name + `
  group: databases
  description: d
  default: "1"
  versions: [{version: "1", tag: "a/b:1", digest: "sha256:` + strings.Repeat("a", 64) + `"}]
  port: 1000
  user: "999:999"
  memory: 64Mi
  start_seconds: 10
  usage: u
` + extra
}

func TestLoadRefuses(t *testing.T) {
	t.Parallel()
	ok := service("db", "")
	for name, doc := range map[string]string{
		"unknown field":    service("db", "  colour: red\n"),
		"bad digest":       strings.Replace(ok, "sha256:aaaa", "sha256:zz", 1),
		"latest tag":       strings.Replace(ok, "a/b:1", "a/b:latest", 1),
		"missing usage":    strings.Replace(ok, "  usage: u\n", "", 1),
		"long usage":       strings.Replace(ok, "usage: u", "usage: "+strings.Repeat("u", MaxUsage+1), 1),
		"unknown group":    strings.Replace(ok, "group: databases", "group: games", 1),
		"port twice":       service("db", "  also_ports: [1000]\n"),
		"variable twice":   service("db", "  variables: {A: x, A: y}\n"),
		"root user":        strings.Replace(ok, "999:999", "0:0", 1),
		"uses nothing":     service("db", "  uses: [nothing]\n"),
		"default unknown":  strings.Replace(ok, `default: "1"`, `default: "2"`, 1),
		"name twice":       ok + ok,
		"reserved prefix":  strings.Replace(ok, "name: db", "name: custom/db", 1),
		"tool with a port": "",
	} {
		tools := toolDoc
		if name == "tool with a port" {
			doc, tools = ok, strings.Replace(toolDoc, "usage: u", "usage: u, port: 5", 1)
		}
		if _, err := Load([]byte(doc), []byte(tools), []byte("[]")); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, template := range map[string]string{
		"unknown software": `[{name: t, label: T, image: go, size: small, software: [{name: nothing}]}]`,
		"unknown version":  `[{name: t, label: T, image: go, size: small, software: [{name: db, version: "9"}]}]`,
		"no image":         `[{name: t, label: T, size: small, software: []}]`,
	} {
		if _, err := Load([]byte(ok), []byte(toolDoc), []byte(template)); !errors.Is(err, ErrInvalid) {
			t.Errorf("template with %s: %v", name, err)
		}
	}
}

func catalogue(t *testing.T) Catalog {
	t.Helper()
	services := service("db", "  uses: [cli]\n  variables: {URL: \"db://dev:{{password}}@localhost\"}\n  env: {P: \"{{password}}\"}\n") +
		service("same-port", "") +
		strings.Replace(service("queue", "  variables: {URL: q}\n"), "port: 1000", "port: 2000", 1)
	c, err := Load([]byte(services), []byte(toolDoc), []byte("[]"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestResolve(t *testing.T) {
	t.Parallel()
	c := catalogue(t)

	r, err := c.Resolve([]Selection{{Name: "db", Memory: "128Mi"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Services) != 1 || len(r.Tools) != 1 || !r.Tools[0].Implicit || r.Memory() != 128<<20 {
		t.Fatalf("resolved %+v", r)
	}
	if got := r.Summary(); got != "db 1" {
		t.Errorf("summary %q", got)
	}
	if got := r.Path(); got != Root+"/cli/exports" {
		t.Errorf("path %q", got)
	}
	want := []Variable{{Name: "CLI_HOME", Value: "/x"}, {Name: "URL", Value: "db://dev:pw@localhost"}}
	if got := r.Variables("pw"); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("variables %v", got)
	}
	if got := r.Services[0].ContainerEnv("pw"); len(got) != 1 || got[0] != "P=pw" {
		t.Errorf("container env %v", got)
	}
	if got := r.Selection(); len(got) != 1 || got[0] != (Selection{Name: "db", Version: "1", Memory: "128Mi"}) {
		t.Errorf("selection %v", got)
	}

	dropped, err := c.Resolve([]Selection{{Name: "db", Version: "0"}})
	if err != nil || dropped.Services[0].RequestedVersion != "0" || dropped.Services[0].Chosen.Version != "1" {
		t.Errorf("dropped version: %+v %v", dropped.Services, err)
	}

	for _, tc := range []struct {
		selection []Selection
		want      error
	}{
		{[]Selection{{Name: "nothing"}}, ErrUnknown},
		{[]Selection{{Name: "db"}, {Name: "db"}}, ErrTwice},
		{[]Selection{{Name: "db"}, {Name: "same-port"}}, ErrPort},
		{[]Selection{{Name: "db"}, {Name: "queue"}}, ErrVariable},
		{[]Selection{{Name: "db", Memory: "1Mi"}}, ErrMemory},
		{[]Selection{{Name: "db", Memory: "much"}}, ErrMemory},
		{[]Selection{{Name: "db", Memory: "9000000T"}}, ErrMemory},
		{[]Selection{{Name: "cli", Memory: "1Gi"}}, ErrMemory},
	} {
		if _, err := c.Resolve(tc.selection); !errors.Is(err, tc.want) {
			t.Errorf("%v: %v, want %v", tc.selection, err, tc.want)
		}
	}
}

func TestGuide(t *testing.T) {
	t.Parallel()
	c := catalogue(t)
	if got := (Resolved{}).Guide("pw", nil); got != "" {
		t.Errorf("guide without software %q", got)
	}
	r, err := c.Resolve([]Selection{{Name: "db"}})
	if err != nil {
		t.Fatal(err)
	}
	guide := r.Guide("pw", nil)
	for _, want := range []string{DockerSentence, ComposeSentence, "## db 1 on localhost:1000", "URL=db://dev:pw@localhost", "Commands: c", RestartSentence} {
		if !strings.Contains(guide, want) {
			t.Errorf("guide misses %q:\n%s", want, guide)
		}
	}
	stopped := r.Guide("pw", []Problem{{Name: "db", Reason: "it ran out of memory"}})
	if !strings.Contains(stopped, "## db 1: not running\nit ran out of memory") || strings.Contains(stopped, "URL=db") {
		t.Errorf("guide of a stopped service:\n%s", stopped)
	}
	restarted := r.Guide("pw", []Problem{{Name: "db", Reason: "it ran out of memory", Restarted: true}})
	if !strings.Contains(restarted, "started again: it ran out of memory") || !strings.Contains(restarted, "URL=db") {
		t.Errorf("guide of a restarted service:\n%s", restarted)
	}
}

func TestExtend(t *testing.T) {
	t.Parallel()
	c := catalogue(t)
	own, ok := c.Entry("db")
	if !ok {
		t.Fatal("no db")
	}
	own.Name, own.Port, own.Variables, own.Uses = CustomPrefix+"own", 3000, nil, nil
	extended, err := c.Extend(own)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := extended.Resolve([]Selection{{Name: "custom/own"}}); err != nil {
		t.Error(err)
	}
	if _, ok := c.Entry("custom/own"); ok {
		t.Error("Extend changed the catalogue it extends")
	}
	own.Name = "own"
	if _, err := c.Extend(own); !errors.Is(err, ErrInvalid) {
		t.Error("a team's service without the prefix", err)
	}
}
