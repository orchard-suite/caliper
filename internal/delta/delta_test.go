package delta

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/graph"
)

// tree is a made-up map: each file, by its path, with its lines and what it
// imports. Its unit is its directory.
type tree map[string]file

type file struct {
	lines   int
	imports []string
}

func (tr tree) facts(t *testing.T, commits ...string) *facts.Map {
	t.Helper()
	m := facts.New()
	must(t, m.AddPart(facts.Part{ID: facts.Repository()}))
	for path, f := range tr {
		dir, _, _ := strings.Cut(path, "/")
		unit, id := facts.Unit("made-up", dir), facts.File(path)
		must(t, m.AddPart(facts.Part{ID: unit, In: facts.Repository()}), m.AddPart(facts.Part{ID: id, In: unit}),
			m.AddMeasure(facts.Measure{Part: id, Kind: facts.KindLines, Value: float64(f.lines), Reader: "made-up"}))
		for _, to := range f.imports {
			must(t, m.AddPart(facts.Part{ID: facts.Unit("made-up", to)}), m.AddLink(facts.Link{From: id, To: facts.Unit("made-up", to), Kind: facts.Imports,
				Sources: []facts.Source{{Provenance: facts.Declared, Reader: "made-up"}}}))
		}
		for _, c := range commits {
			if commit, touched, _ := strings.Cut(c, ":"); touched == path {
				must(t, m.AddChange(facts.Change{Commit: commit, When: 1, Files: []facts.Touch{{File: id}}}))
			}
		}
	}
	return m
}

func must(t *testing.T, errs ...error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func names[F interface{ Name() string }](s Set[F]) string {
	var out []string
	for _, f := range s.New {
		out = append(out, "+"+f.Name())
	}
	for _, f := range s.Gone {
		out = append(out, "-"+f.Name())
	}
	for _, p := range s.Changed {
		out = append(out, "~"+p.Is.Name())
	}
	return strings.ReplaceAll(strings.Join(out, " | "), "\t", " ")
}

func carry(t *testing.T, m *facts.Map, renamed map[string]string, gone ...string) *facts.Carried {
	t.Helper()
	c, err := m.Follow(func(path string) (string, bool) {
		if slices.Contains(gone, path) {
			return "", false
		}
		if to, ok := renamed[path]; ok {
			return to, true
		}
		return path, true
	})
	must(t, err)
	return c
}

func TestEveryFactThatIsNewGoneOrChangedIsNamed(t *testing.T) {
	was := tree{
		"app/run.src":    {10, []string{"store", "log"}},
		"store/a.src":    {5, nil},
		"store/old.src":  {7, []string{"log"}},
		"web/page.src":   {3, []string{"store"}},
		"store/same.src": {1, []string{"app"}},
	}.facts(t, "c1:store/old.src", "c2:app/run.src")
	is := tree{
		"app/run.src":    {12, []string{"store", "web"}},
		"store/b.src":    {5, nil},                 // a.src, renamed
		"web/old.src":    {3, []string{"store"}},   // page.src, renamed
		"store/old.src":  {9, []string{"metrics"}}, // a new file under a gone one's name
		"store/same.src": {1, []string{"app"}},
	}.facts(t, "c2:app/run.src", "c3:store/old.src")
	carried := carry(t, was, map[string]string{"store/a.src": "store/b.src", "web/page.src": "web/old.src"}, "store/old.src")
	d := Between(carried, is)
	for _, c := range []struct{ what, got, want string }{
		{"moved", fmt.Sprint(d.Moved), "[{file:store/a.src file:store/b.src} {file:web/page.src file:web/old.src}]"},
		{"parts", names(d.Parts), "+file:store/old.src | +unit:made-up:metrics | -file:store/old.src | -unit:made-up:log"},
		{"links", names(d.Links), "+file:app/run.src imports unit:made-up:web | +file:store/old.src imports unit:made-up:metrics" +
			" | -file:app/run.src imports unit:made-up:log | -file:store/old.src imports unit:made-up:log"},
		{"measures", names(d.Measures), "+file:store/old.src lines | -file:store/old.src lines | ~file:app/run.src lines"},
		{"commits", names(d.Changes), "+c3 | -c1"},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, c.got, c.want)
		}
	}
	if d.Measures.Changed[0].Was.Value != 10 || d.Measures.Changed[0].Is.Value != 12 {
		t.Errorf("the lines went %v", d.Measures.Changed)
	}
	if d.Len() != 2+4+4+3+2 {
		t.Errorf("%d facts differ", d.Len())
	}

	// app and store used each other before; now the ring is wider.
	g := func(m *facts.Map) (*graph.Graph, []graph.Cycle) {
		g := graph.Of(m, facts.GrainUnit)
		return g, g.Layers().Cycles
	}
	before, old := g(was)
	after, now := g(is)
	l := Layouts(carried, before, after, old, now)
	if len(l.Edges.New) != 1 || l.Edges.New[0].To.Path() != "web" || len(l.Edges.Gone) != 0 || l.Parts.Len() != 0 {
		t.Errorf("edges = %+v, parts = %+v", l.Edges, l.Parts)
	}
	if c := l.Cycles; len(c.New)+len(c.Gone) != 0 || len(c.Changed) != 1 || len(c.Changed[0].Left) != 0 ||
		len(c.Changed[0].Joined) != 1 || c.Changed[0].Joined[0].Path() != "web" {
		t.Errorf("cycles = %+v", l.Cycles)
	}
}

func TestATreeDiffersFromItselfInNothing(t *testing.T) {
	tr := tree{"a/a.src": {1, []string{"b"}}, "b/b.src": {2, []string{"a"}}}
	was, is := tr.facts(t, "c1:a/a.src"), tr.facts(t, "c1:a/a.src")
	if d := Between(carry(t, was, nil), is); d.Len() != 0 {
		t.Errorf("differs in %+v", d)
	}
}

// Among files, a cycle whose files were only renamed is the same cycle.
func TestARenamedCycleIsTheSameOne(t *testing.T) {
	ring := func(a, b string) *facts.Map {
		m := tree{a: {1, nil}, b: {1, nil}}.facts(t)
		for _, ends := range [][2]string{{a, b}, {b, a}} {
			must(t, m.AddLink(facts.Link{From: facts.File(ends[0]), To: facts.File(ends[1]), Kind: facts.Imports,
				Sources: []facts.Source{{Provenance: facts.Declared, Reader: "made-up"}}}))
		}
		return m
	}
	was, is := ring("a/a.src", "a/b.src"), ring("z/a.src", "a/b.src")
	carried := carry(t, was, map[string]string{"a/a.src": "z/a.src"})
	before, after := graph.Of(was, facts.GrainFile), graph.Of(is, facts.GrainFile)
	l := Layouts(carried, before, after, before.Layers().Cycles, after.Layers().Cycles)
	if n := len(l.Cycles.New) + len(l.Cycles.Gone) + len(l.Cycles.Changed) + l.Edges.Len() + l.Parts.Len(); n != 0 || len(after.Layers().Cycles) != 1 {
		t.Errorf("layouts differ in %d: %+v", n, l)
	}
}
