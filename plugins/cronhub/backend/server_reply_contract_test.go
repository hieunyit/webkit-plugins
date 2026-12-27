package backend_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend"
	"github.com/hieunyit/webkit/go/module"
	"gopkg.in/yaml.v3"
)

// The mirror of the runner's reply_contract_linux_test.go: that one requires the runner's structs to declare every
// property the hand-written OpenAPI gives a reply; this one requires the server to send exactly those properties.
// The cancel_requested miss (added to the server's check reply without the runner) is the failure this pair stops from
// both ends.
//
// The server builds every machine reply as a map[string]any with keys added conditionally (capability gated), not as
// a named struct, so there is no struct type to reflect over. Instead the test reads the backend's own source with
// go/parser and collects, per reply, the string keys of the map literals (selected by a marker key) and of the
// `name["key"] = ...` assignments to the listed variables in the named builder functions. The union is every key those
// builders can send, which is what the OpenAPI schema lists (optional members included).
//
// What is caught: any key, written as a string literal, that a listed builder puts into a map literal selected by a
// source marker, or assigns to a listed variable (idents); and any other map literal in a listed builder function: it
// must be selected by some source or be counted in nonReplyLiterals (exact count per function and shape, so an extra
// literal of an allowlisted shape, or a stale entry, fails). A new return path in a listed function therefore cannot
// slip through.
//
// Limits: a key added in a helper function that is not listed, by assignment to a variable that is not in idents (for
// instance one more map assigned into a reply, or a key written into a selected literal's variable that idents does
// not name), or computed instead of a string literal, is not seen. Values and types are not checked.

type serverSource struct {
	file string
	fn   string // function or method name that builds (part of) the reply
	// marker selects the map literals of fn that hold this key ("" selects none); every key of a selected literal counts.
	marker string
	// idents are the variables of fn whose `name["key"] = ...` assignments add keys.
	idents []string
}

type serverReply struct {
	name    string
	schema  string
	item    string // property whose array items are the schema (the batch envelope's attempts); empty: the schema itself
	sources []serverSource
}

// nonReplyLiterals are the map literals of the builder functions that are not part of a reply: audit notes and an
// empty default. Keyed by file, function and the sorted keys joined by a comma; the value is how many such literals the function has.
var nonReplyLiterals = map[string]int{
	"control_local.go localReport catalog_root,run_as": 1, // audit note extra
	"control_local.go localReport ":                    1, // audit note extra, filled later
	"scripts_runtime.go fields ":                       1, // empty default of arguments
}

var scriptFields = serverSource{file: "scripts_runtime.go", fn: "fields", marker: "task_kind", idents: []string{"out"}}

func serverReplies() []serverReply {
	check := []serverSource{{file: "control_machine.go", fn: "machineAttempt", marker: "canceled", idents: []string{"reply"}}}
	return []serverReply{
		{name: "claim", schema: "Claim", sources: []serverSource{
			{file: "control_machine.go", fn: "claimAttempt", marker: "protocol_version", idents: []string{"reply"}},
			{file: "control_machine.go", fn: "addCeiling", idents: []string{"reply"}},
			scriptFields,
		}},
		{name: "script reference", schema: "ScriptRef", sources: []serverSource{{file: "scripts_runtime.go", fn: "fields", marker: "version_id"}}},
		{name: "start and check", schema: "Lease", sources: check},
		{name: "renew", schema: "LeaseRenewal", sources: []serverSource{{file: "control_machine.go", fn: "machineAttempt", marker: "renewal_no"}}},
		{name: "batched check envelope", schema: "AttemptsCheckReply", sources: []serverSource{{file: "control_machine.go", fn: "checkAttempts", marker: "attempts"}}},
		{name: "batched check item", schema: "AttemptsCheckReply", item: "attempts", sources: append([]serverSource{
			{file: "control_machine.go", fn: "checkAttempts", marker: "code", idents: []string{"item"}},
		}, check...)},
		{name: "script fetch", schema: "ScriptFetch", sources: []serverSource{{file: "scripts_fetch.go", fn: "fetchScript", marker: "script_version_id"}}},
		{name: "local sync", schema: "LocalSyncReply", sources: []serverSource{{file: "control_local.go", fn: "localSync", marker: "server_time"}}},
		{name: "local grant", schema: "LocalGrant", sources: []serverSource{
			{file: "control_local.go", fn: "localGrant", marker: "state", idents: []string{"g"}},
			{file: "control_local.go", fn: "localSync", marker: "state"}, // the stop grant of a held job the center does not know
			scriptFields,
		}},
		{name: "local report", schema: "LocalReportReply", sources: []serverSource{{file: "control_local.go", fn: "localReport", marker: "status"}}},
	}
}

type openAPIDoc struct {
	Components struct {
		Schemas map[string]openAPISchema `yaml:"schemas"`
	} `yaml:"components"`
}

type openAPISchema struct {
	Ref        string                   `yaml:"$ref"`
	Properties map[string]openAPISchema `yaml:"properties"`
	Items      *openAPISchema           `yaml:"items"`
}

// properties returns the property names of s, resolved through a component $ref and an array items.
func (d openAPIDoc) properties(t *testing.T, s openAPISchema) []string {
	t.Helper()
	if s.Items != nil {
		return d.properties(t, *s.Items)
	}
	if s.Ref != "" {
		name := strings.TrimPrefix(s.Ref, "#/components/schemas/")
		resolved, ok := d.Components.Schemas[name]
		if !ok {
			t.Fatalf("OpenAPI has no schema %s", name)
		}
		return d.properties(t, resolved)
	}
	var names []string
	for name := range s.Properties {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// sourceKeys collects the reply keys one source adds, from the Go source of the backend package.
func sourceKeys(t *testing.T, src serverSource) map[string]bool {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), src.file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var body *ast.BlockStmt
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Name.Name == src.fn {
			body = f.Body
		}
	}
	if body == nil {
		t.Fatalf("%s has no function %s (the contract test must follow a rename)", src.file, src.fn)
	}
	keys := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			lit := map[string]bool{}
			for _, e := range x.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if k, ok := stringLit(kv.Key); ok {
						lit[k] = true
					}
				}
			}
			if src.marker != "" && lit[src.marker] {
				for k := range lit {
					keys[k] = true
				}
			}
		case *ast.AssignStmt:
			for _, l := range x.Lhs {
				ix, ok := l.(*ast.IndexExpr)
				if !ok {
					continue
				}
				id, ok := ix.X.(*ast.Ident)
				if !ok || !slices.Contains(src.idents, id.Name) {
					continue
				}
				if k, ok := stringLit(ix.Index); ok {
					keys[k] = true
				}
			}
		}
		return true
	})
	return keys
}

// mapLiterals lists the key sets of every map[string]any literal in the named function.
func mapLiterals(t *testing.T, file, fn string) []map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]bool
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != fn {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CompositeLit); ok {
				if _, isMap := c.Type.(*ast.MapType); isMap {
					lit := map[string]bool{}
					for _, e := range c.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok {
							if k, ok := stringLit(kv.Key); ok {
								lit[k] = true
							}
						}
					}
					out = append(out, lit)
				}
			}
			return true
		})
	}
	return out
}

func stringLit(e ast.Expr) (string, bool) {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(b.Value)
	return s, err == nil
}

func TestServerRepliesMatchOpenAPIContract(t *testing.T) {
	var doc openAPIDoc
	if err := yaml.Unmarshal(backend.New().(module.OpenAPIProvider).OpenAPI(), &doc); err != nil {
		t.Fatal(err)
	}
	for _, c := range serverReplies() {
		t.Run(c.name, func(t *testing.T) {
			sent := map[string]string{} // key to the source that adds it
			for _, src := range c.sources {
				got := sourceKeys(t, src)
				if len(got) == 0 {
					t.Fatalf("%s %s yields no keys (the test would pass vacuously)", src.file, src.fn)
				}
				for k := range got {
					if _, seen := sent[k]; !seen {
						sent[k] = src.file + " " + src.fn
					}
				}
			}
			root, ok := doc.Components.Schemas[c.schema]
			if !ok {
				t.Fatalf("OpenAPI has no schema %s", c.schema)
			}
			if c.item != "" {
				root = root.Properties[c.item]
			}
			props := doc.properties(t, root)
			if len(props) == 0 {
				t.Fatalf("schema %s lists no properties (the test would pass vacuously)", c.schema)
			}
			declared := map[string]bool{}
			for _, p := range props {
				declared[p] = true
				if _, ok := sent[p]; !ok {
					t.Errorf("%s: OpenAPI %s lists %q but no server builder sends it", c.name, c.schema, p)
				}
			}
			for k, from := range sent {
				if !declared[k] {
					t.Errorf("%s: the server (%s) may send %q, which OpenAPI %s does not list (a runner decodes strictly and would refuse the reply)", c.name, from, k, c.schema)
				}
			}
		})
	}
}

// Every map literal of a builder function is either selected by a source of some reply or a known non-reply literal.
func TestServerReplyBuildersHaveNoUnaccountedLiteralsContract(t *testing.T) {
	markers := map[[2]string][]string{}
	for _, c := range serverReplies() {
		for _, src := range c.sources {
			k := [2]string{src.file, src.fn}
			markers[k] = append(markers[k], src.marker)
		}
	}
	seen := map[string]int{}
	for k, ms := range markers {
		for _, lit := range mapLiterals(t, k[0], k[1]) {
			selected := false
			var names []string
			for n := range lit {
				names = append(names, n)
				if slices.Contains(ms, n) {
					selected = true
				}
			}
			sort.Strings(names)
			id := k[0] + " " + k[1] + " " + strings.Join(names, ",")
			if selected {
				continue
			}
			seen[id]++
			if seen[id] > nonReplyLiterals[id] {
				t.Errorf("%s: a map literal {%s} is neither a reply source of the contract nor counted in nonReplyLiterals (%d allowed); add it to serverReplies or the allowlist", k[1], strings.Join(names, ","), nonReplyLiterals[id])
			}
		}
	}
	for id, n := range nonReplyLiterals {
		if seen[id] != n {
			t.Errorf("nonReplyLiterals[%q] = %d but the source has %d such literals (stale or extra entry)", id, n, seen[id])
		}
	}
}

// The extractor reads real source; this proves the reading on a known file: it must see both a literal key and a
// conditional assignment of the check reply.
func TestServerReplyKeyExtractorContract(t *testing.T) {
	got := sourceKeys(t, serverSource{file: "control_machine.go", fn: "machineAttempt", marker: "canceled", idents: []string{"reply"}})
	for _, k := range []string{"canceled", "expires_at", "cancel_requested"} {
		if !got[k] {
			t.Errorf("extractor missed %q: %v", k, got)
		}
	}
}
