package architecture

import (
	"go/ast"
	"go/token"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Why a tool does not offer a query parameter that its route reads.
const (
	callersTenant    = "a caller works in the tenant of their token"
	startedByIgnores = "the route shares its parser with the list of callers, and always answers the people with the highest cost"
)

// queryWithoutTool names the parameters that no tool sends, as "route?parameter". A parameter alone stands for every route.
var queryWithoutTool = map[string]string{
	"tenant_id":                                      callersTenant,
	"GET /api/v1/agent-types?ids":                    "agents.get reads one agent",
	"GET /api/v1/agent-types?include":                "agents.effective_access reads it for one agent",
	"GET /api/v1/identity/users?ids":                 "identity.users.get reads one person",
	"GET /api/v1/policy/vocabulary?resource_type":    "the tool searches the whole list with q",
	"GET /api/v1/trigger-deliveries?received_before": "the API refuses it and names cursor",
	"GET /v1/analytics/started-by?limit":             startedByIgnores,
	"GET /v1/analytics/started-by?order":             startedByIgnores,
	"GET /v1/analytics/started-by?page":              startedByIgnores,
	"GET /v1/analytics/started-by?sort_by":           startedByIgnores,
	"GET /v1/marketplaces/skills?keys":               "catalogs.skills.get reads one skill",
	"GET /v1/models?capability":                      "the tool searches the whole list with q",
}

// A tool that cannot send a parameter hides a filter, an order or a page of its API.
func TestToolsSendEveryQueryParameter(t *testing.T) {
	routes := apiRoutes(t)
	sent := map[string]map[string]bool{}
	for _, request := range toolRequests(t) {
		route := matchRoute(routes, request.line())
		if sent[route] == nil {
			sent[route] = map[string]bool{}
		}
		for _, name := range request.query {
			sent[route][name] = true
		}
	}
	used := map[string]bool{}
	for route, names := range queryParameters(t) {
		for _, name := range names {
			reason := route + "?" + name
			if queryWithoutTool[reason] == "" {
				reason = name
			}
			_, excused := queryWithoutTool[reason]
			switch {
			case sent[route][name]:
			case excused:
				used[reason] = true
			case sent[route] != nil:
				t.Errorf("no MCP tool sends %s of %s. Add it to the tool, or a reason to queryWithoutTool", name, route)
			}
		}
	}
	for reason := range queryWithoutTool {
		if !used[reason] {
			t.Errorf("queryWithoutTool names %s, which no route reads or which a tool sends", reason)
		}
	}
}

// queryParameters reads the query parameters of each route from the source: from the handler, and from every declaration
// of its package that it names and that sees a request or a query. It fails for a parameter it finds no route for.
func queryParameters(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, dir := range slices.Sorted(maps.Keys(routedPackages)) {
		if strings.HasSuffix(dir, ".go") {
			continue
		}
		decls, handlers := readers{}, map[string][]mention{}
		for name, file := range sources(t, dir) {
			prefix := routePrefix(dir, name)
			registers := map[ast.Decl]bool{}
			for _, decl := range file.Decls {
				ast.Inspect(decl, func(n ast.Node) bool {
					if route, call := registration(n, prefix); call != nil {
						registers[decl] = true
						for _, arg := range call.Args[1:] {
							handlers[route] = append(handlers[route], mentions(arg, receiver(decl))...)
						}
					}
					return true
				})
			}
			for _, decl := range file.Decls {
				if reader := readerOf(decl); reader != nil && !registers[decl] {
					for _, name := range reader.declares {
						decls[name] = append(decls[name], reader)
					}
				}
			}
		}
		reached := map[*requestReader]bool{}
		for route, start := range handlers {
			found, seen := map[string]bool{}, map[*requestReader]bool{}
			for queue := start; len(queue) > 0; queue = queue[1:] {
				for _, reader := range decls.named(queue[0]) {
					if seen[reader] {
						continue
					}
					seen[reader], reached[reader] = true, true
					for _, name := range reader.reads(decls) {
						found[name] = true
					}
					queue = append(queue, mentions(reader.decl, receiver(reader.decl))...)
				}
			}
			if managed(route) {
				out[route] = slices.Sorted(maps.Keys(found))
			}
		}
		for name, readers := range decls {
			for _, reader := range readers {
				if !reached[reader] && len(reader.reads(decls)) > 0 {
					t.Errorf("%s of %s reads the query parameters %v, and this test does not see for which route", name, dir, reader.reads(decls))
				}
				if reader.unnamed {
					t.Errorf("%s of %s reads a query parameter whose name this test cannot see", name, dir)
				}
			}
		}
	}
	return out
}

// requestReader is a function or a variable that sees a request or its query.
type requestReader struct {
	decl     ast.Decl
	declares []string
	literals []string
	// byArgument are the positions of the parameters that a function takes the name of a query parameter in.
	byArgument []int
	unnamed    bool
}

func readerOf(decl ast.Decl) *requestReader {
	r := &requestReader{decl: decl}
	params := map[string]int{}
	switch d := decl.(type) {
	case *ast.FuncDecl:
		r.declares = []string{d.Name.Name}
		for _, field := range d.Type.Params.List {
			for _, name := range field.Names {
				params[name.Name] = len(params)
			}
		}
	case *ast.GenDecl:
		for _, spec := range d.Specs {
			if v, ok := spec.(*ast.ValueSpec); ok {
				for _, name := range v.Names {
					r.declares = append(r.declares, name.Name)
				}
			}
		}
	}
	queries, sees := map[string]bool{}, false
	ast.Inspect(decl, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Field:
			if kind := typeName(x.Type); kind == "url.Values" || kind == "http.Request" {
				sees = true
				for _, name := range x.Names {
					queries[name.Name] = queries[name.Name] || kind == "url.Values"
				}
			}
		case *ast.AssignStmt:
			for i, value := range x.Rhs {
				if name, ok := x.Lhs[min(i, len(x.Lhs)-1)].(*ast.Ident); ok && isQueryCall(value) {
					queries[name.Name] = true
				}
			}
		}
		return true
	})
	if !sees || len(r.declares) == 0 {
		return nil
	}
	isQuery := func(e ast.Expr) bool {
		name, ok := e.(*ast.Ident)
		return isQueryCall(e) || ok && queries[name.Name]
	}
	read := func(key ast.Expr) {
		if text, ok := stringOf(key); ok {
			r.literals = append(r.literals, text)
			return
		}
		if name, ok := key.(*ast.Ident); ok {
			if i, ok := params[name.Name]; ok {
				r.byArgument = append(r.byArgument, i)
				return
			}
		}
		// The names stand in a table that the function walks.
		table := tableNames(decl)
		r.literals = append(r.literals, table...)
		r.unnamed = r.unnamed || len(table) == 0
	}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if fn, ok := x.Fun.(*ast.SelectorExpr); ok && (fn.Sel.Name == "Get" || fn.Sel.Name == "Has") && len(x.Args) == 1 && isQuery(fn.X) {
				read(x.Args[0])
			}
		case *ast.IndexExpr:
			if isQuery(x.X) {
				read(x.Index)
			}
		}
		return true
	})
	return r
}

// reads are the parameters that the declaration names, itself or to a function that takes the name.
func (r *requestReader) reads(decls readers) []string {
	out := slices.Clone(r.literals)
	ast.Inspect(r.decl, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		for _, name := range mentions(call.Fun, receiver(r.decl)) {
			for _, callee := range decls.named(name) {
				for _, i := range callee.byArgument {
					if i < len(call.Args) {
						if text, ok := stringOf(call.Args[i]); ok {
							out = append(out, text)
						}
					}
				}
			}
		}
		return true
	})
	slices.Sort(out)
	return slices.Compact(out)
}

var parameterName = regexp.MustCompile(`^[a-z][a-z_]*$`)

// tableNames are the names in the tables that a declaration walks.
func tableNames(decl ast.Decl) []string {
	var out []string
	ast.Inspect(decl, func(n ast.Node) bool {
		walk, ok := n.(*ast.RangeStmt)
		if !ok {
			return true
		}
		ast.Inspect(walk.X, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				if text, ok := stringOf(e); ok && parameterName.MatchString(text) {
					out = append(out, text)
				}
			}
			return true
		})
		return true
	})
	return out
}

// mention is a name in the source, with the type whose method holds it.
type mention struct{ name, receiver string }

// mentions are the identifiers in a node.
func mentions(n ast.Node, receiver string) []mention {
	var out []mention
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			out = append(out, mention{id.Name, receiver})
		}
		return true
	})
	return out
}

// readers are the declarations of a package by name. Methods of two types can share one.
type readers map[string][]*requestReader

// named are the declarations that a mention can mean: those of its own type first.
func (r readers) named(m mention) []*requestReader {
	var own []*requestReader
	for _, reader := range r[m.name] {
		if m.receiver != "" && receiver(reader.decl) == m.receiver {
			own = append(own, reader)
		}
	}
	if own != nil {
		return own
	}
	return r[m.name]
}

// receiver is the type a method belongs to, or nothing.
func receiver(decl ast.Decl) string {
	fn, ok := decl.(*ast.FuncDecl)
	if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	kind := fn.Recv.List[0].Type
	if star, ok := kind.(*ast.StarExpr); ok {
		kind = star.X
	}
	if id, ok := kind.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func stringOf(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	text, err := strconv.Unquote(lit.Value)
	return text, err == nil
}

func isQueryCall(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) > 0 {
		return false
	}
	fn, ok := call.Fun.(*ast.SelectorExpr)
	return ok && fn.Sel.Name == "Query"
}

// typeName is a type of another package, or a pointer to it, as package.Name.
func typeName(e ast.Expr) string {
	if star, ok := e.(*ast.StarExpr); ok {
		e = star.X
	}
	if sel, ok := e.(*ast.SelectorExpr); ok {
		if pkg, ok := sel.X.(*ast.Ident); ok {
			return pkg.Name + "." + sel.Sel.Name
		}
	}
	return ""
}

func routePrefix(dir, file string) string {
	if own, ok := routedPackages[dir+"/"+filepath.Base(file)]; ok {
		return own
	}
	return routedPackages[dir]
}
