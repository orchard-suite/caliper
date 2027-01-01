package delta

import (
	"slices"
	"sync"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/graph"
	"github.com/orchard-suite/caliper/internal/laws"
)

// Tree is a repository at one commit: its map, and the laws it keeps there,
// which are nil where it keeps none.
type Tree struct {
	Map  *facts.Map
	Laws *laws.File
}

// Effect is what a change does to a repository's structure.
type Effect struct {
	// Laws is what it does to each law kept after it, in the file's order.
	Laws []Law
	// Cycles are what becomes of the cycles between modules.
	Cycles Cycles
}

// Law is how the code stands against one law after a change, and what the
// change has to do with that.
type Law struct {
	laws.Result
	// New are the breaks the change makes. Standing are the ones that were
	// there before it, and Ended the ones it ends, by the names they had.
	New, Standing, Ended []laws.Break
	// First are the law's checkers that looked at this tree, and of which
	// nothing is known before it. What they find is standing: nobody can say
	// the change made it.
	First []string
}

// Effects answers what the change from one tree to another does. carried is
// the first tree's map, carried to the second.
func Effects(carried *facts.Carried, was, is Tree) Effect {
	var e Effect
	// Judging and laying out only read the maps, so all of it runs at once.
	var working sync.WaitGroup
	if is.Laws != nil {
		working.Go(func() { e.Laws = lawsOf(carried, was, is) })
	}
	var before, after *graph.Graph
	var had, has []graph.Cycle
	lay := func(m *facts.Map, g **graph.Graph, cycles *[]graph.Cycle) {
		*g = graph.Of(m, facts.GrainUnit)
		*cycles = (*g).Layers().Cycles
	}
	working.Go(func() { lay(was.Map, &before, &had) })
	working.Go(func() { lay(is.Map, &after, &has) })
	working.Wait()
	e.Cycles = Layouts(carried, before, after, had, has).Cycles
	return e
}

// lawsOf sorts the breaks of today's laws into new ones and old ones. The
// old tree is judged under the names its files had then: a file that moved
// to where a law binds it breaks that law anew, with not a line in it
// changed. A break is old when today's laws find it there, or when that
// tree's own law of the same name did, as when a folder moved and the law
// that names it followed.
func lawsOf(carried *facts.Carried, was, is Tree) []Law {
	now := func(b laws.Break) string {
		if b.Found() {
			part, held := carried.Now(b.Finding.Part)
			if !held {
				return "gone:" + b.Name()
			}
			b.Finding.Part = part
			return b.Name()
		}
		from, held := carried.Now(b.Link.From)
		to, also := carried.Now(b.Link.To)
		if !held || !also {
			return "gone:" + b.Name()
		}
		b.Link.From, b.Link.To = from, to
		return b.Name()
	}
	own := map[string]bool{}
	if was.Laws != nil && !was.Laws.Same(is.Laws) {
		for _, r := range was.Laws.Judge(was.Map) {
			for _, b := range r.Breaks {
				own[now(b)] = true
			}
		}
	}
	var before, after []laws.Result
	var judging sync.WaitGroup
	judging.Go(func() { before = is.Laws.Judge(was.Map) })
	judging.Go(func() { after = is.Laws.Judge(is.Map) })
	judging.Wait()
	out := make([]Law, len(after))
	for i, r := range after {
		s := match(before[i].Breaks, r.Breaks, now, laws.Break.Name, always)
		out[i] = Law{Result: r, Ended: s.Gone}
		for _, d := range before[i].Doubts {
			if d.Why == laws.NeverRan && !slices.Contains(r.Doubts, d) {
				out[i].First = append(out[i].First, d.Part)
			}
		}
		fresh := map[string]bool{}
		for _, b := range s.New {
			fresh[b.Name()] = !own[b.Name()] && !(b.Found() && slices.Contains(out[i].First, b.Finding.Checker))
		}
		for _, b := range r.Breaks {
			if fresh[b.Name()] {
				out[i].New = append(out[i].New, b)
			} else {
				out[i].Standing = append(out[i].Standing, b)
			}
		}
	}
	return out
}
