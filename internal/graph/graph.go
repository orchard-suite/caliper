// Package graph is the engine that answers from which part uses which: the
// layout of a repository at one size of part, its cycles, the cheapest links
// to cut, and the order of its layers. It works on a map alone, runs no git,
// and prints nothing.
package graph

import (
	"cmp"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
)

// Edge says one part uses another.
type Edge struct {
	From, To facts.ID
	// Links are the links on the map that say so. How many there are is what
	// it costs to cut the edge.
	Links []facts.Link
}

// Graph is the parts of one size a repository holds, and which uses which.
type Graph struct {
	// Parts are in the order of their names, and so are Edges.
	Parts []facts.ID
	Edges []Edge
	// Tests is how many links were set aside because a test file makes them:
	// a test may use what uses the part it tests, and that is no cycle.
	Tests int
	// Coarse is how many links name a part too big to have a place at this
	// size, such as a file's import of a whole package among files.
	Coarse int
	// Outside is each part the code uses and the repository does not hold.
	Outside []facts.ID
}

// Of answers the graph at a grain. A link counts for the parts its ends are
// in, and one inside a part is not an edge. At the grain of units, a file no
// reader put in a unit is in its directory, as it is for every other count
// of modules.
func Of(m *facts.Map, grain facts.Grain) *Graph {
	g := &Graph{}
	place := places(m, grain)
	parts := map[facts.ID]bool{}
	for _, p := range m.Parts() {
		if at, ok := place(p.ID); ok && held(p) {
			parts[at] = true
		}
	}
	for id := range parts {
		g.Parts = append(g.Parts, id)
	}
	slices.SortFunc(g.Parts, byName)

	tests := m.Tests()
	edges, outside := map[[2]facts.ID]*Edge{}, map[facts.ID]bool{}
	for _, l := range m.Links() {
		if l.Kind.Mutual() {
			continue
		}
		if to, _ := m.Part(l.To); !held(to) {
			outside[l.To] = true
			continue
		}
		if from := m.Holder(l.From); from.Grain() == facts.GrainUnit {
			// Another repository may use this one, and has no place in its layout.
			if p, _ := m.Part(from); !held(p) {
				continue
			}
		}
		if tests[fileOf(m, l.From)] {
			g.Tests++
			continue
		}
		from, ok1 := place(l.From)
		to, ok2 := place(l.To)
		if !ok1 || !ok2 {
			g.Coarse++
			continue
		}
		if from == to {
			continue
		}
		ends := [2]facts.ID{from, to}
		if edges[ends] == nil {
			edges[ends] = &Edge{From: from, To: to}
		}
		edges[ends].Links = append(edges[ends].Links, l)
	}
	for _, e := range edges {
		g.Edges = append(g.Edges, *e)
	}
	slices.SortFunc(g.Edges, func(a, b Edge) int { return cmp.Or(byName(a.From, b.From), byName(a.To, b.To)) })
	for id := range outside {
		g.Outside = append(g.Outside, id)
	}
	slices.SortFunc(g.Outside, byName)
	return g
}

// held says the repository holds the part, and does not only use it.
func held(p facts.Part) bool { return p.ID.Grain() == facts.GrainRepository || !p.In.IsZero() }

// places answers, for any part, the part of the grain it is in. It is false
// for one that is bigger than the grain.
func places(m *facts.Map, grain facts.Grain) func(facts.ID) (facts.ID, bool) {
	var modules map[facts.ID]facts.ID
	if grain == facts.GrainUnit {
		modules = history.Modules(m)
	}
	return func(id facts.ID) (facts.ID, bool) {
		for !id.IsZero() {
			if id.Grain() == grain {
				return id, true
			}
			if module, ok := modules[id]; ok {
				return module, true
			}
			p, _ := m.Part(id)
			id = p.In
		}
		return facts.ID{}, false
	}
}

// fileOf is the file a part is, or is in, and nothing for a bigger part.
func fileOf(m *facts.Map, id facts.ID) facts.ID {
	for !id.IsZero() && id.Grain() != facts.GrainFile {
		p, _ := m.Part(id)
		id = p.In
	}
	return id
}

func byName(a, b facts.ID) int { return cmp.Compare(a.String(), b.String()) }
