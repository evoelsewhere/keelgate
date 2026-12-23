package config_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every public route of skills-service and keelgate-agents needs an ingress rule, or it answers 404 at the edge.
// The routes are read from the source of their controllers.
func TestIngressRoutesEveryPublicRoute(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "compose", "haproxy", "haproxy.cfg"))
	if err != nil {
		t.Fatal(err)
	}
	route := regexp.MustCompile(`mux\.Handle(?:WithMiddleware)?\("(?:GET|POST|PUT|PATCH|DELETE) (/[^"]*)"`)
	for service, tc := range map[string]struct {
		dir, acl, base string
		public         func(path string) bool
	}{
		"skills-service":  {"skills", "route_skills", "/v1", func(p string) bool { return !strings.HasPrefix(p, "/internal/") && p != "/health" }},
		"keelgate-agents": {"agents", "route_agents", "", func(p string) bool { return strings.HasPrefix(p, "/api/") }},
	} {
		var exact, prefixes []string
		for _, l := range regexp.MustCompile(`(?m)^\s*acl `+tc.acl+` (path|path_beg) (.+?)\r?$`).FindAllStringSubmatch(string(raw), -1) {
			if l[1] == "path" {
				exact = append(exact, strings.Fields(l[2])...)
			} else {
				prefixes = append(prefixes, strings.Fields(l[2])...)
			}
		}
		files, err := filepath.Glob(filepath.Join("..", "..", tc.dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			source, err := os.ReadFile(file) // #nosec G304 -- a source file of this module
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range route.FindAllStringSubmatch(string(source), -1) {
				if !tc.public(m[1]) {
					continue
				}
				found++
				path := tc.base + m[1]
				// A path parameter stands for any segment.
				literal, _, parameter := strings.Cut(path, "{")
				reached := !parameter && slices.Contains(exact, path) ||
					slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(literal, p) })
				if !reached {
					t.Errorf("%s: %s has no %s rule in haproxy.cfg", service, path, tc.acl)
				}
			}
		}
		if found == 0 {
			t.Errorf("%s: no route read from internal/%s", service, tc.dir)
		}
	}
}
