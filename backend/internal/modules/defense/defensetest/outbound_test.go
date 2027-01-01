package defensetest_test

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

// What can leave the process, and the only file that may use each one.
var (
	programs = []string{"os/exec", "syscall", "plugin", "net/smtp", "net/rpc"}
	callers  = []string{"Get", "Head", "Post", "PostForm", "Client", "DefaultClient", "Transport", "DefaultTransport", "NewRequest", "NewRequestWithContext", "RoundTripper"}
	dialers  = []string{"Dial", "DialTimeout", "Dialer", "Resolver", "DefaultResolver", "Listen", "ListenPacket", "ListenConfig"}
)

const (
	advisorFile = "internal/modules/defense/adapters/advisor/client.go"
	localFile   = "internal/modules/defense/adapters/local/local.go"
)

// B-BR-DEF-16: no scan, no probe and no request to an address that attacked, and
// no change of a firewall. The defence starts no program, asks only the
// configured providers of the AI and opens only its local socket. This reads the
// whole module and the three programs that start it.
func TestTheDefenceReachesNobody(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	files := []string{"cmd/api/defense.go", "cmd/worker/defense.go", "cmd/ops/defense.go"}
	if err := filepath.WalkDir(filepath.Join(root, "internal/modules/defense"), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			name, _ := filepath.Rel(root, path)
			files = append(files, filepath.ToSlash(name))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{advisorFile, localFile} {
		if !slices.Contains(files, file) {
			t.Fatal("moved, so this test reads nothing of it:", file)
		}
	}
	for _, name := range files {
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, filepath.Join(root, filepath.FromSlash(name)), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, used := range file.Imports {
			path, _ := strconv.Unquote(used.Path.Value)
			if slices.Contains(programs, path) || strings.HasPrefix(path, "golang.org/x/net") || strings.HasPrefix(path, "golang.org/x/sys") {
				t.Errorf("%s uses %s", name, path)
			}
			if used.Name != nil && (path == "net" || path == "net/http") {
				t.Errorf("%s gives another name to %s, which hides it from this test", name, path)
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && name == localFile {
				if method, ok := call.Fun.(*ast.SelectorExpr); ok && slices.Contains([]string{"Dial", "DialTimeout", "DialContext", "Listen"}, method.Sel.Name) && !takesUnix(call) {
					t.Errorf("%s: a connection that is not the local socket", set.Position(call.Pos()))
				}
			}
			if call, ok := n.(*ast.CallExpr); ok && name == advisorFile {
				if method, ok := call.Fun.(*ast.SelectorExpr); ok && method.Sel.Name == "NewRequestWithContext" && !asksTheProvider(call) {
					t.Errorf("%s: a request to another address than the one configured", set.Position(call.Pos()))
				}
			}
			used, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := used.X.(*ast.Ident)
			if !ok {
				return true
			}
			if pkg.Name == "http" && slices.Contains(callers, used.Sel.Name) && name != advisorFile {
				t.Errorf("%s: http.%s", set.Position(n.Pos()), used.Sel.Name)
			}
			if pkg.Name == "net" && (slices.Contains(dialers, used.Sel.Name) || strings.HasPrefix(used.Sel.Name, "Lookup")) && name != localFile {
				t.Errorf("%s: net.%s", set.Position(n.Pos()), used.Sel.Name)
			}
			return true
		})
	}
}

func takesUnix(call *ast.CallExpr) bool {
	return slices.ContainsFunc(call.Args, func(arg ast.Expr) bool {
		word, ok := arg.(*ast.BasicLit)
		return ok && word.Value == `"unix"`
	})
}

// The address is the field of the provider, which comes from the configuration.
func asksTheProvider(call *ast.CallExpr) bool {
	if len(call.Args) != 4 {
		return false
	}
	address, ok := call.Args[2].(*ast.SelectorExpr)
	if !ok || address.Sel.Name != "URL" {
		return false
	}
	provider, ok := address.X.(*ast.SelectorExpr)
	return ok && provider.Sel.Name == "p"
}
