package history

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

// changed is a map whose changes touched these files, oldest first.
func changed(t *testing.T, changes ...[]string) *facts.Map {
	t.Helper()
	m := facts.New()
	add := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	add(m.AddPart(facts.Part{ID: facts.Repository()}))
	for i, files := range changes {
		// The ids run against the times, since an id says nothing of when.
		c := facts.Change{Commit: fmt.Sprintf("c%04d", len(changes)-i), Author: "user@example.com", When: int64(i + 1)}
		for _, f := range files {
			add(m.AddPart(facts.Part{ID: facts.File(f), In: facts.Repository()}))
			c.Files = append(c.Files, facts.Touch{File: facts.File(f)})
		}
		add(m.AddChange(c))
	}
	return m
}

func spread(t *testing.T, m *facts.Map) Spread {
	t.Helper()
	s, held := SpreadOf(m)
	if !held {
		t.Fatal("no spread")
	}
	return s
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestSpreadCountsModulesNotFiles(t *testing.T) {
	s := spread(t, changed(t,
		[]string{"store/a", "store/b", "store/c"},
		[]string{"store/a", "app/a", "web/a", "docs/a"},
	))
	want := Spread{Modules: s.Modules, Changes: 2, From: 1, To: 2, Within: 1, Widest: "c0001", WidestModules: 4}
	if s != want || !near(s.Modules, 2) { // the middle of 1 and 4, as a ratio
		t.Errorf("spread = %+v, want %+v with 2 modules", s, want)
	}
}

// Two files of one unit are one module, whatever folders they sit in.
func TestAUnitOnTheMapIsTheModule(t *testing.T) {
	m := changed(t, []string{"store/a", "store/deep/b"})
	if s := spread(t, m); !near(s.Modules, 2) {
		t.Errorf("by folder, spread = %v, want 2", s.Modules)
	}
	unit := facts.Unit("go", "example.com/acme/store")
	for _, p := range []facts.Part{
		{ID: unit, In: facts.Repository()}, {ID: facts.File("store/a"), In: unit}, {ID: facts.File("store/deep/b"), In: unit},
	} {
		if err := m.AddPart(p); err != nil {
			t.Fatal(err)
		}
	}
	if s := spread(t, m); !near(s.Modules, 1) {
		t.Errorf("by unit, spread = %v, want 1", s.Modules)
	}
}

func TestOneHugeChangeHardlyMovesTheSpread(t *testing.T) {
	var changes [][]string
	for range 99 {
		changes = append(changes, []string{"store/a", "app/a"})
	}
	var all []string
	for i := range 500 {
		all = append(all, fmt.Sprintf("m%03d/a", i))
	}
	s := spread(t, changed(t, append(changes, all)...))
	if s.Modules < 2 || s.Modules > 2.2 || s.WidestModules != 500 {
		t.Errorf("spread = %+v, want a little over 2 modules", s)
	}
}

func TestOnlyTheNewestChangesCount(t *testing.T) {
	var changes [][]string
	for range 50 {
		changes = append(changes, []string{"store/a", "app/a", "web/a"})
	}
	for range spreadChanges {
		changes = append(changes, []string{"store/a"})
	}
	s := spread(t, changed(t, changes...))
	if !near(s.Modules, 1) || s.Changes != spreadChanges || s.From != 51 || s.To != 250 {
		t.Errorf("spread = %+v, want 1 module over changes 51 to 250", s)
	}
}

func TestNoChangeHasNoSpread(t *testing.T) {
	if s, held := SpreadOf(changed(t)); held {
		t.Errorf("spread = %+v of no change", s)
	}
}

// A mass change says nothing of which modules belong together.
func TestSpreadPairsAreTheModulesThatChangeTogether(t *testing.T) {
	var mass []string
	for i := range massFiles + 1 {
		mass = append(mass, fmt.Sprintf("m%03d/a", i))
	}
	got := SpreadPairs(changed(t, mass,
		[]string{"app/a", "store/a", "store/b"},
		[]string{"app/b", "store/a"},
		[]string{"app/a", "web/a"},
		[]string{"web/a"},
	))
	dir := func(name string) facts.ID { return facts.Unit(Directory, name) }
	want := []ModulePair{{dir("app"), dir("store"), 2}, {dir("app"), dir("web"), 1}}
	if !slices.Equal(got, want) {
		t.Errorf("the pairs are %v, want %v", got, want)
	}
}
