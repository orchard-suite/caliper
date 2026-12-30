// Package ties is the engine that answers what one part of a repository
// ties together: what uses it, what it uses, what changes with it, which
// laws bind it, and what a change to it can reach, with the tests behind
// that. It works on a map
// alone, runs no git, and prints nothing.
package ties

import (
	"cmp"
	"maps"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/laws"
)

// Ties is what one part ties together. Every part named in it is a unit
// where a reader says what the unit uses as one piece, and a file where it
// does not.
type Ties struct {
	Part Part
	// Whole is the unit that answers for a part inside it, and zero when the
	// part answers for itself. A package's files see each other with no link
	// to say so, so what uses one file is known only of its package.
	Whole facts.ID
	// Read says a reader knows the links of this code. Where none does, an
	// empty UsedBy means nothing.
	Read bool
	// UsedBy are the parts that use this one, and Uses the ones it uses: the
	// parts the repository holds first.
	UsedBy, Uses []Tie
	// Changes are the pairs of files that often change together, one of them
	// in the part and the other not.
	Changes []Together
	// Laws are the repository's own laws that bind the part.
	Laws []laws.Bond
	// OwnTests is how many of the files in Part, or in Whole, are tests.
	OwnTests int
	// Reach is what a change to the part can reach, nearest first.
	Reach []Reached
}

// Tie is one part on the other end of a link.
type Tie struct {
	ID facts.ID
	// Files is how many files make the link, and Tests how many of those are
	// tests. It is zero for a link known only between whole units.
	Files, Tests int
	// Held says the repository holds the part, and does not only use it.
	Held bool
}

// Together is two files that often change together.
type Together struct {
	history.Pair
	// Linked says a link explains why they do.
	Linked bool
}

// Reached is one part a change can reach.
type Reached struct {
	ID facts.ID
	// Steps is how many links away it is.
	Steps int
	// Tests is how many of its files that are reached are tests.
	Tests int
	// OnlyTests says nothing but its tests is reached. The parts that use it
	// are not, since nothing uses a test.
	OnlyTests bool
}

// Of answers what a part ties together. file is nil where the repository
// keeps no laws.
func Of(m *facts.Map, file *laws.File, part Part) Ties {
	n := netOf(m)
	t := Ties{Part: part}
	start := n.start(part)
	if seat := n.seat(part.ID); start[seat] && seat != part.ID {
		t.Whole = seat
	}
	for id := range start {
		if n.tests[id] {
			t.OwnTests++
		}
		t.Read = t.Read || n.linked(id)
	}
	t.UsedBy = n.usedBy(start)
	t.Uses = n.usesOf(part, start)
	t.Changes = changes(m, part)
	if file != nil {
		// A package is bound through its files, and one held elsewhere by name.
		code := slices.Collect(maps.Keys(part.Files))
		if len(code) == 0 {
			code = []facts.ID{part.ID}
		}
		t.Laws = file.Bonds(m, code)
	}
	t.Reach = n.reach(start)
	return t
}

// changes answers the pairs that cross the part's edge, the ones no link
// explains first.
func changes(m *facts.Map, part Part) []Together {
	together := history.Together(m)
	var out []Together
	add := func(pairs []history.Pair, linked bool) {
		for _, p := range pairs {
			if part.Files[p.B] && !part.Files[p.A] {
				p.A, p.B = p.B, p.A
			}
			if part.Files[p.A] && !part.Files[p.B] {
				out = append(out, Together{p, linked})
			}
		}
	}
	add(together.Hidden, false)
	add(together.Linked, true)
	return out
}

// set is a set of files and units.
type set = map[facts.ID]bool

// net is the links of a map between files and units, from either end.
type net struct {
	m       *facts.Map
	modules map[facts.ID]facts.ID
	tests   set
	files   map[facts.ID][]facts.ID // of each unit
	users   map[facts.ID][]facts.ID // what links to a part
	uses    map[facts.ID][]facts.ID // what a part links to
}

func netOf(m *facts.Map) *net {
	n := &net{m: m, modules: history.Modules(m), tests: m.Tests(), files: map[facts.ID][]facts.ID{},
		users: map[facts.ID][]facts.ID{}, uses: map[facts.ID][]facts.ID{}}
	for _, p := range m.Parts() {
		if p.ID.Grain() == facts.GrainFile && p.In.Grain() == facts.GrainUnit {
			n.files[p.In] = append(n.files[p.In], p.ID)
		}
	}
	for _, l := range m.Links() {
		if l.Kind.Mutual() {
			continue
		}
		from, to := m.Holder(l.From), m.Holder(l.To)
		n.uses[from] = append(n.uses[from], to)
		n.users[to] = append(n.users[to], from)
	}
	return n
}

// seat answers the part that stands for a file: its unit where the unit is
// one piece, and itself where it is not.
func (n *net) seat(id facts.ID) facts.ID {
	if module, isFile := n.modules[id]; isFile && module.Toolchain() != history.Directory {
		return module
	}
	return id
}

// linked says a reader said anything of what a part uses, or is used by.
func (n *net) linked(id facts.ID) bool {
	part, _ := n.m.Part(id)
	return len(n.uses[id]) > 0 || len(n.users[id]) > 0 || id.Grain() == facts.GrainUnit || part.In.Grain() == facts.GrainUnit
}

// start is what a change to a part touches at once: its files, the units
// they stand for, and every other file of those.
func (n *net) start(part Part) set {
	start := set{}
	if id := part.ID; id.Grain() == facts.GrainUnit && id.Toolchain() != history.Directory {
		start[id] = true
	}
	for file := range part.Files {
		start[file] = true
		if n.tests[file] {
			continue // nothing sees a test, so it stands for no more than itself
		}
		if seat := n.seat(file); seat != file {
			start[seat] = true
			for _, other := range n.files[seat] {
				start[other] = true
			}
		}
	}
	return start
}

// usersOf are the files and units that link to a part. A link to a unit may
// mean any file in it, so it is a link to each; where the unit stands for its
// files, it has the link itself.
func (n *net) usersOf(id facts.ID) []facts.ID {
	users := n.users[id]
	part, _ := n.m.Part(id)
	if id.Grain() == facts.GrainFile && part.In.Grain() == facts.GrainUnit && n.seat(id) == id {
		users = slices.Concat(users, n.users[part.In])
	}
	return users
}

// usedBy are the parts outside a set that link into it.
func (n *net) usedBy(start set) []Tie {
	t := tally{n: n, seen: map[[2]facts.ID]bool{}, ties: map[facts.ID]*Tie{}}
	for id := range start {
		for _, user := range n.usersOf(id) {
			if !start[user] {
				t.add(user, user)
			}
		}
	}
	return t.sorted()
}

// usesOf are the parts outside a set that a part in it links to. A file's
// own links are known, even where its whole unit answers for the rest.
func (n *net) usesOf(part Part, start set) []Tie {
	t := tally{n: n, seen: map[[2]facts.ID]bool{}, ties: map[facts.ID]*Tie{}}
	for id := range start {
		if part.ID.Grain() == facts.GrainFile && id != part.ID {
			continue
		}
		for _, used := range n.uses[id] {
			if !start[used] {
				t.add(used, id)
			}
		}
	}
	return t.sorted()
}

// tally counts, for each part on the other end, the files that make the
// links.
type tally struct {
	n    *net
	seen map[[2]facts.ID]bool
	ties map[facts.ID]*Tie
}

func (t tally) add(other, file facts.ID) {
	seat := t.n.seat(other)
	if key := [2]facts.ID{seat, file}; !t.seen[key] {
		t.seen[key] = true
		if t.ties[seat] == nil {
			part, _ := t.n.m.Part(seat)
			t.ties[seat] = &Tie{ID: seat, Held: !part.In.IsZero()}
		}
		if file.Grain() != facts.GrainUnit {
			t.ties[seat].Files++
		}
		if t.n.tests[file] {
			t.ties[seat].Tests++
		}
	}
}

func (t tally) sorted() []Tie {
	out := make([]Tie, 0, len(t.ties))
	for _, tie := range t.ties {
		out = append(out, *tie)
	}
	held := func(t Tie) int {
		if t.Held {
			return 0
		}
		return 1
	}
	slices.SortFunc(out, func(a, b Tie) int {
		return cmp.Or(cmp.Compare(held(a), held(b)), cmp.Compare(a.ID.Toolchain(), b.ID.Toolchain()),
			cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out
}

// reach walks the links backward from a set, one step at a time. A test it
// comes to is reached and passes nothing on, so a package whose tests alone
// use the part does not pull in what uses the package.
func (n *net) reach(start set) []Reached {
	found := map[facts.ID]*Reached{}
	seen := maps.Clone(start)
	var next []facts.ID
	var visit func(id facts.ID, step int)
	visit = func(id facts.ID, step int) {
		if seen[id] {
			return
		}
		seen[id] = true
		seat := n.seat(id)
		r := found[seat]
		if r == nil {
			r = &Reached{ID: seat, Steps: step, OnlyTests: true}
			found[seat] = r
		}
		if n.tests[id] {
			r.Tests++
			return
		}
		r.OnlyTests = false
		next = append(next, id)
		visit(seat, step)
		if id.Grain() == facts.GrainUnit {
			for _, file := range n.files[id] {
				visit(file, step)
			}
		}
	}
	for id := range start {
		if !n.tests[id] {
			next = append(next, id)
		}
	}
	for step := 1; len(next) > 0; step++ {
		wave := next
		next = nil
		for _, id := range wave {
			for _, user := range n.usersOf(id) {
				visit(user, step)
			}
		}
	}
	out := make([]Reached, 0, len(found))
	for _, r := range found {
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b Reached) int {
		return cmp.Or(cmp.Compare(a.Steps, b.Steps), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out
}
