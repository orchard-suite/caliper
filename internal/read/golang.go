package read

import (
	"context"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"path"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/git"
)

// The toolchains of a Go package. The standard library has its own, so it is
// never taken for third-party code.
const (
	goPackages = "go"
	goStandard = "go-std"
)

// Go reads a Go repository's packages, the files in each, what each file
// imports, and which files are tests. It gives what `go list ./...` knows of every
// module in the repository, and a test holds it to that. It reads the
// committed files itself and runs no Go: `go list` answers for one system
// and one set of build tags, and needs a Go as new as the module asks for,
// so its answer does not follow from the commit alone.
//
// A package is named by its import path. A package the repository uses and
// does not hold belongs to no part. A file outside every module has no
// import path, so it is left as git has it.
var Go = Reader{Name: "go", Version: 2, Read: readGo, Draft: draftGo,
	Owns: func(p string) bool { return path.Ext(p) == ".go" && isGo(p) }}

func draftGo(ctx context.Context, repo *git.Repo, commit, file, name string) (*facts.Map, error) {
	modules, m := goModules{}, facts.New()
	isModule := func(p string) bool { return path.Base(p) == "go.mod" && isGo(p) }
	err := repo.Contents(ctx, commit, isModule, func(p string, text []byte) error {
		modules[path.Dir(p)] = modfile.ModulePath(text)
		return nil
	})
	if err != nil {
		return nil, err
	}
	f, ok := parseGo(file, []byte("package paper\n\nimport "+strconv.Quote(name)+"\n"))
	unit, held := modules.unit(path.Dir(file))
	if !ok || !held {
		return m, nil
	}
	return m, addGoPackage(m, modules, unit, []goFile{f})
}

func readGo(ctx context.Context, repo *git.Repo, commit string) (*facts.Map, error) {
	modules := goModules{}
	dirs := map[string][]goFile{}
	err := repo.Contents(ctx, commit, isGo, func(p string, text []byte) error {
		dir, name := path.Split(p)
		dir = path.Clean(dir)
		if name == "go.mod" {
			modules[dir] = modfile.ModulePath(text)
		} else if f, ok := parseGo(p, text); ok {
			dirs[dir] = append(dirs[dir], f)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	m := facts.New()
	for dir, files := range dirs {
		unit, held := modules.unit(dir)
		if !held {
			continue
		}
		if err := addGoPackage(m, modules, unit, files); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// isGo says a path is one the go command reads. It passes over a directory
// named testdata or vendor, and any name that starts with a dot or an
// underscore.
func isGo(p string) bool {
	for _, word := range strings.Split(p, "/") {
		if word == "testdata" || word == "vendor" || word[0] == '.' || word[0] == '_' {
			return false
		}
	}
	return path.Base(p) == "go.mod" || path.Ext(p) == ".go"
}

func addGoPackage(m *facts.Map, modules goModules, unit facts.ID, files []goFile) error {
	name := packageName(files)
	for _, f := range files {
		file := facts.File(f.path)
		if f.in(name) {
			if err := m.AddPart(facts.Part{ID: unit, In: facts.Repository()}); err != nil {
				return err
			}
			if err := m.AddPart(facts.Part{ID: file, In: unit}); err != nil {
				return err
			}
			if f.isTest() {
				if err := m.AddMeasure(facts.Measure{Part: file, Kind: facts.KindTest, Value: 1, Reader: "go"}); err != nil {
					return err
				}
			}
		}
		for _, imported := range f.imports {
			to := modules.imported(imported)
			if err := m.AddPart(facts.Part{ID: to}); err != nil {
				return err
			}
			if err := m.AddLink(facts.Link{From: file, To: to, Kind: facts.Imports,
				Sources: []facts.Source{{Provenance: facts.Declared, Reader: "go"}}}); err != nil {
				return err
			}
		}
	}
	return nil
}

// goModules are the module paths of a repository's go.mod files, by the
// directory each is in.
type goModules map[string]string

// unit names the package in a directory, and false when no module holds it.
func (g goModules) unit(dir string) (facts.ID, bool) {
	for root, below := dir, ""; ; {
		if module, found := g[root]; found {
			return facts.Unit(goPackages, path.Join(module, below)), module != ""
		}
		if root == "." {
			return facts.ID{}, false
		}
		root, below = path.Dir(root), path.Join(path.Base(root), below)
	}
}

// imported names the package an import asks for. As the go command has it, a
// path whose first word holds no dot is the standard library's, unless a
// module here has that name.
func (g goModules) imported(importPath string) facts.ID {
	first, _, _ := strings.Cut(importPath, "/")
	if strings.Contains(first, ".") {
		return facts.Unit(goPackages, importPath)
	}
	for _, module := range g {
		if module != "" && (importPath == module || strings.HasPrefix(importPath, module+"/")) {
			return facts.Unit(goPackages, importPath)
		}
	}
	return facts.Unit(goStandard, importPath)
}

// goFile is what the top of one Go file says.
type goFile struct {
	path    string
	name    string // of its package
	imports []string
	always  bool // no build tag decides whether it is built
	never   bool // no build takes it
}

// parseGo reads a file down to the end of its imports. Its second answer is
// false when the file names no package, so it is not Go code.
func parseGo(p string, text []byte) (goFile, bool) {
	// A file broken further down still says what it imports.
	tree, _ := parser.ParseFile(token.NewFileSet(), p, text, parser.ImportsOnly|parser.ParseComments)
	if tree == nil || tree.Name == nil || tree.Name.Name == "_" || tree.Name.Name == "" {
		return goFile{}, false
	}
	f := goFile{path: p, name: tree.Name.Name}
	for _, spec := range tree.Imports {
		if to, err := strconv.Unquote(spec.Path.Value); err == nil && to != "" {
			f.imports = append(f.imports, to)
		}
	}
	tags := buildTags(tree)
	f.always = tags == nil
	f.never = tags != nil && !canBe(tags, true) || f.name == "documentation"
	return f, true
}

// in says the file is part of the package its directory holds. A program
// kept beside a package, to be run by hand, is not.
func (f goFile) in(name string) bool {
	return !f.never && (f.name == name || f.isTest() && f.name == name+"_test")
}

func (f goFile) isTest() bool { return strings.HasSuffix(f.path, "_test.go") }

// packageName is the name of the package a directory holds. Files with no
// build tag must agree on it, so one of those answers first.
func packageName(files []goFile) string {
	name := ""
	for _, f := range files {
		if f.never {
			continue
		}
		n := f.name
		if f.isTest() {
			n = strings.TrimSuffix(n, "_test")
		}
		if f.always {
			return n
		}
		if name == "" {
			name = n
		}
	}
	return name
}

// buildTags is the condition a file is built under, and nil when it has none.
func buildTags(tree *ast.File) constraint.Expr {
	var old constraint.Expr // the "+build" lines, which must all hold
	for _, group := range tree.Comments {
		if group.Pos() > tree.Package {
			break
		}
		for _, line := range group.List {
			expr, err := constraint.Parse(line.Text)
			switch {
			case err != nil:
			case constraint.IsGoBuild(line.Text):
				return expr
			case old == nil:
				old = expr
			default:
				old = &constraint.AndExpr{X: old, Y: expr}
			}
		}
	}
	return old
}

// canBe says some build makes the condition come out as want. Any tag may be
// set but "ignore", which by custom never is.
func canBe(expr constraint.Expr, want bool) bool {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		return !want || e.Tag != "ignore"
	case *constraint.NotExpr:
		return canBe(e.X, !want)
	case *constraint.AndExpr:
		if want {
			return canBe(e.X, true) && canBe(e.Y, true)
		}
		return canBe(e.X, false) || canBe(e.Y, false)
	case *constraint.OrExpr:
		if want {
			return canBe(e.X, true) || canBe(e.Y, true)
		}
		return canBe(e.X, false) && canBe(e.Y, false)
	}
	return true
}
