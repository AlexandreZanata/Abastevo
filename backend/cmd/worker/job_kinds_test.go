package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	evidencestorage "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	orgexport "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	mediapg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgmedia/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const modulePath = "github.com/AlexandreZanata/brazil-fuel-prices/backend"

// typedPackage is one production package of this module with its types.
type typedPackage struct {
	path  string
	files []*ast.File
	info  *types.Info
}

// loadModule type-checks every production package. Kinds travel through
// constants, variables and function ports, so a text search misses them.
func loadModule(t *testing.T) (*token.FileSet, []typedPackage) {
	t.Helper()
	// The syntax and type graphs cover the entire backend. Reclaim them
	// before later tests measure the real worker's available memory.
	t.Cleanup(runtime.GC)
	list := exec.CommandContext(t.Context(), "go", "list", "-export", "-deps", "-json=ImportPath,Dir,Export,GoFiles", "./...")
	list.Dir = filepath.Join("..", "..")
	list.Stderr = os.Stderr
	out, err := list.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	type listed struct {
		ImportPath, Dir, Export string
		GoFiles                 []string
	}
	exports := map[string]string{}
	var module []listed
	for decoder := json.NewDecoder(strings.NewReader(string(out))); ; {
		var pkg listed
		if err := decoder.Decode(&pkg); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		exports[pkg.ImportPath] = pkg.Export
		if strings.HasPrefix(pkg.ImportPath, modulePath) {
			module = append(module, pkg)
		}
	}
	files := token.NewFileSet()
	imports := importer.ForCompiler(files, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) })
	var packages []typedPackage
	for _, pkg := range module {
		if strings.HasPrefix(pkg.ImportPath, modulePath+"/db/queries/") {
			continue // Generated SQL calls; loaded from export data only.
		}
		typed := typedPackage{path: pkg.ImportPath, info: &types.Info{
			Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{},
			Defs: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
		}}
		for _, name := range pkg.GoFiles {
			file, err := parser.ParseFile(files, filepath.Join(pkg.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			typed.files = append(typed.files, file)
		}
		if _, err := (&types.Config{Importer: imports}).Check(pkg.ImportPath, files, typed.files, typed.info); err != nil {
			t.Fatalf("%s: %v", pkg.ImportPath, err)
		}
		packages = append(packages, typed)
	}
	return files, packages
}

// kindSource finds where the kind of a queued job comes from.
type kindSource struct {
	files    *token.FileSet
	packages []typedPackage
	// forwards maps a function to the parameter that it passes on as a kind.
	forwards map[string]int
	found    map[string][]string // kind -> places that queue it
	unknown  []string
}

// portKind is the place of the kind in jobs.Enqueue and in every function
// port shaped like it: (ctx, tx, kind, payload, dedupe, ...).
const portKind = 2

func isPort(signature *types.Signature) bool {
	params := signature.Params()
	if params.Len() < 5 || params.At(0).Type().String() != "context.Context" {
		return false
	}
	tx := params.At(1).Type().String()
	return (strings.HasSuffix(tx, ".Tx") || strings.HasSuffix(tx, ".DBTX")) &&
		params.At(portKind).Type().String() == "string" && params.At(3).Type().String() == "[]byte"
}

// calledFunction names a function or method. A method called through an
// interface has the name of every method that can be behind it.
func calledFunction(object types.Object) string {
	function, ok := object.(*types.Func)
	if !ok {
		return ""
	}
	if function.Signature().Recv() != nil {
		return "method " + function.Name() + types.TypeString(function.Signature(), nil)
	}
	return function.FullName()
}

type parameter struct {
	function string // Empty for a function literal that no field holds.
	index    int
	port     bool
}

func parameters(pkg typedPackage) map[types.Object]parameter {
	out, fields := map[types.Object]parameter{}, map[*ast.FuncLit]string{}
	add := func(list *ast.FieldList, function string, signature *types.Signature) {
		index := 0
		for _, field := range list.List {
			for _, name := range field.Names {
				out[pkg.info.Defs[name]] = parameter{function: function, index: index, port: isPort(signature)}
				index++
			}
			if len(field.Names) == 0 {
				index++
			}
		}
	}
	for _, file := range pkg.files {
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.CompositeLit:
				for _, element := range node.Elts {
					if field, ok := element.(*ast.KeyValueExpr); ok {
						if literal, ok := field.Value.(*ast.FuncLit); ok {
							fields[literal] = fieldName(pkg.info.TypeOf(node), types.ExprString(field.Key))
						}
					}
				}
			case *ast.FuncDecl:
				object := pkg.info.Defs[node.Name]
				add(node.Type.Params, calledFunction(object), object.Type().(*types.Signature))
			case *ast.FuncLit:
				add(node.Type.Params, fields[node], pkg.info.TypeOf(node).(*types.Signature))
			}
			return true
		})
	}
	return out
}

func fieldName(owner types.Type, field string) string {
	return "field " + strings.TrimPrefix(types.TypeString(owner, nil), "*") + "." + field
}

func callee(info *types.Info, call *ast.CallExpr) string {
	switch function := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return calledFunction(info.Uses[function])
	case *ast.SelectorExpr:
		if _, ok := info.Uses[function.Sel].(*types.Var); ok {
			return fieldName(info.TypeOf(function.X), function.Sel.Name)
		}
		return calledFunction(info.Uses[function.Sel])
	}
	return ""
}

// results returns what one result of a function of this package can be, for a
// variable that a call sets.
func results(pkg typedPackage, variable types.Object) (out []ast.Expr) {
	for _, file := range pkg.files {
		ast.Inspect(file, func(node ast.Node) bool {
			assign, ok := node.(*ast.AssignStmt)
			if !ok || len(assign.Rhs) != 1 {
				return true
			}
			call, ok := assign.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			for index, target := range assign.Lhs {
				if name, ok := target.(*ast.Ident); ok && variable != nil && (pkg.info.Defs[name] == variable || pkg.info.Uses[name] == variable) {
					out = append(out, returned(pkg, callee(pkg.info, call), index)...)
				}
			}
			return true
		})
	}
	return out
}

func returned(pkg typedPackage, function string, index int) (out []ast.Expr) {
	for _, file := range pkg.files {
		for _, declared := range file.Decls {
			if body, ok := declared.(*ast.FuncDecl); ok && function != "" && calledFunction(pkg.info.Defs[body.Name]) == function {
				ast.Inspect(body, func(node ast.Node) bool {
					if result, ok := node.(*ast.ReturnStmt); ok && index < len(result.Results) {
						out = append(out, result.Results[index])
					}
					return true
				})
			}
		}
	}
	return out
}

// kindOf returns the constant kind of a handler type, read from its Kind method.
func (s *kindSource) kindOf(handler types.Type) string {
	for _, pkg := range s.packages {
		for _, file := range pkg.files {
			for _, declared := range file.Decls {
				method, ok := declared.(*ast.FuncDecl)
				if !ok || method.Recv == nil || method.Name.Name != "Kind" || len(method.Body.List) != 1 ||
					types.TypeString(pkg.info.Defs[method.Name].Type().(*types.Signature).Recv().Type(), nil) != types.TypeString(handler, nil) {
					continue
				}
				if result, ok := method.Body.List[0].(*ast.ReturnStmt); ok && len(result.Results) == 1 {
					return constantText(pkg.info, result.Results[0])
				}
			}
		}
	}
	return ""
}

func constantText(info *types.Info, expression ast.Expr) string {
	if value := info.Types[expression].Value; value != nil && value.Kind() == constant.String {
		return constant.StringVal(value)
	}
	return ""
}

func (s *kindSource) place(node ast.Node) string {
	at := s.files.Position(node.Pos())
	_, inside, _ := strings.Cut(filepath.ToSlash(at.Filename), "/backend/")
	return fmt.Sprintf("%s:%d", inside, at.Line)
}

// resolve records the kind behind one expression, or the function whose
// callers decide it. It reports whether it learned about a new function.
func (s *kindSource) resolve(pkg typedPackage, params map[types.Object]parameter, expression ast.Expr) bool {
	expression = ast.Unparen(expression)
	if value := pkg.info.Types[expression].Value; value != nil {
		if kind := constantText(pkg.info, expression); kind != "" { // "" queues nothing.
			s.found[kind] = append(s.found[kind], s.place(expression))
		}
		return false
	}
	switch expression := expression.(type) {
	case *ast.Ident:
		if param, ok := params[pkg.info.Uses[expression]]; ok {
			if param.port {
				return false // Its callers match the port shape.
			}
			if param.function != "" {
				_, known := s.forwards[param.function]
				s.forwards[param.function] = param.index
				return !known
			}
		}
		if values := results(pkg, pkg.info.Uses[expression]); len(values) > 0 {
			learned := false
			for _, value := range values {
				learned = s.resolve(pkg, params, value) || learned
			}
			return learned
		}
	case *ast.CallExpr:
		if selector, ok := expression.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "Kind" {
			if kind := s.kindOf(pkg.info.TypeOf(selector.X)); kind != "" {
				s.found[kind] = append(s.found[kind], s.place(expression))
				return false
			}
		}
	}
	s.unknown = append(s.unknown, s.place(expression)+" "+types.ExprString(expression))
	return false
}

func (s *kindSource) scan() {
	for learned := true; learned; {
		learned = false
		s.found, s.unknown = map[string][]string{}, nil
		for _, pkg := range s.packages {
			params := parameters(pkg)
			for _, file := range pkg.files {
				ast.Inspect(file, func(node ast.Node) bool {
					switch node := node.(type) {
					case *ast.CallExpr:
						signature, ok := pkg.info.TypeOf(node.Fun).Underlying().(*types.Signature)
						if !ok {
							return true
						}
						if index, ok := s.forwards[callee(pkg.info, node)]; ok && index < len(node.Args) {
							learned = s.resolve(pkg, params, node.Args[index]) || learned
						} else if isPort(signature) && len(node.Args) > portKind && pkg.path != modulePath+"/internal/platform/jobs" {
							learned = s.resolve(pkg, params, node.Args[portKind]) || learned
						}
					case *ast.CompositeLit:
						if pkg.info.TypeOf(node).String() != modulePath+"/internal/platform/jobs.Schedule" {
							return true
						}
						for _, element := range node.Elts {
							if field, ok := element.(*ast.KeyValueExpr); ok && types.ExprString(field.Key) == "Kind" {
								learned = s.resolve(pkg, params, field.Value) || learned
							}
						}
					}
					return true
				})
			}
		}
	}
}

// registeredKinds reads the handler map of the worker. Handlers registered by
// their own Kind() are built with the same functions as in main.go.
func (s *kindSource) registeredKinds(t *testing.T) map[string]bool {
	t.Helper()
	const handlerMap = "map[string]" + modulePath + "/internal/platform/jobs.Handler"
	kinds, byKind := map[string]bool{}, 0
	for _, pkg := range s.packages {
		if pkg.path != modulePath+"/cmd/worker" {
			continue
		}
		add := func(key ast.Expr) {
			if kind := constantText(pkg.info, key); kind != "" {
				kinds[kind] = true
				return
			}
			byKind++
		}
		for _, file := range pkg.files {
			ast.Inspect(file, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.CompositeLit:
					if pkg.info.TypeOf(node).String() == handlerMap {
						for _, element := range node.Elts {
							add(element.(*ast.KeyValueExpr).Key)
						}
					}
				case *ast.AssignStmt:
					for _, target := range node.Lhs {
						if index, ok := target.(*ast.IndexExpr); ok && pkg.info.TypeOf(index.X).String() == handlerMap {
							add(index.Index)
						}
					}
				}
				return true
			})
		}
	}
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none") // Connects to nothing.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	suite := enterprisesuite.Options{Enabled: true, BillingEnabled: true, Pool: pool}
	const endpoint, bucket = "https://storage.invalid", "synthetic"
	key := evidencestorage.Credentials{AccessKeyID: "synthetic", SecretAccessKey: "synthetic"}
	logger, _ := testLogger(t)
	weekNotice, _ := weekNoticeSetup(config.Config{Push: config.PushConfig{FCMServiceAccountJSON: weekNoticeKey(t, "synthetic")}}, pool, logger)
	one := func(handler jobs.Handler, err error) ([]jobs.Handler, error) { return []jobs.Handler{handler}, err }
	dynamic := map[string]func() ([]jobs.Handler, error){
		"export": func() ([]jobs.Handler, error) {
			return exportWorkerHandlers(workerExportConfig{Enabled: true, BillingEnabled: true, Pool: pool,
				Storage: &orgexport.StorageConfig{Endpoint: endpoint, Bucket: bucket, Region: "auto", Credentials: key}})
		},
		"fleet":    func() ([]jobs.Handler, error) { return fleetWorkerHandlers(true, pool) },
		"finding":  func() ([]jobs.Handler, error) { return findingWorkerHandlers(true, true, pool) },
		"data":     func() ([]jobs.Handler, error) { return enterprisesuite.DataHandlers(suite) },
		"webhook":  func() ([]jobs.Handler, error) { return one(enterprisesuite.FleetWebhookHandler(suite, nil)) },
		"closure":  func() ([]jobs.Handler, error) { return one(orgpg.OrganizationClosureWorker{Pool: pool}, nil) },
		"tracking": func() ([]jobs.Handler, error) { return trackingWorkerHandlers(true, pool) },
		"document": func() ([]jobs.Handler, error) {
			return documentWorkerHandlers(workerDocumentConfig{Enabled: true, Pool: pool,
				Storage: &mediapg.StorageConfig{Endpoint: endpoint, Bucket: bucket, Region: "auto", Credentials: key}})
		},
		"week notice": func() ([]jobs.Handler, error) { return one(weekNotice, nil) },
	}
	if len(dynamic) != byKind {
		t.Fatalf("the worker registers %d groups of handlers by Kind(), this test builds %d", byKind, len(dynamic))
	}
	for name, build := range dynamic {
		handlers, err := build()
		if err != nil || len(handlers) == 0 {
			t.Fatalf("%s handlers = %d %v", name, len(handlers), err)
		}
		for _, handler := range handlers {
			kinds[handler.Kind()] = true
		}
	}
	return kinds
}

// unservedKinds have no handler on purpose: production code never uses the
// function, or never sets the field, that starts to queue them. The exception
// ends with the first use, and the change that brings it needs the handler.
var unservedKinds = map[string]struct {
	switches []string
	reason   string
}{
	"forum-source-fetch": {
		[]string{"internal/modules/forum/adapters/jobs.NewForumSourceFetchSchedule"},
		"the news collector has no licensed source",
	},
	"org-event": {
		[]string{
			"field internal/platform/enterprisesuite.Options.IntakeConsumers",
			"field internal/modules/fleet/adapters.MeterStore.Recalculation",
		},
		"no feature consumes organization events",
	},
}

// A kind without a handler becomes a dead job and a critical alert the first
// time somebody queues it, long after the change that forgot it.
func TestEveryQueuedKindHasAHandler(t *testing.T) {
	files, packages := loadModule(t)
	source := &kindSource{files: files, packages: packages, forwards: map[string]int{}}
	source.scan()
	for _, place := range source.unknown {
		t.Errorf("cannot tell which kind is queued at %s", place)
	}
	// One kind for each way in which a kind reaches the queue.
	for _, known := range []string{"verify-evidence", "org-export-build", "quality-import", "anp-discovery", "forum-moderation-applied", "privacy-erasure"} {
		if len(source.found[known]) == 0 {
			t.Errorf("the scan no longer sees who queues %s", known)
		}
	}
	registered := source.registeredKinds(t)
	for kind, places := range source.found {
		if _, unserved := unservedKinds[kind]; !unserved && !registered[kind] {
			t.Errorf("no handler for %q, queued at %s", kind, strings.Join(places, ", "))
		}
	}
	for kind, exception := range unservedKinds {
		if registered[kind] || len(source.found[kind]) == 0 {
			t.Errorf("%s has a handler or is no longer queued; remove its exception", kind)
		}
		for _, name := range exception.switches {
			declared, uses := source.uses(name)
			if !declared {
				t.Errorf("%s: %s does not exist; the exception covers nothing", kind, name)
			}
			for _, place := range uses {
				t.Errorf("%s uses %s, which queues %s without a handler (%s)", place, name, kind, exception.reason)
			}
		}
	}
}

// uses returns where production code refers to a function, or sets a field.
func (s *kindSource) uses(name string) (declared bool, places []string) {
	short := func(name string) string { return strings.ReplaceAll(name, modulePath+"/", "") }
	functionName := func(object types.Object) string {
		function, ok := object.(*types.Func)
		if !ok {
			return ""
		}
		if receiver := function.Signature().Recv(); receiver != nil {
			return "method " + function.Name() + " of " + short(strings.TrimPrefix(types.TypeString(receiver.Type(), nil), "*"))
		}
		return short(function.FullName())
	}
	isSet := func(pkg typedPackage, owner ast.Expr, field string, at ast.Node) {
		if short(fieldName(pkg.info.TypeOf(owner), field)) == name {
			places = append(places, s.place(at))
		}
	}
	for _, pkg := range s.packages {
		for _, object := range pkg.info.Defs {
			declared = declared || functionName(object) == name
		}
		for identifier, object := range pkg.info.Uses {
			if functionName(object) == name {
				places = append(places, s.place(identifier))
			}
		}
		for _, file := range pkg.files {
			ast.Inspect(file, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.TypeSpec:
					if fields, ok := node.Type.(*ast.StructType); ok {
						for _, field := range fields.Fields.List {
							for _, identifier := range field.Names {
								declared = declared || short(fieldName(pkg.info.Defs[node.Name].Type(), identifier.Name)) == name
							}
						}
					}
				case *ast.CompositeLit:
					for _, element := range node.Elts {
						if field, ok := element.(*ast.KeyValueExpr); ok {
							isSet(pkg, node, types.ExprString(field.Key), field)
						}
					}
				case *ast.AssignStmt:
					for _, target := range node.Lhs {
						if selector, ok := target.(*ast.SelectorExpr); ok {
							isSet(pkg, selector.X, selector.Sel.Name, selector)
						}
					}
				}
				return true
			})
		}
	}
	return declared, places
}

// A migration can queue jobs too, and no type checker sees it.
func TestEveryKindQueuedByAMigrationHasAHandler(t *testing.T) {
	insert := regexp.MustCompile(`(?is)insert\s+into\s+(?:public\.)?job_queue\b[^;]*;`)
	want := map[string]string{"000212_org_document_upload_safety.sql": "'org-document-safety'"}
	names, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("migrations = %d %v", len(names), err)
	}
	for _, name := range names {
		raw, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range insert.FindAllString(string(raw), -1) {
			if kind := want[name]; kind == "" || !strings.Contains(statement, kind) {
				t.Errorf("%s queues a job; check that its kind has a handler and add it here", name)
			}
		}
	}
}
