// Package defense_test reads the sources of the whole module.
package defense_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The composition of the defence in the two programs belongs to it too.
var composition = []string{"../../../cmd/api/defense.go", "../../../cmd/worker/defense.go"}

// DEF-16: no scan, no probe, no request to an address that attacked, no
// firewall. The module opens a connection in two places only: the advisor asks
// the provider that the operator configured, and the command of the operator
// talks to a socket of the same machine.
func TestDefenceNeverReachesWhoAttacked(t *testing.T) {
	calls := 0
	for _, path := range sources(t) {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]string{}
		for _, spec := range file.Imports {
			name, _ := strconv.Unquote(spec.Path.Value)
			if slices.Contains([]string{"os/exec", "syscall", "unsafe", "net/rpc", "net/smtp", "net/http/httputil", "plugin"}, name) ||
				strings.HasPrefix(name, "golang.org/x/") || strings.Contains(name, "netlink") || strings.Contains(name, "nftables") {
				t.Errorf("%s imports %s", path, name)
			}
			short := name[strings.LastIndexByte(name, '/')+1:]
			if spec.Name != nil {
				short = spec.Name.Name
			}
			names[short] = name
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if ok {
				if method, ok := call.Fun.(*ast.SelectorExpr); ok && opens(method.Sel.Name) {
					calls++
					if where, aimed := target(call, method.Sel.Name); where != filepath.ToSlash(path) || !aimed {
						t.Errorf("%s: %s opens a connection outside the two known places", path, method.Sel.Name)
					}
				}
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if ok && names[pkg.Name] == "net/http" && slices.Contains([]string{"Client", "DefaultClient", "Transport", "DefaultTransport", "Get", "Post", "PostForm", "Head", "NewRequest"}, sel.Sel.Name) &&
				!strings.HasSuffix(filepath.ToSlash(path), "adapters/advisor/client.go") {
				t.Errorf("%s uses http.%s", path, sel.Sel.Name)
			}
			return true
		})
	}
	if calls != 4 {
		t.Errorf("%d connections are opened, the rule was written for 4", calls)
	}
}

func opens(name string) bool {
	return strings.HasPrefix(name, "Dial") || strings.HasPrefix(name, "Lookup") || name == "Listen" || name == "ListenPacket" || name == "NewRequestWithContext"
}

// target tells where a connection may be opened, and whether this one goes to
// the configured provider or to a local socket.
func target(call *ast.CallExpr, name string) (where string, aimed bool) {
	if name == "NewRequestWithContext" {
		url, ok := call.Args[2].(*ast.SelectorExpr)
		if !ok || url.Sel.Name != "URL" {
			return "adapters/advisor/client.go", false
		}
		provider, ok := url.X.(*ast.SelectorExpr)
		return "adapters/advisor/client.go", ok && provider.Sel.Name == "p"
	}
	return "adapters/local/local.go", slices.ContainsFunc(call.Args, func(a ast.Expr) bool {
		network, ok := a.(*ast.BasicLit)
		return ok && network.Value == `"unix"`
	})
}

func sources(t *testing.T) []string {
	t.Helper()
	files := slices.Clone(composition)
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") && !strings.HasPrefix(path, "defensetest") {
			files = append(files, path)
		}
		return err
	})
	if err != nil || len(files) < 15 {
		t.Fatalf("%d sources: %v", len(files), err)
	}
	return files
}
