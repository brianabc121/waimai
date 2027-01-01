package fx

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// HL45 (docs/EXCHANGE_RATE_DESIGN.md §16): the rates page's numbers are only
// shown. No order, refund, statement, balance, fee or parcel price may use
// them, so only the page's own files import this package or call the app's
// fx_*.go: the worker that starts the reads, the page's handlers, and the
// public pages' first screen and sitemap, which hand /rates/* to fx_seo.go.

const fxImport = "github.com/brianabc121/waimai/internal/fx"

// fxAllowed are the files outside this package that may use the rates.
func fxAllowed(rel string) bool {
	rel = filepath.ToSlash(rel)
	base := filepath.Base(rel)
	switch {
	case strings.HasPrefix(rel, "internal/fx/"):
		return true
	case strings.HasPrefix(rel, "internal/app/") && strings.HasPrefix(base, "fx_"):
		return true
	case rel == "internal/app/worker.go": // starts the hourly read and the history
		return true
	case rel == "internal/app/seo_page.go", rel == "internal/app/seo.go":
		// the pages' first screen and the sitemap send /rates/* to fx_seo.go
		return true
	case strings.HasPrefix(rel, "internal/httpapi/") && strings.HasPrefix(base, "fx"):
		return true
	}
	return false
}

// fxHandedOn are the single names of the rates page used elsewhere: the
// worker hands on the alert a key's push left, and gets no rate back.
var fxHandedOn = map[string]string{"internal/app/jobs.go": "fxTellRun"}

func TestOnlyTheRatesPageUsesTheRates(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	type file struct {
		rel string
		f   *ast.File
	}
	var files []file
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			files = append(files, file{filepath.ToSlash(rel), f})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// what the app's fx_*.go declare, each named fx…, Fx… or FX…
	declared := map[string]bool{}
	nFx := 0
	for _, x := range files {
		if !strings.HasPrefix(x.rel, "internal/app/fx_") {
			continue
		}
		nFx++
		named := func(name string) {
			if name == "_" {
				return
			}
			if !strings.HasPrefix(name, "fx") && !strings.HasPrefix(name, "Fx") && !strings.HasPrefix(name, "FX") {
				t.Errorf("%s: %s is not named fx…/Fx…: the guard below only finds names it knows", x.rel, name)
			}
			declared[name] = true
		}
		for _, d := range x.f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				named(d.Name.Name)
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						named(s.Name.Name)
					case *ast.ValueSpec:
						for _, n := range s.Names {
							named(n.Name)
						}
					}
				}
			}
		}
	}
	if nFx < 4 || !declared["FxBoardOf"] {
		t.Fatalf("found %d fx_*.go files in internal/app: the guard is not looking where the page is", nFx)
	}
	for _, x := range files {
		if fxAllowed(x.rel) {
			continue
		}
		for _, imp := range x.f.Imports {
			if strings.Trim(imp.Path.Value, `"`) == fxImport {
				t.Errorf("%s imports internal/fx: the rates are only for the rates page (HL45)", x.rel)
			}
		}
		inApp := strings.HasPrefix(x.rel, "internal/app/")
		ast.Inspect(x.f, func(n ast.Node) bool {
			var name string
			switch n := n.(type) {
			case *ast.SelectorExpr:
				name = n.Sel.Name
			case *ast.Ident:
				if !inApp {
					return true
				}
				name = n.Name
			default:
				return true
			}
			if declared[name] && fxHandedOn[x.rel] != name {
				t.Errorf("%s: uses %s of the rates page: the rates are only for the rates page (HL45)", fset.Position(n.Pos()), name)
			}
			return true
		})
	}
}
