package http_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/AlexandreZanata/brazil-fuel-prices/backend/"

// productFiles parses the non-test files of one package of this module.
func productFiles(t *testing.T, pkg string) map[string]*ast.File {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("../../../../..", pkg, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]*ast.File{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = file
	}
	if len(files) == 0 {
		t.Fatalf("no Go files in %s", pkg)
	}
	return files
}

func imports(t *testing.T, file *ast.File) []string {
	t.Helper()
	var paths []string
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	return paths
}

// TestPublicOccurrenceReadsCallNoProvider holds B-BR-MEX-16 on the source: what
// answers the public routes of prices, stations and occurrences reaches no code
// that calls out, and the API does not load what fetches or imports their data.
func TestPublicOccurrenceReadsCallNoProvider(t *testing.T) {
	queue := []string{"internal/modules/quality/adapters/http", "internal/modules/official/adapters/http", "internal/modules/directory/adapters/http"}
	outgoing := map[string]*regexp.Regexp{
		"net/http": regexp.MustCompile(`^(Default)?(Client|Transport)$|^(Get|Head|Post|PostForm)$|^NewRequest`),
		"net":      regexp.MustCompile(`^Dial|^Lookup|Resolver$`),
	}
	seen := map[string]bool{}
	for len(queue) > 0 {
		pkg := queue[0]
		queue = queue[1:]
		if seen[pkg] {
			continue
		}
		seen[pkg] = true
		for path, file := range productFiles(t, pkg) {
			names := map[string]string{}
			for i, name := range imports(t, file) {
				if inside, ok := strings.CutPrefix(name, module); ok {
					queue = append(queue, inside)
				}
				if name == "os/exec" || name == "crypto/tls" {
					t.Errorf("%s imports %s", path, name)
				}
				if outgoing[name] != nil {
					local := filepath.Base(name)
					if file.Imports[i].Name != nil {
						local = file.Imports[i].Name.Name
					}
					names[local] = name
				}
			}
			ast.Inspect(file, func(node ast.Node) bool {
				if sel, ok := node.(*ast.SelectorExpr); ok {
					if left, ok := sel.X.(*ast.Ident); ok && names[left.Name] != "" && outgoing[names[left.Name]].MatchString(sel.Sel.Name) {
						t.Errorf("%s uses %s.%s", path, left.Name, sel.Sel.Name)
					}
				}
				return true
			})
		}
	}
	if !seen["internal/modules/quality/adapters/read"] || !seen["internal/modules/quality/domain"] {
		t.Errorf("the walk missed the reader of the occurrences: %v", seen)
	}
	importers := regexp.MustCompile(`internal/modules/(quality/adapters/(jobs|native|prepared)|official/adapters/(source|jobs|anp)|directory/adapters/(dou|jobs|registrysync))$`)
	for path, file := range productFiles(t, "cmd/api") {
		for _, name := range imports(t, file) {
			if importers.MatchString(name) {
				t.Errorf("%s loads %s", path, name)
			}
		}
	}
}

// TestBackendDependenciesStayReviewed holds the second half of B-BR-MEX-16: no
// search cluster, broker or generative AI enters by default. A new direct
// dependency needs its recorded reason (AGENTS.md, 11), then its line here.
func TestBackendDependenciesStayReviewed(t *testing.T) {
	text, err := os.ReadFile("../../../../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	var direct []string
	for _, line := range strings.Split(string(text), "\n") {
		if fields := strings.Fields(strings.TrimPrefix(line, "require ")); len(fields) == 2 && strings.HasPrefix(fields[1], "v") {
			direct = append(direct, fields[0])
		}
	}
	want := []string{"github.com/getkin/kin-openapi", "github.com/go-chi/chi/v5", "github.com/jackc/pgx/v5", "github.com/skip2/go-qrcode", "github.com/stripe/stripe-go/v87", "golang.org/x/image", "golang.org/x/text"}
	if !slices.Equal(direct, want) {
		t.Errorf("direct dependencies = %v, want %v", direct, want)
	}
}
