// Package delta is the engine that compares two trees: it names every fact
// that is new, gone, or changed between them. It is the one comparison in
// Caliper. It works on maps alone, runs no git, and prints nothing.
package delta

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Pair is one thing before and after.
type Pair[F any] struct{ Was, Is F }

// Set is what became of the facts of one kind. A fact that is gone has the
// name it had, and any other the name it has now. Each list is in the order
// of the names.
type Set[F any] struct {
	New, Gone []F
	Changed   []Pair[F]
}

// Len is how many facts are new, gone, or changed.
func (s Set[F]) Len() int { return len(s.New) + len(s.Gone) + len(s.Changed) }

// Delta is every fact that is new, gone, or changed between two maps.
type Delta struct {
	// Moved are the parts whose name changed because a file was renamed.
	// Each keeps its facts, so the rename makes nothing else new or gone.
	Moved []Pair[facts.ID]
	// Parts changed when they belong to another part now.
	Parts    Set[facts.Part]
	Links    Set[facts.Link]
	Measures Set[facts.Measure]
	Findings Set[facts.Finding]
	Coverage Set[facts.Coverage]
	Owners   Set[facts.Owner]
	// Changes are commits. One is gone when its branch was left, or when no
	// file it touched is still there.
	Changes Set[facts.Change]
}

// Len is how many facts are new, gone, changed, or moved.
func (d Delta) Len() int {
	return len(d.Moved) + d.Parts.Len() + d.Links.Len() + d.Measures.Len() + d.Findings.Len() +
		d.Coverage.Len() + d.Owners.Len() + d.Changes.Len()
}

// Between compares a map, carried to the commit of another, with that other.
func Between(was *facts.Carried, is *facts.Map) Delta {
	d := Delta{
		Parts:    compare(was, is, (*facts.Map).Parts),
		Links:    compare(was, is, (*facts.Map).Links),
		Measures: compare(was, is, (*facts.Map).Measures),
		Findings: compare(was, is, (*facts.Map).Findings),
		Coverage: compare(was, is, (*facts.Map).Coverage),
		Owners:   compare(was, is, (*facts.Map).Owners),
		Changes:  compare(was, is, (*facts.Map).Changes),
	}
	for old, now := range was.Moved {
		d.Moved = append(d.Moved, Pair[facts.ID]{old, now})
	}
	slices.SortFunc(d.Moved, func(a, b Pair[facts.ID]) int { return cmp.Compare(a.Is.String(), b.Is.String()) })
	return d
}

// compare matches the facts of one kind by name. What went with a file that
// is gone is gone too, even where a new file took its name.
func compare[F interface{ Name() string }](was *facts.Carried, is *facts.Map, kind func(*facts.Map) []F) Set[F] {
	s := match(kind(was.Kept), kind(is), F.Name, F.Name, func(a, b F) bool { return reflect.DeepEqual(a, b) })
	s.Gone = append(s.Gone, kind(was.Lost)...)
	slices.SortStableFunc(s.Gone, func(a, b F) int { return cmp.Compare(a.Name(), b.Name()) })
	return s
}

// match pairs two lists by name, and keeps their order. then names one of
// the first as it is called now.
func match[F any](was, is []F, then, now func(F) string, same func(a, b F) bool) Set[F] {
	var s Set[F]
	before := make(map[string]F, len(was))
	for _, f := range was {
		before[then(f)] = f
	}
	for _, f := range is {
		name := now(f)
		old, held := before[name]
		switch {
		case !held:
			s.New = append(s.New, f)
		case !same(old, f):
			s.Changed = append(s.Changed, Pair[F]{old, f})
		}
		delete(before, name)
	}
	for _, f := range was {
		if _, left := before[then(f)]; left {
			s.Gone = append(s.Gone, f)
		}
	}
	return s
}
