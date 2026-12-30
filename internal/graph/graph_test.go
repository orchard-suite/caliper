package graph

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

// made is a map of made-up units, each with one file for each use it has. A
// use is "a>b", and "a>b*3" is one three files make.
func made(t *testing.T, uses ...string) *facts.Map {
	t.Helper()
	m := facts.New()
	must(t, m.AddPart(facts.Part{ID: facts.Repository()}))
	unit := func(name string) facts.ID {
		id := facts.Unit("made-up", name)
		must(t, m.AddPart(facts.Part{ID: id, In: facts.Repository()}))
		return id
	}
	for _, use := range uses {
		ends, times, _ := strings.Cut(use, "*")
		from, to, linked := strings.Cut(ends, ">")
		n := 1
		if times != "" {
			_, err := fmt.Sscan(times, &n)
			must(t, err)
		}
		a := unit(from)
		if !linked {
			continue
		}
		b := unit(to)
		for i := range n {
			file := facts.File(fmt.Sprintf("%s/to-%s-%d.src", from, to, i))
			must(t, m.AddPart(facts.Part{ID: file, In: a}), link(m, file, b))
		}
	}
	return m
}

func link(m *facts.Map, from, to facts.ID) error {
	return m.AddLink(facts.Link{From: from, To: to, Kind: facts.Imports,
		Sources: []facts.Source{{Provenance: facts.Declared, Reader: "made-up"}}})
}

func must(t *testing.T, errs ...error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func arrows(edges []Edge) string {
	var out []string
	for _, e := range edges {
		out = append(out, fmt.Sprintf("%s>%s*%d", e.From.Path(), e.To.Path(), len(e.Links)))
	}
	return strings.Join(out, " ")
}

func layers(l Layers) string {
	var out []string
	for id, n := range l.Of {
		out = append(out, fmt.Sprintf("%d%s", n, id.Path()))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func TestLayersCyclesAndTheCheapestCut(t *testing.T) {
	for _, c := range []struct {
		name         string
		uses         []string
		layers, cuts string
		cycles       []int // how many parts each holds
	}{
		{"no cycle", []string{"app>store", "app>web", "web>store", "alone"}, "1alone 1store 2web 3app", "", nil},
		{"the lighter way back is cut", []string{"a>b*3", "b>a"}, "1b 2a", "b>a*1", []int{2}},
		{"one link of a ring", []string{"a>b*2", "b>c*2", "c>a", "top>a", "c>base"}, "1base 2c 3b 4a 5top", "c>a*1", []int{3}},
		// Cutting b>c, which both rings go through, is cheaper than one of each.
		{"two rings share a link", []string{"b>c*3", "c>a*2", "a>b*9", "c>d*2", "d>b*9"}, "1b 2a 2d 3c", "b>c*3", []int{4}},
		{"two cycles, the biggest first", []string{"x>y", "y>x*2", "a>b*2", "b>c*2", "c>a", "a>x"}, "1c 1x 2b 2y 3a", "c>a*1 x>y*1", []int{3, 2}},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := Of(made(t, c.uses...), facts.GrainUnit)
			l := g.Layers()
			if got := layers(l); got != c.layers {
				t.Errorf("layers = %s, want %s", got, c.layers)
			}
			if got := arrows(l.Up()); got != c.cuts {
				t.Errorf("cut = %s, want %s", got, c.cuts)
			}
			var sizes []int
			for _, cycle := range l.Cycles {
				sizes = append(sizes, len(cycle.Parts))
				if !cycle.Cheapest {
					t.Error("a small cycle's cut is not proven the cheapest")
				}
			}
			if !slices.Equal(sizes, c.cycles) {
				t.Errorf("cycles of %v parts, want %v", sizes, c.cycles)
			}
		})
	}
}

// random makes a graph of n parts with about that many uses for each.
func random(t *testing.T, r *rand.Rand, n, each int) *Graph {
	var uses []string
	for a := range n {
		for range each {
			if b := r.IntN(n); a != b {
				uses = append(uses, fmt.Sprintf("p%02d>p%02d*%d", a, b, 1+r.IntN(4)))
			}
		}
	}
	return Of(made(t, uses...), facts.GrainUnit)
}

// Whatever the graph, the edges that point up are exactly the ones cut, and
// without them no cycle is left.
func TestOnlyWhatIsCutPointsUp(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 60 {
		g := random(t, r, 4+i, 2)
		l := g.Layers()
		up := map[[2]facts.ID]bool{}
		for _, e := range l.Up() {
			up[[2]facts.ID{e.From, e.To}] = true
		}
		for _, e := range g.Edges {
			if points := l.Of[e.From] <= l.Of[e.To]; points != up[[2]facts.ID{e.From, e.To}] {
				t.Fatalf("graph %d: %s sits in layer %d and uses %s in %d, and cut = %v",
					i, e.From, l.Of[e.From], e.To, l.Of[e.To], !points)
			}
		}
		again := g.Layers()
		if arrows(again.Up()) != arrows(l.Up()) || layers(again) != layers(l) {
			t.Fatalf("graph %d has two answers", i)
		}
	}
}

// The cheapest cut is held to every order of a small group, and the cut for
// a big one to the cheapest: never less, which would leave a cycle.
func TestTheCheapestCutIsTheCheapest(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	cost := func(uses []map[int]int, order []int) (total int) {
		for i, low := range order {
			for _, high := range order[i+1:] {
				total += uses[low][high]
			}
		}
		return total
	}
	extra := 0
	for range 200 {
		uses := make([]map[int]int, 6)
		for a := range uses {
			uses[a] = map[int]int{}
			for b := range uses {
				if a != b && r.IntN(3) == 0 {
					uses[a][b] = 1 + r.IntN(5)
				}
			}
		}
		least := cost(uses, []int{0, 1, 2, 3, 4, 5})
		var try func(order []int, left []int)
		try = func(order, left []int) {
			if len(left) == 0 {
				least = min(least, cost(uses, order))
			}
			for i, v := range left {
				try(append(slices.Clone(order), v), slices.Delete(slices.Clone(left), i, i+1))
			}
		}
		try(nil, []int{0, 1, 2, 3, 4, 5})
		if got := cost(uses, bestOrder(uses)); got != least {
			t.Fatalf("the best order costs %d, and one costs %d: %v", got, least, uses)
		}
		good := cost(uses, goodOrder(uses))
		if good < least {
			t.Fatalf("a good order costs %d, less than the least, %d", good, least)
		}
		extra += good - least
	}
	if extra > 60 {
		t.Errorf("200 good orders cost %d more than the best ones", extra)
	}
}

func TestALargeCycleSaysItsCutIsNotProven(t *testing.T) {
	var uses []string
	for i := range exactParts + 1 {
		uses = append(uses, fmt.Sprintf("p%02d>p%02d*2", i, (i+1)%(exactParts+1)))
	}
	uses = append(uses, "p03>p02")
	l := Of(made(t, uses...), facts.GrainUnit).Layers()
	if len(l.Cycles) != 1 || l.Cycles[0].Cheapest || arrows(l.Up()) != "p02>p03*2" {
		t.Errorf("cycles = %d, cut = %s", len(l.Cycles), arrows(l.Up()))
	}
}

func TestAGraphSaysWhatItLeavesOut(t *testing.T) {
	m := made(t, "a>b", "b")
	b, outside := facts.Unit("made-up", "b"), facts.Unit("made-up", "far.example.com/x")
	test, loose := facts.File("b/b_test.src"), facts.File("docs/read.me")
	must(t,
		m.AddPart(facts.Part{ID: outside}),
		m.AddPart(facts.Part{ID: test, In: b}),
		m.AddPart(facts.Part{ID: loose, In: facts.Repository()}),
		m.AddMeasure(facts.Measure{Part: test, Kind: facts.KindTest, Value: 1, Reader: "made-up"}),
		link(m, test, facts.Unit("made-up", "a")),
		link(m, facts.File("a/to-b-0.src"), outside),
		m.AddLink(facts.Link{From: loose, To: test, Kind: facts.ChangesWith, Sources: []facts.Source{{Provenance: facts.Resolved, Reader: "made-up"}}}),
	)
	g := Of(m, facts.GrainUnit)
	if arrows(g.Edges) != "a>b*1" || g.Tests != 1 || g.Coarse != 0 || !slices.Equal(g.Outside, []facts.ID{outside}) {
		t.Errorf("edges %s, tests %d, coarse %d, outside %v", arrows(g.Edges), g.Tests, g.Coarse, g.Outside)
	}
	if len(g.Parts) != 3 || g.Parts[0].Path() != "docs" {
		t.Errorf("parts = %v, want the two units and the directory", g.Parts)
	}
	if g := Of(m, facts.GrainFile); len(g.Parts) != 3 || len(g.Edges) != 0 || g.Coarse != 1 {
		t.Errorf("among files: %d parts, %d edges, %d too big", len(g.Parts), len(g.Edges), g.Coarse)
	}
}
