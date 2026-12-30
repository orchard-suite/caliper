package history

import (
	"slices"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

// sized puts a file of some lines on a map, in the part a reader put it in.
func sized(t *testing.T, m *facts.Map, path string, in facts.ID, lines int) {
	t.Helper()
	add(t, m.AddPart(facts.Part{ID: facts.File(path), In: in}))
	add(t, m.AddMeasure(facts.Measure{Part: facts.File(path), Kind: facts.KindLines, Value: float64(lines), Reader: "size"}))
}

func change(t *testing.T, m *facts.Map, commit string, paths ...string) {
	t.Helper()
	c := facts.Change{Commit: commit}
	for _, p := range paths {
		c.Files = append(c.Files, facts.Touch{File: facts.File(p)})
	}
	add(t, m.AddChange(c))
}

func add(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func dir(path string) facts.ID { return facts.Unit(Directory, path) }

// Many small files that change in turn are hotter together than one bigger
// file that changes as often as any of them, which a rank by file misses.
func TestHeatIsMeasuredAtTheModule(t *testing.T) {
	m, repo := facts.New(), facts.Repository()
	add(t, m.AddPart(facts.Part{ID: repo}))
	sized(t, m, "store/a.src", repo, 60)
	sized(t, m, "store/b.src", repo, 60)
	sized(t, m, "store/c.src", repo, 60)
	sized(t, m, "app/app.src", repo, 100)
	sized(t, m, "top.src", repo, 5)
	add(t, m.AddPart(facts.Part{ID: facts.File("art/logo.bin"), In: repo}))
	change(t, m, "1", "store/a.src", "store/b.src", "store/c.src", "app/app.src", "top.src", "art/logo.bin")
	change(t, m, "2", "store/a.src")
	change(t, m, "3", "store/b.src", "store/c.src")
	change(t, m, "4", "app/app.src")

	want := []Hot{{dir("store"), 3, 180}, {dir("app"), 2, 100}, {dir("."), 1, 5}, {dir("art"), 1, 0}}
	if got := Hottest(m); !slices.Equal(got, want) {
		t.Errorf("hottest = %v, want %v", got, want)
	}
	if heat := want[0].Heat(); heat != 540 {
		t.Errorf("heat = %d, want changes times lines", heat)
	}
}

func TestAUnitAReaderNamedIsTheModule(t *testing.T) {
	m, unit := facts.New(), facts.Unit("made-up", "acme/store")
	add(t, m.AddPart(facts.Part{ID: facts.Repository()}))
	add(t, m.AddPart(facts.Part{ID: unit, In: facts.Repository()}))
	sized(t, m, "store/a.src", unit, 1)
	sized(t, m, "store/deep/b.src", unit, 1)
	sized(t, m, "docs/c.md", facts.Repository(), 1)
	got := Modules(m)
	if len(got) != 3 || got[facts.File("store/a.src")] != unit || got[facts.File("store/deep/b.src")] != unit ||
		got[facts.File("docs/c.md")] != dir("docs") {
		t.Errorf("modules = %v", got)
	}
}

// A package of npm may be the whole repository, which would leave one module
// with all of the heat.
func TestAWideUnitIsNoModule(t *testing.T) {
	m, unit := facts.New(), facts.Unit("npm", "acme")
	add(t, m.AddPart(facts.Part{ID: facts.Repository()}))
	add(t, m.AddPart(facts.Part{ID: unit, In: facts.Repository()}))
	sized(t, m, "store/a.ts", unit, 1)
	sized(t, m, "store/deep/b.ts", unit, 1)
	got := Modules(m)
	if len(got) != 2 || got[facts.File("store/a.ts")] != dir("store") || got[facts.File("store/deep/b.ts")] != dir("store/deep") {
		t.Errorf("modules = %v", got)
	}
}
