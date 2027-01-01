// Package numbers is the engine that answers what a catalog keeps of a
// repository: three numbers of its structure, what its checkers found, and how
// each of its laws stands. It works on a map alone, runs no git, and prints
// nothing.
package numbers

import (
	"cmp"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/graph"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/laws"
)

// Numbers is what is known of a repository at one commit.
type Numbers struct {
	// Spread is how many modules a typical change touches.
	Spread Number
	// OldBreaks is how many breaks stand, over every law about structure. A law
	// that holds what a checker finds is in Found. A landing adds none
	// past the gate, so each was there before it or came in past the gate.
	OldBreaks Number
	// HiddenTies is how many pairs of files often change together with no link.
	HiddenTies Number
	// Found is what the repository's checkers found.
	Found Found
	// Laws are the repository's laws, in the order its file keeps them.
	Laws []Law
}

// Number is one number, what it is made of, and the cheapest way known to
// lower it.
type Number struct {
	// Value is nil when the number cannot be known, which is never the same as
	// 0. Evidence then says why.
	Value *float64
	// Evidence and Cut are Markdown. Each names a handful of parts at most.
	Evidence, Cut string
}

// Found is what checkers found.
type Found struct {
	// Known says some checker looked. With none, nothing is known.
	Known bool
	// Ran are the checkers that looked, in the order of their names. One that
	// found nothing is here and has no kind.
	Ran   []string
	Total int
	// Kinds are in the order of their checkers, and then of their rules.
	Kinds []Kind
}

// Kind is how many times one rule of one checker was met.
type Kind struct {
	Checker string `json:"checker"`
	Rule    string `json:"rule"`
	Count   int    `json:"count"`
}

// Stand is how the code stands against a law.
type Stand string

// The ways code stands against a law.
const (
	Holds  Stand = "holds"
	Broken Stand = "broken"
	// Unjudged is a law that could not be judged in full, or that no import
	// could break. No break of it proves nothing.
	Unjudged Stand = "unjudged"
)

// Law is one law, and how the code stands against it.
type Law struct {
	laws.Law
	Stand  Stand
	Breaks int
	// Over says the law has more breaks than its ceiling.
	Over bool
	// Parts are what breaks it, the one with the most breaks first.
	Parts []Part
}

// Grain is the size of part a law judges.
type Grain string

// The sizes of part a law judges.
const (
	Package Grain = "package"
	Module  Grain = "module"
	Root    Grain = "root"
	// Whole is the repository, for what a checker found in no file of it.
	Whole Grain = "repository"
)

// Part is a part that breaks a law, and how many times.
type Part struct {
	Part   string `json:"part"`
	Grain  Grain  `json:"grain"`
	Breaks int    `json:"breaks"`
}

// Of works out the numbers of a map that holds a repository's history and its
// code. file is nil for a repository with no laws.
func Of(m *facts.Map, file *laws.File) (Numbers, error) {
	n := Numbers{Spread: spread(m), HiddenTies: hiddenTies(m), Found: found(m)}
	if file == nil {
		n.OldBreaks = Number{Evidence: "Not known: this commit holds no " + laws.Path + "."}
		return n, nil
	}
	proofs, err := file.Prove(m)
	if err != nil {
		return Numbers{}, err
	}
	results := file.Judge(m)
	in := modulesOf(m)
	for i, r := range results {
		n.Laws = append(n.Laws, lawOf(r, proofs[i], in))
	}
	n.OldBreaks = oldBreaks(n.Laws, results, in)
	return n, nil
}

// found counts what the repository's own checkers found. A finding of one
// that did not say it looked, such as a reader of Caliper's own, is not
// theirs.
func found(m *facts.Map) Found {
	ran := m.Ran()
	out := Found{Known: len(ran) > 0, Ran: ran}
	kinds := map[[2]string]int{}
	for _, f := range m.Findings() {
		if slices.Contains(ran, f.Checker) {
			kinds[[2]string{f.Checker, f.Rule}] += f.Count
			out.Total += f.Count
		}
	}
	for k, n := range kinds {
		out.Kinds = append(out.Kinds, Kind{k[0], k[1], n})
	}
	slices.SortFunc(out.Kinds, func(a, b Kind) int {
		return cmp.Or(cmp.Compare(a.Checker, b.Checker), cmp.Compare(a.Rule, b.Rule))
	})
	return out
}

// modulesOf answers the module a link's end is in. A unit answers for itself.
func modulesOf(m *facts.Map) func(facts.ID) facts.ID {
	modules := history.Modules(m)
	return func(id facts.ID) facts.ID {
		id = m.Holder(id)
		if module, held := modules[id]; held {
			return module
		}
		return id
	}
}

// grainOf is the size of a module, as a law judges it.
func grainOf(module facts.ID) Grain {
	if module == facts.Repository() {
		return Whole
	}
	switch module.Toolchain() {
	case facts.TerraformRoot:
		return Root
	case facts.TerraformModule, history.Directory:
		return Module
	}
	return Package
}

func lawOf(r laws.Result, proof laws.Proof, in func(facts.ID) facts.ID) Law {
	l := Law{Law: r.Law, Stand: Holds, Breaks: len(r.Breaks)}
	switch {
	case l.Breaks > 0:
		l.Stand = Broken
	case r.Blind() || !proof.CanFail():
		l.Stand = Unjudged
	}
	l.Over = r.Law.Ceiling != nil && l.Breaks > *r.Law.Ceiling
	breaks := map[Part]int{}
	for _, b := range r.Breaks {
		module := in(b.At())
		p := Part{Part: history.Label(module), Grain: grainOf(module)}
		if p.Grain == Whole {
			p.Part = "the repository"
		}
		breaks[p]++
	}
	for p, n := range breaks {
		p.Breaks = n
		l.Parts = append(l.Parts, p)
	}
	slices.SortFunc(l.Parts, func(a, b Part) int {
		return cmp.Or(cmp.Compare(b.Breaks, a.Breaks), cmp.Compare(a.Part, b.Part), cmp.Compare(a.Grain, b.Grain))
	})
	return l
}

func oldBreaks(every []Law, judged []laws.Result, in func(facts.ID) facts.ID) Number {
	// What checkers found has a number of its own. Where it is not known, it
	// would read here as breaks that were mended.
	var all []Law
	var results []laws.Result
	for i, l := range every {
		if l.Rule != laws.NothingNew {
			all, results = append(all, l), append(results, judged[i])
		}
	}
	if len(all) == 0 {
		return Number{Evidence: "Not known: " + laws.Path + " holds no law about structure."}
	}
	var broken, unjudged []Law
	total := 0
	for i, l := range all {
		total += l.Breaks
		if l.Breaks > 0 {
			broken = append(broken, l)
		}
		// A broken law may be one that was not judged in full, too.
		if l.Stand == Unjudged || results[i].Blind() {
			unjudged = append(unjudged, l)
		}
	}
	slices.SortStableFunc(broken, func(a, b Law) int { return cmp.Compare(b.Breaks, a.Breaks) })
	if total == 0 && len(unjudged) == len(all) {
		return Number{Evidence: "Not known: none of the " + count(len(all), "law", "laws") + " could be judged."}
	}
	n := Number{Value: known(float64(total)), Evidence: breaksText(total, len(all), broken, unjudged), Cut: "Nothing to cut: no break stands."}
	if total > 0 {
		n.Cut = bundleText(smallest(results, in))
	}
	return n
}

// bundle is the links from one part to another that break a law.
type bundle struct {
	from, to facts.ID
	links    map[string]bool
	breaks   int // one link may break several laws
	laws     []string
	// cycle says one of the laws is against cycles, so to cut the links may end
	// breaks between other parts too.
	cycle bool
}

// smallest answers the two parts with the fewest links that break a law. Of
// those with as few, it is the one that ends the most breaks.
func smallest(results []laws.Result, in func(facts.ID) facts.ID) bundle {
	all := map[[2]facts.ID]*bundle{}
	for _, r := range results {
		for _, b := range r.Breaks {
			ends := [2]facts.ID{in(b.Link.From), in(b.Link.To)}
			if all[ends] == nil {
				all[ends] = &bundle{from: ends[0], to: ends[1], links: map[string]bool{}}
			}
			at := all[ends]
			at.links[b.Link.Name()] = true
			at.breaks++
			at.cycle = at.cycle || r.Law.Rule == laws.NoCycles
			if !slices.Contains(at.laws, r.Law.Name) {
				at.laws = append(at.laws, r.Law.Name)
			}
		}
	}
	var least *bundle
	for _, b := range all {
		if least == nil || cmp.Or(
			cmp.Compare(len(b.links), len(least.links)),
			cmp.Compare(least.breaks, b.breaks),
			cmp.Compare(b.from.String(), least.from.String()),
			cmp.Compare(b.to.String(), least.to.String())) < 0 {
			least = b
		}
	}
	return *least
}

func spread(m *facts.Map) Number {
	s, held := history.SpreadOf(m)
	if !held {
		return Number{Evidence: noChange}
	}
	n := Number{Value: known(s.Modules), Evidence: spreadText(s)}
	if s.Within == s.Changes {
		n.Cut = "Nothing to cut: each change stayed in one module."
		return n
	}
	if cycles := graph.Of(m, facts.GrainUnit).Layers().Cycles; len(cycles) > 0 {
		n.Cut = tangleText(cycles)
		return n
	}
	n.Cut = pairsText(history.SpreadPairs(m))
	return n
}

func hiddenTies(m *facts.Map) Number {
	if len(m.Changes()) == 0 {
		return Number{Evidence: noChange}
	}
	t := history.Together(m)
	n := Number{Value: known(float64(len(t.Hidden))), Evidence: tiesText(t), Cut: "Nothing to cut: no such pair."}
	if len(t.Hidden) > 0 {
		n.Cut = tieText(t.Hidden[0])
	}
	return n
}

func known(v float64) *float64 { return &v }
