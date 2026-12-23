package suggest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

func analyze(files map[string]string) Result {
	var list []File
	for name, content := range files {
		list = append(list, File{Path: name, Data: []byte(content)})
	}
	return Analyze(Input{Files: list, Catalog: software.Default(), ImageName: func(key string) string { return "img-" + key }})
}

// picks are the suggested software as "name@version", sorted.
func picks(r Result) string {
	out := make([]string, len(r.Software))
	for i, c := range r.Software {
		out[i] = c.Name + "@" + c.Version
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func said(r Result) string {
	var b strings.Builder
	for _, n := range slices.Concat(r.Hints, r.Missing) {
		b.WriteString(n.Name + " " + n.Text + " " + n.File + "\n")
	}
	return b.String()
}

func TestRules(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		files          map[string]string
		image, size    string
		software, said string
	}{
		"compose": {
			files: map[string]string{"compose.yaml": `
x-base: &base
  image: mysql:8.4.1
services:
  db: {image: "docker.io/library/postgres:18-alpine"}
  cache: {image: "valkey/valkey:8"}
  files: {image: minio/minio}
  mail: {image: mailhog/mailhog}
  search: {image: "docker.elastic.co/elasticsearch/elasticsearch:8.1.0"}
  zk: {image: zookeeper}
  queue: {image: "${QUEUE:-rabbitmq:4-management}"}
  old: {<<: *base}
  web: {build: ., image: acme/web}
  other: {image: "acme/ledger:3"}
`},
			image: "img-base", size: "medium",
			software: "mailpit@1.35 mysql@8.4 opensearch@3 postgresql@18 rabbitmq@4 redis@8 s3@4",
			said:     "acme/ledger:3 Service other has no match",
		},
		"an older major": {
			files: map[string]string{"docker-compose.yml": "services: {db: {image: 'postgres:15'}, geo: {image: postgis/postgis}}"},
			image: "img-base", size: "medium", software: "postgresql@18", said: "asks for PostgreSQL 15. The catalogue has 18",
		},
		"node": {
			files: map[string]string{
				"package.json": `{"engines":{"node":"^22.1"},"packageManager":"pnpm@10","dependencies":{"pg":"8","ioredis":"5"},
					"devDependencies":{"@playwright/test":"^1.60.0","testcontainers":"1"}}`,
				"playwright.config.ts": `projects: [{use: devices['Desktop Chrome']}]`,
			},
			image: "img-node", size: "large", software: "chromium@156 node@22 postgresql@18 redis@8", said: "Testcontainers",
		},
		"node that fits the image": {
			files: map[string]string{"package.json": `{"engines":{"node":">=20 <25"}}`},
			image: "img-node", size: "medium", software: "",
		},
		"nvmrc": {
			files: map[string]string{"package.json": `{}`, ".nvmrc": "v22.3.0\n"},
			image: "img-node", size: "medium", software: "node@22",
		},
		"other browsers": {
			files: map[string]string{
				"package.json":         `{"devDependencies":{"@playwright/test":"1.65.2"}}`,
				"playwright.config.js": `devices["Desktop Firefox"], devices["Desktop Safari"]`,
			},
			image: "img-node", size: "large", software: "firefox@1.65 webkit@1.65",
		},
		"monorepo": {
			files: map[string]string{
				"package.json": `{"workspaces":["apps/*"]}`, "apps/api/package.json": `{"dependencies":{"mongoose":"8"}}`,
				"node_modules/x/package.json": `{"dependencies":{"pg":"8"}}`,
			},
			image: "img-node", size: "large", software: "mongodb@8",
		},
		"go with a frontend": {
			files: map[string]string{"go.mod": "module x\n\ngo 1.26\n\nrequire (\n\tgithub.com/jackc/pgx/v5 v5.1.0\n)\n", "package.json": "{}"},
			image: "img-go", size: "medium", software: "node@24 postgresql@18",
		},
		"python that the image fits": {
			files: map[string]string{"pyproject.toml": "[project]\nrequires-python = \">=3.11\"\ndependencies = [\"psycopg[binary]>=3\", \"redis\"]\n"},
			image: "img-python", size: "medium", software: "postgresql@18 redis@8",
		},
		"python 3.12": {
			files: map[string]string{"pyproject.toml": "requires-python = \">=3.10,<3.13\"\n"},
			image: "img-python", size: "medium", software: "python@3.12",
		},
		"maven": {
			files: map[string]string{"pom.xml": "<properties><java.version>23</java.version></properties><artifactId>postgresql</artifactId>"},
			image: "img-base", size: "large", software: "java@25 postgresql@18",
		},
		"gradle": {
			files: map[string]string{"build.gradle.kts": "java { toolchain { languageVersion = JavaLanguageVersion.of(17) } }"},
			image: "img-base", size: "large", software: "java@21",
		},
		"rust, dotnet, php, ruby": {
			files: map[string]string{
				"rust-toolchain.toml": "[toolchain]\nchannel = \"1.80\"", "global.json": `{"sdk":{"version":"8.0.100"}}`,
				"composer.json": `{"require":{"php":"^8.2","ext-pdo_pgsql":"*"}}`, "Gemfile": "gem 'rails'\ngem \"pg\"\n",
			},
			image: "img-base", size: "large", software: "dotnet@10 php@8.5 postgresql@18 ruby@3.4 rust@1.100",
			said: "asks for .NET 8. The catalogue has 10",
		},
		"devcontainer": {
			files: map[string]string{".devcontainer/devcontainer.json": `{
				// comment
				"image": "mcr.microsoft.com/devcontainers/python:3",
				"features": {"ghcr.io/devcontainers/features/node:1": {"version": "22"},},
				"hostRequirements": {"cpus": 6, "memory": "12gb"},
			}`},
			image: "img-node", size: "x-large", software: "node@22",
		},
		"nothing": {files: map[string]string{"README.md": "x"}, image: "img-base", size: "medium", said: "None of the files"},
	} {
		got := analyze(tc.files)
		if got.SandboxImage.Name != tc.image || got.Size.Name != tc.size || picks(got) != tc.software || !strings.Contains(said(got), tc.said) {
			t.Errorf("%s: image %s size %s software %q\n%s", name, got.SandboxImage.Name, got.Size.Name, picks(got), said(got))
		}
		for _, c := range got.Software {
			if c.Reason == "" || c.File == "" {
				t.Errorf("%s: %s has no reason or file", name, c.Name)
			}
		}
	}
}

func TestTemplateAndTurnedOff(t *testing.T) {
	t.Parallel()
	got := analyze(map[string]string{"go.mod": "module x", "compose.yaml": "services: {a: {image: postgres}, b: {image: redis}}"})
	if got.Template == nil || got.Template.Name != "go-service" {
		t.Errorf("template %+v", got.Template)
	}
	off := Analyze(Input{
		Files:   []File{{Path: "compose.yaml", Data: []byte("services: {a: {image: redis}}")}},
		Catalog: software.Default(), Disabled: []string{"redis"}, ImageName: func(k string) string { return k },
	})
	if len(off.Software) != 0 || !strings.Contains(said(off), "turned it off") {
		t.Errorf("%+v", off)
	}
}

func TestTeamServiceStandsForItsImage(t *testing.T) {
	t.Parallel()
	catalog, err := software.Default().Extend(software.Entry{
		Name: "custom/ledger", Label: "ledger", Group: software.CustomGroup, Description: "d", Usage: "u", Default: "1",
		Versions: []software.Version{{Version: "1", Tag: "ghcr.io/acme/ledger:3", Digest: "sha256:" + strings.Repeat("a", 64)}},
		Port:     9000, User: "1000:1000", Memory: "256Mi", StartSeconds: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := Analyze(Input{
		Files:   []File{{Path: "compose.yaml", Data: []byte("services: {l: {image: 'ghcr.io/acme/ledger:4'}}")}},
		Catalog: catalog, ImageName: func(k string) string { return k },
	})
	if picks(got) != "custom/ledger@1" {
		t.Errorf("%q", picks(got))
	}
}

// Hostile files end quickly, repeat nothing unclean and suggest nothing.
func TestHostileFiles(t *testing.T) {
	t.Parallel()
	bomb := "a: &a [x,x,x,x,x,x,x,x,x]\n"
	for i := 'b'; i <= 'z'; i++ {
		bomb += fmt.Sprintf("%c: &%c [*%c,*%c,*%c,*%c,*%c,*%c,*%c,*%c,*%c]\n", i, i, i-1, i-1, i-1, i-1, i-1, i-1, i-1, i-1, i-1)
	}
	for name, files := range map[string]map[string]string{
		"alias bomb":       {"compose.yaml": bomb + "services: *z\n"},
		"merge loop":       {"compose.yaml": "services:\n  a: &a\n    <<: *a\n"},
		"deep yaml":        {"compose.yaml": "services: " + strings.Repeat("[", 100000)},
		"deep json":        {"package.json": strings.Repeat(`{"a":`, 40000)},
		"huge numbers":     {".devcontainer.json": `{"hostRequirements":{"cpus":1e999,"memory":"999999999999999999999tb"}}`},
		"control names":    {"compose.yaml": "services: {\"a\\u0000\\u001b[31m\\u202e\": {image: \"x\\u0007\\u202e/y\"}}"},
		"binary":           {"package.json": "\x00\x01\x02", "go.mod": "\xff\xff\xfe"},
		"too large":        {"package.json": `{"dependencies":{"pg":"1"}}` + strings.Repeat(" ", MaxFileBytes)},
		"wrong types":      {"package.json": `{"engines":5,"dependencies":["pg"],"packageManager":{}}`},
		"unclosed comment": {".devcontainer.json": `{/*`},
		"open string":      {".devcontainer.json": `{"a":"\`},
		"long range":       {"package.json": `{"engines":{"node":"` + strings.Repeat(">=1 ", 50000) + `"}}`},
	} {
		start := time.Now()
		got := analyze(files)
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s: took %s", name, took)
		}
		if len(got.Software) != 0 {
			t.Errorf("%s: %q", name, picks(got))
		}
		for _, r := range said(got) {
			if r < ' ' && r != '\n' || r == '\u202e' {
				t.Errorf("%s: a control character is repeated: %q", name, said(got))
				break
			}
		}
	}
}

func TestUTF16AndBounds(t *testing.T) {
	t.Parallel()
	wide := []byte{0xFF, 0xFE}
	for _, r := range `{"dependencies":{"pg":"1"}}` {
		wide = append(wide, byte(r), 0)
	}
	got := Analyze(Input{Files: []File{{Path: "package.json", Data: wide}}, Catalog: software.Default(), ImageName: func(k string) string { return k }})
	if picks(got) != "postgresql@18" {
		t.Errorf("utf-16: %q", picks(got))
	}
	var many []File
	for i := range 100 {
		many = append(many, File{Path: fmt.Sprintf("p%d/package.json", i), Data: []byte("{}")})
	}
	if got = Analyze(Input{Files: many, Catalog: software.Default(), ImageName: func(k string) string { return k }}); len(got.Files) != MaxFiles {
		t.Errorf("read %d files", len(got.Files))
	}
}
