package delta

import (
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/graph"
)

// Layout is what became of a repository's layout at one size of part. A
// part, an edge, or a cycle is only new or gone here: that more or fewer
// links make an edge is a matter of the links.
type Layout struct {
	Parts Set[facts.ID]
	Edges Set[graph.Edge]
	// Cycles are the same when they hold the same parts.
	Cycles Cycles
}

// Cycles is what became of a layout's cycles.
type Cycles struct {
	New, Gone []graph.Cycle
	Changed   []CycleChange
}

// CycleChange is a cycle that parts joined or left. Cycles never share a
// part, so one that holds a part of an old cycle is that cycle, changed.
// Where several old ones grew into one, it is the one it shares most with,
// and the others are gone.
type CycleChange struct {
	Was, Is graph.Cycle
	Joined  []facts.ID
	Left    []facts.ID // by the names they had
}

// Layouts compares two graphs of one grain and their cycles. was is of the
// map before it was carried, so a part that is gone since is still on it.
func Layouts(carried *facts.Carried, was, is *graph.Graph, before, after []graph.Cycle) Layout {
	// A part goes by the name it has now. One that is gone goes by a name no
	// part has.
	then := func(id facts.ID) string {
		now, held := carried.Now(id)
		if !held {
			return "gone:" + id.String()
		}
		return now.String()
	}
	return Layout{
		Parts:  match(was.Parts, is.Parts, then, facts.ID.String, always),
		Edges:  match(was.Edges, is.Edges, edgeName(then), edgeName(facts.ID.String), always),
		Cycles: cycles(match(before, after, cycleName(then), cycleName(facts.ID.String), always), then),
	}
}

func always[F any](F, F) bool { return true }

// cycles finds the new cycles that are old ones changed.
func cycles(s Set[graph.Cycle], then func(facts.ID) string) Cycles {
	c := Cycles{Gone: s.Gone}
	for _, is := range s.New {
		in := map[string]bool{}
		for _, id := range is.Parts {
			in[id.String()] = true
		}
		most, at := 0, -1
		for i, was := range c.Gone {
			shared := 0
			for _, id := range was.Parts {
				if in[then(id)] {
					shared++
				}
			}
			if shared > most {
				most, at = shared, i
			}
		}
		if at < 0 {
			c.New = append(c.New, is)
			continue
		}
		was := c.Gone[at]
		c.Gone = slices.Delete(slices.Clone(c.Gone), at, at+1)
		parts := match(was.Parts, is.Parts, then, facts.ID.String, always)
		c.Changed = append(c.Changed, CycleChange{Was: was, Is: is, Joined: parts.New, Left: parts.Gone})
	}
	return c
}

func edgeName(name func(facts.ID) string) func(graph.Edge) string {
	return func(e graph.Edge) string { return name(e.From) + "\t" + name(e.To) }
}

func cycleName(name func(facts.ID) string) func(graph.Cycle) string {
	return func(c graph.Cycle) string {
		names := make([]string, len(c.Parts))
		for i, id := range c.Parts {
			names[i] = name(id)
		}
		slices.Sort(names)
		return strings.Join(names, "\t")
	}
}
