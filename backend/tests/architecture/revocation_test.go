package architecture

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

const middlewarePath = internalPath + "platform/middleware"

// plainAuth lists the chains that authenticate without the list of revoked tokens, by file and number of calls. Each
// one is reached by platform components or agent containers alone, whose tokens are never put on the list.
var plainAuth = map[string]int{
	"cmd/egress-gateway/main.go":                      1, // the CONNECT listener
	"internal/agents/console_resources_controller.go": 1, // the internal read, for config-sync
	"internal/agents/runtime_instances_handlers.go":   1, // the runtime routes, for system callers
	"internal/agents/server.go":                       1, // the /internal/ routes
	"internal/agents/sessionmanager/server.go":        1, // the routes of a runtime, for its system caller
	"internal/egressgw/mint_controller.go":            1, // for system callers
	"internal/platform/declarative/server.go":         1, // the routes of `keelgate apply`
	"internal/skills/bundles_handlers.go":             1, // the /internal/ routes
}

func TestPublicRoutesCheckRevokedTokens(t *testing.T) {
	checkPlainAuth(t, os.DirFS("../.."), []string{"cmd", "internal"}, plainAuth, t.Errorf)
}

// checkPlainAuth reports every file that authenticates without the list of revoked tokens more or less often than
// allowed says.
func checkPlainAuth(t *testing.T, root fs.FS, dirs []string, allowed map[string]int, report func(string, ...any)) {
	t.Helper()
	found := map[string]int{}
	for _, dir := range dirs {
		err := fs.WalkDir(root, dir, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			src, err := fs.ReadFile(root, name)
			if err != nil {
				return err
			}
			calls, err := plainAuthCalls(name, src)
			if calls > 0 {
				found[name] = calls
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, calls := range found {
		if calls > allowed[name] {
			report("%s: a route that a person's token can reach must refuse a revoked one: use mw.AuthMiddlewareWithRevocation. "+
				"A chain that platform components or containers alone call is listed in plainAuth", name)
		}
	}
	for name, calls := range allowed {
		if found[name] < calls {
			report("%s: plainAuth allows %d calls of the plain middleware and %d are there. Correct the list", name, calls, found[name])
		}
	}
}

// plainAuthCalls counts the calls in src that authenticate without the list of revoked tokens: AuthMiddleware, and
// AuthMiddlewareWithRevocation given nil.
func plainAuthCalls(name string, src []byte) (int, error) {
	file, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	alias := ""
	for _, spec := range file.Imports {
		if imp, err := strconv.Unquote(spec.Path.Value); err == nil && imp == middlewarePath {
			alias = "middleware"
			if spec.Name != nil {
				alias = spec.Name.Name
			}
		}
	}
	if alias == "" {
		return 0, nil
	}
	calls := 0
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := selector.X.(*ast.Ident); !ok || pkg.Name != alias {
			return true
		}
		switch selector.Sel.Name {
		case "AuthMiddleware":
			calls++
		case "AuthMiddlewareWithRevocation":
			if len(call.Args) > 1 {
				if list, ok := call.Args[1].(*ast.Ident); ok && list.Name == "nil" {
					calls++
				}
			}
		}
		return true
	})
	return calls, nil
}

func TestPlainAuthDiagnostics(t *testing.T) {
	controller := func(call string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("package agents\nimport mw \"" + middlewarePath + "\"\nfunc chain() { mw." + call + " }\n")}
	}
	for _, tc := range []struct {
		name    string
		call    string
		allowed map[string]int
		want    int
	}{
		{"a public controller with the plain middleware", "AuthMiddleware(v, l)", nil, 1},
		{"a public controller with no list", "AuthMiddlewareWithRevocation(v, nil, l)", nil, 1},
		{"a public controller with the list", "AuthMiddlewareWithRevocation(v, revoked, l)", nil, 0},
		{"a listed chain", "AuthMiddleware(v, l)", map[string]int{"internal/a.go": 1}, 0},
		{"a listed chain that is gone", "AuthMiddlewareWithRevocation(v, revoked, l)", map[string]int{"internal/a.go": 1}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reports := 0
			root := fstest.MapFS{"internal/a.go": controller(tc.call)}
			checkPlainAuth(t, root, []string{"internal"}, tc.allowed, func(string, ...any) { reports++ })
			if reports != tc.want {
				t.Errorf("reports = %d, want %d", reports, tc.want)
			}
		})
	}
}
