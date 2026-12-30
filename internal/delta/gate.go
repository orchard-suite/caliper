package delta

import (
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/laws"
)

// Gate is what a gate asks of a change: the breaks that were not on the tree
// it lands on, the laws with more breaks than they may have, and the parts it
// touched past its plan.
type Gate struct {
	// Laws is how the change stands against each law kept after it.
	Laws []Held
	// Edited are the laws the change edited or took away, each with the new
	// breaks the edit would hide. A change is judged by the law it met too, or
	// it could pass any law by changing it.
	Edited []Law
	// Reach is how the change stands against its plan, and nil when it has
	// none.
	Reach *Reach
}

// Held is a law, and the most breaks of it a change may leave.
type Held struct {
	Law
	// Limit is the lower of the law's ceiling and how many breaks the tree
	// the change lands on had, so it falls with nobody editing the law.
	Limit int
}

// Over says the law has more breaks than it may, whoever made them.
func (h Held) Over() bool { return len(h.New) == 0 && len(h.Breaks) > h.Limit }

// Stops says the change may not land.
func (g Gate) Stops() bool {
	return len(g.Edited) > 0 || g.Reach != nil && len(g.Reach.Past) > 0 || slices.ContainsFunc(g.Laws, func(h Held) bool { return len(h.New) > 0 || h.Over() })
}

// AtGate judges the change from the tree it lands on to another. carried is
// the first tree's map, carried to the second. plan is nil for a change that
// has none.
func AtGate(carried *facts.Carried, was, is Tree, plan *Plan) Gate {
	var g Gate
	if plan != nil {
		g.Reach = reach(was.Map, is.Map, *plan)
	}
	ceilings := map[string]*int{}
	if was.Laws != nil {
		for _, l := range was.Laws.Laws {
			ceilings[l.Name] = l.Ceiling
		}
	}
	found := map[string]bool{}
	if is.Laws != nil {
		for _, l := range lawsOf(carried, was, is) {
			h := Held{l, len(l.Standing) + len(l.Ended)}
			// A change that raises a ceiling is held to the one it met.
			for _, ceiling := range []*int{l.Law.Ceiling, ceilings[l.Law.Name]} {
				if ceiling != nil {
					h.Limit = min(h.Limit, *ceiling)
				}
			}
			for _, b := range l.New {
				found[b.Name()] = true
			}
			g.Laws = append(g.Laws, h)
		}
	}
	if was.Laws == nil || was.Laws.Same(is.Laws) {
		return g
	}
	for _, l := range lawsOf(carried, was, Tree{is.Map, was.Laws.Joined(is.Laws)}) {
		l.New = slices.DeleteFunc(l.New, func(b laws.Break) bool { return found[b.Name()] })
		if len(l.New) > 0 {
			g.Edited = append(g.Edited, l)
		}
	}
	return g
}
