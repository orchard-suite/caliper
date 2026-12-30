package history

import (
	"cmp"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Two files often change together when at least pairChanges changes touched
// both, and those are at least half of the changes that touched either. Both
// numbers are part of what the count means, so they are the same for every
// repository and at every commit.
const pairChanges = 5

// massFiles is the most files a change may touch and still say which of them
// belong together. A bigger one, such as a new license line in every file,
// would pair each file with all the others.
const massFiles = 50

func often(both, either int) bool { return both >= pairChanges && 2*both >= either }

// Pair is two files that often change together.
type Pair struct {
	A, B facts.ID
	// Both is how many changes touched the two files, and Either how many
	// touched one of them or both.
	Both, Either int
}

// Other answers the file that changes with the one given, and false when that
// one is not in the pair.
func (p Pair) Other(file facts.ID) (facts.ID, bool) {
	switch file {
	case p.A:
		return p.B, true
	case p.B:
		return p.A, true
	}
	return facts.ID{}, false
}

// Ties is what changing together says of a repository.
type Ties struct {
	// Hidden are the pairs no link explains, the ones that changed together
	// most first. How many there are is the measure of a repository.
	Hidden []Pair
	// Linked are the pairs that often change together and have a link, in the
	// same order.
	Linked []Pair
	// Links says the map holds links read from code. Without them no pair can
	// be explained, and some of the hidden ones may have a link.
	Links bool
}

// Of answers only the pairs one file is in.
func (t Ties) Of(file facts.ID) Ties {
	without := func(p Pair) bool {
		_, in := p.Other(file)
		return !in
	}
	t.Hidden = slices.DeleteFunc(slices.Clone(t.Hidden), without)
	t.Linked = slices.DeleteFunc(slices.Clone(t.Linked), without)
	return t
}

// Together finds the files that often change together.
func Together(m *facts.Map) Ties {
	alone, both := map[facts.ID]int{}, map[[2]facts.ID]int{}
	for _, change := range m.Changes() {
		files := worked(change)
		for i, a := range files {
			alone[a]++
			for _, b := range files[i+1:] {
				both[[2]facts.ID{a, b}]++
			}
		}
	}
	links := linksOf(m)
	t := Ties{Links: len(links.ends) > 0}
	for files, n := range both {
		p := Pair{A: files[0], B: files[1], Both: n, Either: alone[files[0]] + alone[files[1]] - n}
		switch {
		case !often(p.Both, p.Either):
		case links.explain(p.A, p.B):
			t.Linked = append(t.Linked, p)
		default:
			t.Hidden = append(t.Hidden, p)
		}
	}
	slices.SortFunc(t.Hidden, mostFirst)
	slices.SortFunc(t.Linked, mostFirst)
	return t
}

// mostFirst orders pairs by how often they changed together, and never leaves
// two in a tie.
func mostFirst(a, b Pair) int {
	return cmp.Or(
		cmp.Compare(b.Both, a.Both),
		cmp.Compare(a.Either, b.Either),
		cmp.Compare(a.A.String(), b.A.String()),
		cmp.Compare(a.B.String(), b.B.String()),
	)
}

// worked answers the files a change says something about: none for a mass
// change, and no file it renamed, since a folder that moves takes every file
// in it along.
func worked(c facts.Change) []facts.ID {
	if len(c.Files) > massFiles {
		return nil
	}
	var files []facts.ID
	for _, t := range c.Files {
		if t.From.IsZero() {
			files = append(files, t.File)
		}
	}
	return files
}

// links are the ties a map holds that code or a plan makes, each between two
// files, two units, or one of each. A reader keeps a link once, between the
// smallest parts it knows, so the units of its ends are joined here.
type links struct {
	m    *facts.Map
	ends map[[2]facts.ID]bool
}

func linksOf(m *facts.Map) links {
	l := links{m, map[[2]facts.ID]bool{}}
	for _, link := range m.Links() {
		// That two files change together is the question, never its answer.
		if link.Kind != facts.ChangesWith {
			for _, from := range l.reach(l.file(link.From)) {
				for _, to := range l.reach(l.file(link.To)) {
					l.ends[[2]facts.ID{from, to}] = true
				}
			}
		}
	}
	return l
}

// file answers the file a symbol is in, or its unit where the map names no
// file for it. Any other part stands for itself.
func (l links) file(id facts.ID) facts.ID {
	for id.Grain() == facts.GrainSymbol {
		part, held := l.m.Part(id)
		if !held || part.In.IsZero() {
			break
		}
		id = part.In
	}
	return id
}

// explain says something on the map ties two files: a link between them, or
// between the units they are in, since many languages say what a unit uses
// and not which file uses it. Files of one unit are tied by being in it.
func (l links) explain(a, b facts.ID) bool {
	as, bs := l.reach(a), l.reach(b)
	for _, x := range as {
		for _, y := range bs {
			if (x == y && x.Grain() == facts.GrainUnit) || l.ends[[2]facts.ID{x, y}] || l.ends[[2]facts.ID{y, x}] {
				return true
			}
		}
	}
	// A link to a wide unit names no file, so it explains each file in it.
	return l.ends[[2]facts.ID{a, l.wide(b)}] || l.ends[[2]facts.ID{b, l.wide(a)}]
}

// wide is the wide unit a file is in, and nothing when it is in none.
func (l links) wide(file facts.ID) facts.ID {
	if part, held := l.m.Part(file); held && part.In.Wide() {
		return part.In
	}
	return facts.ID{}
}

// reach is a file and the unit it is in, if a reader named one. A wide unit
// ties nothing: the reader of its language knows which file uses which.
func (l links) reach(file facts.ID) []facts.ID {
	if part, held := l.m.Part(file); held && part.In.Grain() == facts.GrainUnit && !part.In.Wide() {
		return []facts.ID{file, part.In}
	}
	return []facts.ID{file}
}
