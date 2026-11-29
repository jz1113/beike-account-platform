package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var adminAdapter = regexp.MustCompile(`^admin(?:_.*)?_(?:api|handlers)\.go$`)

type mixedFile struct {
	Lines   int      `json:"lines"`
	Imports []string `json:"imports"`
}

type architectureScan struct {
	Files    int                  `json:"files"`
	Adapters int                  `json:"adapters"`
	Handlers int                  `json:"handlers"`
	Mixed    map[string]mixedFile `json:"mixed"`
}

func main() {
	files := token.NewFileSet()
	result := architectureScan{Mixed: map[string]mixedFile{}}
	violations := 0
	err := filepath.WalkDir(".", func(filename string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel := filepath.ToSlash(filename)
		if entry.IsDir() {
			if rel != "." && skipSourceDirectory(rel, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !strings.HasSuffix(filename, ".go") || strings.HasSuffix(filename, "_test.go") {
			return nil
		}
		source, err := os.ReadFile(filename)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(files, filename, source, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(rel, "src/backend/internal/platform/") {
			result.Files++
			if imports := mixedHTTPStorage(file, strings.HasSuffix(filename, "_http.go")); len(imports) > 0 {
				lines := bytes.Count(source, []byte{'\n'})
				if len(source) > 0 && source[len(source)-1] != '\n' {
					lines++
				}
				result.Mixed[rel] = mixedFile{Lines: lines, Imports: imports}
			}
		}
		if !strings.HasPrefix(rel, "src/backend/internal/") {
			return nil
		}
		report := func(pos token.Pos, message string) {
			fmt.Fprintf(os.Stderr, "%s: %s\n", files.Position(pos), message)
			violations++
		}
		if filepath.Base(filepath.Dir(filename)) == "http" || adminAdapter.MatchString(entry.Name()) {
			result.Adapters++
			checkHTTPImports(file, report)
		}
		result.Handlers += checkHandlers(file, report)
		if rel == "src/backend/internal/gateway/model_call.go" {
			checkModelTransport(file, report)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if violations != 0 {
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func skipSourceDirectory(filename, name string) bool {
	if strings.HasPrefix(name, ".") || filename == "models" || filename == "tools/build" {
		return true
	}
	return slices.Contains([]string{"node_modules", "vendor", "testdata", "dist", "coverage", "playwright-report", "test-results"}, name)
}

func isDatabaseImport(name string) bool {
	const database = "beike.local/cloud/src/backend/internal/platform/database"
	return name == "database/sql" || strings.HasPrefix(name, "database/sql/") ||
		name == database || strings.HasPrefix(name, database+"/")
}

func mixedHTTPStorage(file *ast.File, namedAdapter bool) []string {
	hasHTTP := namedAdapter
	var imports []string
	for _, spec := range file.Imports {
		name, _ := strconv.Unquote(spec.Path.Value)
		hasHTTP = hasHTTP || name == "net/http"
		if isDatabaseImport(name) {
			imports = append(imports, name)
		}
	}
	if !hasHTTP {
		return nil
	}
	slices.Sort(imports)
	return imports
}

func checkHTTPImports(file *ast.File, report func(token.Pos, string)) {
	for _, spec := range file.Imports {
		name, _ := strconv.Unquote(spec.Path.Value)
		if isDatabaseImport(name) {
			report(spec.Pos(), "HTTP adapters must use application services for database access")
		}
	}
}

func checkHandlers(file *ast.File, report func(token.Pos, string)) int {
	var httpPackage string
	for _, spec := range file.Imports {
		if spec.Path.Value == `"net/http"` {
			httpPackage = "http"
			if spec.Name != nil {
				httpPackage = spec.Name.Name
			}
			break
		}
	}
	if httpPackage == "" {
		return 0
	}
	count := 0
	for _, declaration := range file.Decls {
		fn, ok := declaration.(*ast.FuncDecl)
		if !ok || fn.Body == nil || !isHandler(fn.Type, httpPackage) {
			continue
		}
		count++
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			method, ok := call.Fun.(*ast.SelectorExpr)
			if ok && runsSQL(method) {
				report(method.Sel.Pos(), "HTTP handlers must use repositories for SQL operations")
			}
			return true
		})
	}
	return count
}

func isHandler(fn *ast.FuncType, httpPackage string) bool {
	hasType := func(fields *ast.FieldList, names ...string) bool {
		if fields == nil {
			return false
		}
		for _, field := range fields.List {
			if selector, ok := field.Type.(*ast.SelectorExpr); ok {
				if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Name == httpPackage {
					for _, name := range names {
						if selector.Sel.Name == name {
							return true
						}
					}
				}
			}
		}
		return false
	}
	return hasType(fn.Params, "ResponseWriter") || hasType(fn.Results, "Handler", "HandlerFunc")
}

func runsSQL(method *ast.SelectorExpr) bool {
	switch method.Sel.Name {
	case "ExecContext", "QueryContext", "QueryRowContext", "BeginTx", "PrepareContext":
		return true
	case "Exec", "Query", "QueryRow", "Begin", "Prepare":
		if name, ok := method.X.(*ast.Ident); ok {
			return name.Name == "db" || name.Name == "tx" || name.Name == "conn"
		}
	}
	return false
}

func checkModelTransport(file *ast.File, report func(token.Pos, string)) {
	for _, decl := range file.Decls {
		variables, ok := decl.(*ast.GenDecl)
		if !ok || variables.Tok != token.VAR {
			continue
		}
		for _, spec := range variables.Specs {
			for _, name := range spec.(*ast.ValueSpec).Names {
				if name.Name == "ModelHTTP" || name.Name == "ModelQueueClient" {
					report(name.Pos(), "model transports must be scoped to the call")
				}
			}
		}
	}
}
