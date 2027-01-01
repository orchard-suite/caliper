package history

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
)

// spreadChanges is how many changes the spread is read from: the newest
// ones. A change names only the files still there, so an old one looks
// smaller than it was, and a mean over a whole history hardly moves when the
// structure does. It is part of what the number means, so it is the same for
// every repository and at every commit.
const spreadChanges = 200

// Spread is how far a typical change spreads across a repository's modules.
type Spread struct {
	// Modules is how many modules a typical change touches: the geometric
	// mean over the changes. Every change counts, and one that touched
	// hundreds of modules hardly moves it, so no change has to be left out as
	// too big.
	Modules float64
	// Changes is how many changes it was read from, and From and To are when
	// the oldest and the newest of them were made, in seconds since 1970
	// began.
	Changes  int
	From, To int64
	// Within is how many of the changes stayed in one module.
	Within int
	// Widest is the change that touched the most modules, and WidestModules
	// is how many. The newest stands where several did.
	Widest        string
	WidestModules int
}

// SpreadOf measures the spread at the map's commit. It is false when the map
// holds no change.
func SpreadOf(m *facts.Map) (Spread, bool) {
	changes := newest(m)
	if len(changes) == 0 {
		return Spread{}, false
	}
	module := Modules(m)
	s := Spread{Changes: len(changes), From: changes[len(changes)-1].When, To: changes[0].When}
	var logs float64
	for _, c := range changes {
		touched := map[facts.ID]bool{}
		for _, f := range c.Files {
			touched[module[f.File]] = true
		}
		n := len(touched)
		logs += math.Log(float64(n))
		if n == 1 {
			s.Within++
		}
		if n > s.WidestModules {
			s.Widest, s.WidestModules = c.Commit, n
		}
	}
	s.Modules = math.Exp(logs / float64(len(changes)))
	return s, true
}

// newest answers the changes the spread is read from, the newest first.
func newest(m *facts.Map) []facts.Change {
	changes := m.Changes()
	slices.SortFunc(changes, func(a, b facts.Change) int {
		return cmp.Or(cmp.Compare(b.When, a.When), cmp.Compare(a.Commit, b.Commit))
	})
	return changes[:min(spreadChanges, len(changes))]
}

// ModulePair is two modules, and how many changes touched both.
type ModulePair struct {
	A, B facts.ID
	Both int
}

// SpreadPairs answers the modules the changes behind the spread touched
// together, the most often first. A mass change pairs none, and neither does
// a rename, as it is for two files.
func SpreadPairs(m *facts.Map) []ModulePair {
	module := Modules(m)
	both := map[[2]facts.ID]int{}
	for _, c := range newest(m) {
		touched := map[facts.ID]bool{}
		for _, f := range worked(c) {
			touched[module[f]] = true
		}
		names := slices.SortedFunc(maps.Keys(touched), byName)
		for i, a := range names {
			for _, b := range names[i+1:] {
				both[[2]facts.ID{a, b}]++
			}
		}
	}
	pairs := make([]ModulePair, 0, len(both))
	for ends, n := range both {
		pairs = append(pairs, ModulePair{ends[0], ends[1], n})
	}
	slices.SortFunc(pairs, func(a, b ModulePair) int {
		return cmp.Or(cmp.Compare(b.Both, a.Both), byName(a.A, b.A), byName(a.B, b.B))
	})
	return pairs
}

func byName(a, b facts.ID) int { return cmp.Compare(a.String(), b.String()) }
