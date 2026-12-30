package history

import (
	"fmt"
	"slices"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

// made is a map under construction. Each change it is given is a new commit.
type made struct {
	*facts.Map
	t *testing.T
	n int
}

func newMap(t *testing.T, files ...string) *made {
	t.Helper()
	m := &made{Map: facts.New(), t: t}
	m.must(m.AddPart(facts.Part{ID: facts.Repository()}))
	for _, f := range files {
		m.must(m.AddPart(facts.Part{ID: facts.File(f), In: facts.Repository()}))
	}
	return m
}

func (m *made) must(err error) {
	m.t.Helper()
	if err != nil {
		m.t.Fatal(err)
	}
}

// unit puts files in a unit.
func (m *made) unit(name string, files ...string) facts.ID {
	m.t.Helper()
	u := facts.Unit("made-up", name)
	m.must(m.AddPart(facts.Part{ID: u, In: facts.Repository()}))
	for _, f := range files {
		m.must(m.AddPart(facts.Part{ID: facts.File(f), In: u}))
	}
	return u
}

func (m *made) link(from facts.ID, kind facts.LinkKind, to facts.ID) {
	m.t.Helper()
	m.must(m.AddLink(facts.Link{From: from, To: to, Kind: kind,
		Sources: []facts.Source{{Provenance: facts.Declared, Reader: "made-up"}}}))
}

func (m *made) change(times int, touched ...facts.Touch) {
	m.t.Helper()
	for range times {
		m.n++
		m.must(m.AddChange(facts.Change{Commit: fmt.Sprintf("%04d", m.n), Files: touched}))
	}
}

func touch(files ...string) []facts.Touch {
	var out []facts.Touch
	for _, f := range files {
		out = append(out, facts.Touch{File: facts.File(f)})
	}
	return out
}

func pair(a, b string, both, either int) Pair {
	return Pair{facts.File(a), facts.File(b), both, either}
}

func hidden(t *testing.T, m *made, want ...Pair) Ties {
	t.Helper()
	m.must(m.Check())
	got := Together(m.Map)
	if !slices.Equal(got.Hidden, want) {
		t.Errorf("hidden pairs = %v, want %v", got.Hidden, want)
	}
	return got
}

func TestFilesThatOftenChangeTogetherArePairs(t *testing.T) {
	m := newMap(t, "a", "b", "c", "d", "e", "f")
	m.change(6, touch("a", "b")...)
	m.change(5, touch("c", "d")...)
	m.change(3, touch("c")...)
	m.change(2, touch("d")...) // Half of the 10 that touched either.
	m.change(4, touch("e", "f")...)
	got := hidden(t, m, pair("a", "b", 6, 6), pair("c", "d", 5, 10))
	if len(got.Linked) != 0 || got.Links {
		t.Errorf("a map with no links says %+v", got)
	}
	m.change(1, touch("c")...)
	m.change(1, touch("e", "f")...)
	hidden(t, m, pair("a", "b", 6, 6), pair("e", "f", 5, 5))
}

func TestAPairWithALinkIsLeftOut(t *testing.T) {
	a, b := facts.File("a"), facts.File("b")
	for name, tie := range map[string]func(*made){
		"one file imports the other":    func(m *made) { m.link(a, facts.Imports, b) },
		"the other imports the one":     func(m *made) { m.link(b, facts.Imports, a) },
		"one is a copy of the other":    func(m *made) { m.link(a, facts.CopyOf, b) },
		"their units import each other": func(m *made) { m.link(m.unit("x", "a"), facts.Imports, m.unit("y", "b")) },
		"a file near one imports the other's unit": func(m *made) {
			m.unit("x", "a", "e")
			m.link(facts.File("e"), facts.Imports, m.unit("y", "b"))
		},
		"a file near one imports one near the other": func(m *made) {
			m.unit("x", "a", "e")
			m.unit("y", "b", "f")
			m.link(facts.File("e"), facts.Imports, facts.File("f"))
		},
		"a file reads the other's unit":   func(m *made) { m.link(a, facts.Reads, m.unit("y", "b")) },
		"both are files of the same unit": func(m *made) { m.unit("x", "a", "b"); m.link(a, facts.Imports, facts.File("c")) },
		"a symbol calls the other's": func(m *made) {
			f, g := facts.SymbolIn("a", "f"), facts.Symbol("g")
			m.must(m.AddPart(facts.Part{ID: f, In: a}))
			m.must(m.AddPart(facts.Part{ID: g, In: b}))
			m.link(f, facts.Calls, g)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMap(t, "a", "b", "c", "d", "e", "f")
			m.change(5, touch("a", "b")...)
			m.change(5, touch("c", "d")...)
			hidden(t, m, pair("a", "b", 5, 5), pair("c", "d", 5, 5))
			tie(m)
			if got := hidden(t, m, pair("c", "d", 5, 5)); !slices.Equal(got.Linked, []Pair{pair("a", "b", 5, 5)}) || !got.Links {
				t.Errorf("one pair has a link, and it says %+v", got)
			}
		})
	}
}

func TestOneFilesPairs(t *testing.T) {
	m := newMap(t, "a", "b", "c", "d")
	m.change(5, touch("a", "b", "c")...)
	m.change(5, touch("d")...)
	m.link(facts.File("b"), facts.Imports, facts.File("c"))
	got := Together(m.Map).Of(facts.File("c"))
	if !slices.Equal(got.Hidden, []Pair{pair("a", "c", 5, 5)}) || !slices.Equal(got.Linked, []Pair{pair("b", "c", 5, 5)}) {
		t.Errorf("c's pairs = %+v", got)
	}
	if other, in := got.Hidden[0].Other(facts.File("c")); !in || other != facts.File("a") {
		t.Errorf("c changes with %v", other)
	}
	if got := Together(m.Map).Of(facts.File("d")); len(got.Hidden)+len(got.Linked) != 0 {
		t.Errorf("d changes alone, and has %+v", got)
	}
}

func TestChangingTogetherIsNoLinkOfItsOwn(t *testing.T) {
	m := newMap(t, "a", "b")
	m.change(5, touch("a", "b")...)
	m.link(facts.File("a"), facts.ChangesWith, facts.File("b"))
	if got := hidden(t, m, pair("a", "b", 5, 5)); got.Links {
		t.Error("it took changing together for a link read from code")
	}
}

func TestMassChangesAndMovesPairNothing(t *testing.T) {
	all := []string{"a", "b"}
	for i := range massFiles - 1 {
		all = append(all, fmt.Sprintf("other/%02d", i))
	}
	m := newMap(t, all...)
	m.change(5, touch(all...)...)
	moved := touch("a", "b")
	for i := range moved {
		moved[i].From = facts.File("old/" + moved[i].File.Path())
	}
	m.change(5, moved...)
	hidden(t, m)
	m.change(5, touch("a", "b")...)
	hidden(t, m, pair("a", "b", 5, 5))
}

func TestInAWideUnitOnlyALinkExplainsAPair(t *testing.T) {
	m := newMap(t, "a", "b", "c", "d", "e", "f", "g")
	one, two := facts.Unit("npm", "one"), facts.Unit("npm", "two")
	for unit, files := range map[facts.ID][]string{one: {"a", "b", "c", "d"}, two: {"e", "f", "g"}} {
		m.must(m.AddPart(facts.Part{ID: unit, In: facts.Repository()}))
		for _, f := range files {
			m.must(m.AddPart(facts.Part{ID: facts.File(f), In: unit}))
		}
	}
	m.link(facts.File("a"), facts.Imports, facts.File("b"))
	m.link(facts.File("a"), facts.Imports, facts.File("e"))
	m.link(facts.File("d"), facts.Imports, two)
	m.change(9, touch("a", "b")...)
	m.change(8, touch("c", "g")...) // Their units are linked, and they are not.
	m.change(7, touch("d", "f")...) // One imports all that the other is in.
	hidden(t, m, pair("c", "g", 8, 8))
	m.change(20, touch("b", "c")...)
	hidden(t, m, pair("b", "c", 20, 37))
}
