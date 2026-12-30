package read

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/gittest"
)

// goPackage is one package as this test compares it.
type goPackage struct{ files, tests, imports []string }

// listed answers a repository's packages as `go list` knows them, over the
// modules, the systems, and the build tags given.
func listed(t *testing.T, r *gittest.Repo, modules, systems, tags []string) map[string]goPackage {
	t.Helper()
	got := map[string]goPackage{}
	for _, module := range modules {
		for _, system := range systems {
			for _, tag := range tags {
				cmd := exec.Command("go", "list", "-e", "-tags", tag,
					"-json=Dir,ImportPath,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles,Imports,TestImports,XTestImports", "./...")
				cmd.Dir = filepath.Join(r.Dir, module)
				cmd.Env = append(git.Env(), "PWD="+cmd.Dir, "GOOS="+system, "GOARCH=amd64", "CGO_ENABLED=1", "GOPROXY=off", "GOFLAGS=", "GOWORK=off")
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("go list in %q: %v", module, err)
				}
				for from := json.NewDecoder(bytes.NewReader(out)); ; {
					var p struct {
						Dir, ImportPath                              string
						GoFiles, CgoFiles, TestGoFiles, XTestGoFiles []string
						Imports, TestImports, XTestImports           []string
					}
					if err := from.Decode(&p); errors.Is(err, io.EOF) {
						break
					} else if err != nil {
						t.Fatal(err)
					}
					if p.Dir == "" {
						t.Fatalf("go list has no directory for %+v", p)
					}
					dir, err := filepath.Rel(r.Dir, p.Dir)
					if err != nil {
						t.Fatal(err)
					}
					have := got[p.ImportPath]
					for _, name := range slices.Concat(p.GoFiles, p.CgoFiles, p.TestGoFiles, p.XTestGoFiles) {
						have.files = append(have.files, path.Join(filepath.ToSlash(dir), name))
					}
					for _, name := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
						have.tests = append(have.tests, path.Join(filepath.ToSlash(dir), name))
					}
					have.imports = slices.Concat(have.imports, p.Imports, p.TestImports, p.XTestImports)
					got[p.ImportPath] = have
				}
			}
		}
	}
	return tidy(got)
}

// mapped answers the packages a map holds in the same shape: a package
// imports what its files do.
func mapped(m *facts.Map) map[string]goPackage {
	got := map[string]goPackage{}
	in, tests := map[facts.ID]string{}, m.Tests()
	for _, p := range m.Parts() {
		if p.In.Toolchain() != goPackages {
			continue
		}
		have := got[p.In.Path()]
		have.files = append(have.files, p.ID.Path())
		if tests[p.ID] {
			have.tests = append(have.tests, p.ID.Path())
		}
		got[p.In.Path()] = have
		in[p.ID] = p.In.Path()
	}
	for _, l := range m.Links() {
		if unit, held := in[l.From]; held {
			have := got[unit]
			have.imports = append(have.imports, l.To.Path())
			got[unit] = have
		}
	}
	return tidy(got)
}

func tidy(all map[string]goPackage) map[string]goPackage {
	for name, p := range all {
		if len(p.files) == 0 {
			delete(all, name)
			continue
		}
		slices.Sort(p.files)
		slices.Sort(p.tests)
		slices.Sort(p.imports)
		all[name] = goPackage{slices.Compact(p.files), slices.Compact(p.tests), slices.Compact(p.imports)}
	}
	return all
}

func samePackages(t *testing.T, got, want map[string]goPackage) {
	t.Helper()
	names := maps.Clone(got)
	maps.Copy(names, want)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if g, w := got[name], want[name]; !slices.Equal(g.files, w.files) || !slices.Equal(g.tests, w.tests) || !slices.Equal(g.imports, w.imports) {
			t.Errorf("%s:\n got %v\nwant %v", name, g, w)
		}
	}
}

// The made-up repository holds what a real one may: two modules, files for
// one system or one tag, tests of both kinds, a program beside a package,
// code the go command passes over, and code that does not compile.
func goRepository(t *testing.T) *gittest.Repo {
	r := gittest.New(t)
	for name, text := range map[string]string{
		"go.mod":                    "// The app.\nmodule \"example.com/acme/app\" // here\n\ngo 1.21\n\nrequire example.net/db/v2 v2.1.0\n",
		"main.go":                   "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/acme/app/store\"\n)\n\nfunc main() { fmt.Println(store.Open()) }\n",
		"store/store.go":            "// Package store keeps things.\npackage store\n\nimport db \"example.net/db/v2/driver\"\n\nfunc Open() any { return db.Open() }\n",
		"store/store_windows.go":    "package store\n\nimport _ \"golang.org/x/sys/windows\"\n",
		"store/slow.go":             "//go:build integration && !windows\n\npackage store\n\nimport _ \"net/http\"\n",
		"store/old.go":              "// +build linux windows\n// +build !ignore\n\npackage store\n\nimport _ \"os/user\"\n",
		"store/a_gen.go":            "//go:build ignore\n\npackage main\n\nimport _ \"text/template\"\n",
		"store/doc.go":              "package documentation\n",
		"store/store_test.go":       "package store\n\nimport \"testing\"\n\nfunc TestOpen(t *testing.T) {}\n",
		"store/use_test.go":         "package store_test\n\nimport (\n\t\"example.com/acme/app/internal/fake\"\n\t\"example.com/acme/app/store\"\n)\n\nvar _ = fake.New(store.Open())\n",
		"internal/fake/fake.go":     "package fake\n\nimport \"example.com/acme/app/store\"\n\nfunc New(any) any { return store.Open() }\n",
		"native/native.go":          "package native\n\nimport \"C\"\nimport \"unsafe\"\n\nvar _ unsafe.Pointer\n",
		"onlytest/a_test.go":        "package onlytest\n\nimport \"testing\"\n",
		"broken/broken.go":          "package broken\n\nimport \"strings\"\n\nfunc (\n",
		"scripts/one.go":            "//go:build ignore\n\npackage main\n\nimport \"example.com/acme/app/store\"\n",
		"store/testdata/in.go":      "package in\n\nimport \"os\"\n",
		"_old/old.go":               "package old\n\nimport \"os\"\n",
		"store/_draft.go":           "package draft\n\nimport \"os\"\n",
		"vendor/example.net/x/x.go": "package x\n\nimport \"os\"\n",
		"tools/go.mod":              "module acmetool\n",
		"tools/tool.go":             "package main\n\nimport _ \"acmetool/inner\"\n",
		"tools/inner/inner.go":      "package inner\n\nimport _ \"example.com/acme/app/store\"\n",
		"README.md":                 "# App\n",
	} {
		r.Write(name, text)
	}
	return r
}

func TestGoReadsWhatGoListKnows(t *testing.T) {
	r := goRepository(t)
	// With a vendor directory go list would refuse the rest of the module, as
	// this one was never made by the go command.
	r.Commit("start")
	m := at(t, open(t, r), "HEAD", Go)
	r.Git("rm", "-r", "-q", "vendor")
	samePackages(t, mapped(m), listed(t, r, []string{".", "tools"}, []string{"linux", "windows"}, []string{"", "integration"}))
}

func TestGoSaysWhatIsHeldAndWhatIsOnlyUsed(t *testing.T) {
	r := goRepository(t)
	r.Commit("start")
	m := at(t, open(t, r), "HEAD", Go)
	for _, want := range []facts.Part{
		{ID: facts.Unit("go", "example.com/acme/app"), In: facts.Repository()},
		{ID: facts.Unit("go", "example.com/acme/app/store"), In: facts.Repository()},
		{ID: facts.Unit("go", "acmetool/inner"), In: facts.Repository()},
		{ID: facts.Unit("go", "example.net/db/v2/driver")},
		{ID: facts.Unit("go", "golang.org/x/sys/windows")},
		{ID: facts.Unit("go-std", "net/http")},
		{ID: facts.File("store/store.go"), In: facts.Unit("go", "example.com/acme/app/store")},
		{ID: facts.File("store/a_gen.go"), In: facts.Repository()},
		{ID: facts.File("README.md"), In: facts.Repository()},
	} {
		if got, held := m.Part(want.ID); !held || got != want {
			t.Errorf("%s: got %v, %t, want it in %v", want.ID, got, held, want.In)
		}
	}
	link := facts.Link{From: facts.File("scripts/one.go"), To: facts.Unit("go", "example.com/acme/app/store"), Kind: facts.Imports}
	if !slices.ContainsFunc(m.Links(), func(l facts.Link) bool { return l.Name() == link.Name() }) {
		t.Errorf("a program in no package lost its import")
	}
}

// What the go command cannot name is left as git has it: code in no module,
// and a template that is not Go yet.
func TestGoLeavesWhatHasNoNameAlone(t *testing.T) {
	r := gittest.New(t)
	r.Write("a/a.go", "package a\n\nimport \"os\"\n")
	r.Write("web/go.mod", "")
	r.Write("api/go.mod", "module example.com/acme/api\n")
	r.Write("api/template.go", "{{ .Name }}\n")
	r.Write("web/b.go", "package b\n\nimport \"os\"\n")
	r.Commit("start")
	c := open(t, r)
	same(t, "code with no name", at(t, c, "HEAD", Go), at(t, c, "HEAD"))
}

// Caliper is its own first repository. Its committed code reads the same as
// the go command reads it.
func TestGoReadsCalipersOwnCode(t *testing.T) {
	r := gittest.New(t)
	root := os.DirFS("../..")
	if err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && name != "." && (strings.HasPrefix(name, ".") || name == "dist"):
			return fs.SkipDir
		case path.Ext(name) == ".go" || name == "go.mod" || name == "go.sum":
			text, err := fs.ReadFile(root, name)
			r.Write(name, string(text))
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r.Commit("start")
	m := at(t, open(t, r), "HEAD", Go)
	got := mapped(m)
	samePackages(t, got, listed(t, r, []string{"."}, []string{"darwin", "linux", "windows"}, []string{""}))

	const own = "github.com/orchard-suite/caliper/internal/"
	if !slices.Contains(got[own+"cli"].imports, own+"read") || !slices.Contains(got[own+"read"].imports, "golang.org/x/mod/modfile") {
		t.Errorf("the map lacks imports this code has: %v", got)
	}
	if part, held := m.Part(facts.Unit("go", "gopkg.in/yaml.v3")); !held || !part.In.IsZero() {
		t.Errorf("a third-party package reads as %v, %t", part, held)
	}
}
