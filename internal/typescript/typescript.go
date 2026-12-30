package typescript

import (
	"maps"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Name is the reader's name on every link it gives.
const Name = "typescript"

// Source says whether a path is a file of TypeScript or JavaScript. What
// sits in node_modules is somebody else's, even when it is committed.
func Source(p string) bool {
	switch path.Ext(p) {
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return !vendored(p)
	}
	return false
}

// Config says whether a path is a file that says what the packages are or
// where a name leads.
func Config(p string) bool {
	base := path.Base(p)
	if base == "package.json" || base == "pnpm-workspace.yaml" {
		return !vendored(p)
	}
	return path.Ext(base) == ".json" && !vendored(p) &&
		(strings.Contains(path.Dir(p), "tsconfig") || strings.HasPrefix(base, "tsconfig") || strings.HasPrefix(base, "jsconfig"))
}

// testName is how the test runners know a test by its file's name.
var testName = regexp.MustCompile(`[._-](test|spec)\.[cm]?[jt]sx?$`)

// test says whether a source file is a test, by its name or by a directory
// that holds only tests. No runner asks for more, and a repository may use
// several.
func test(p string) bool {
	dirs := strings.Split(path.Dir(p), "/")
	return testName.MatchString(p) || slices.ContainsFunc(dirs, func(d string) bool { return d == "__tests__" || d == "test" || d == "tests" })
}

func vendored(p string) bool {
	return strings.HasPrefix(p, "node_modules/") || strings.Contains(p, "/node_modules/")
}

// Reading takes the files of one repository, one at a time, and reads them
// side by side.
type Reading struct {
	configs map[string][]byte
	room    chan struct{} // one place for each processor
	busy    sync.WaitGroup
	lock    sync.Mutex
	imports map[string][]string // by file
}

// NewReading starts one.
func NewReading() *Reading {
	return &Reading{configs: map[string][]byte{}, imports: map[string][]string{}, room: make(chan struct{}, runtime.GOMAXPROCS(0))}
}

// Add takes a file that Source or Config said yes to, and what it holds.
func (r *Reading) Add(p string, text []byte) {
	if !Source(p) {
		r.configs[p] = text
		return
	}
	r.room <- struct{}{}
	r.busy.Go(func() {
		defer func() { <-r.room }()
		found := imports(string(text), !strings.HasSuffix(p, "ts"))
		r.lock.Lock()
		defer r.lock.Unlock()
		r.imports[p] = found
	})
}

// Map answers the packages, the package each file added is in, what each
// imports, and which are tests. files are the paths of every file the repository holds, since an
// import may name one of any kind; the map names them without adding them.
func (r *Reading) Map(files []string) (*facts.Map, error) {
	r.busy.Wait()
	repo := newRepository(files, r.configs)
	m := facts.New()
	for _, dir := range sortedKeys(repo.packs) {
		if err := m.AddPart(facts.Part{ID: repo.packs[dir].id, In: facts.Repository()}); err != nil {
			return nil, err
		}
	}
	for _, p := range sortedKeys(r.imports) {
		own := repo.packOf(path.Dir(p))
		if own != nil {
			if err := m.AddPart(facts.Part{ID: facts.File(p), In: own.id}); err != nil {
				return nil, err
			}
		}
		if test(p) {
			if err := m.AddMeasure(facts.Measure{Part: facts.File(p), Kind: facts.KindTest, Value: 1, Reader: Name}); err != nil {
				return nil, err
			}
		}
		for _, name := range r.imports[p] {
			to, found := repo.resolve(p, name)
			if !found || to == facts.File(p) || own != nil && to == own.id {
				continue // it leads out of the commit, or back to where it is
			}
			if _, held := m.Part(to); !held && to.Grain() == facts.GrainUnit {
				if err := m.AddPart(facts.Part{ID: to}); err != nil {
					return nil, err
				}
			}
			if err := m.AddLink(facts.Link{From: facts.File(p), To: to, Kind: facts.Imports,
				Sources: []facts.Source{{Provenance: facts.Declared, Reader: Name}}}); err != nil {
				return nil, err
			}
		}
	}
	return m, nil
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
