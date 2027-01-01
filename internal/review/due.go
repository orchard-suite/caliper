package review

import (
	"cmp"
	"maps"
	"slices"

	"github.com/orchard-suite/caliper/internal/checkers"
	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
)

// home answers the module a part is in, and the part itself when it is in none.
func home(m *facts.Map) func(id facts.ID) facts.ID {
	modules := history.Modules(m)
	return func(id facts.ID) facts.ID {
		id = m.Holder(id)
		if module, held := modules[id]; held {
			return module
		}
		return id
	}
}

// links answers whether a link on the map leads from one file to another, in
// one step between their modules, either way: an answer goes back the way the
// question came.
func links(m *facts.Map) func(from, to string) bool {
	in := home(m)
	joined := map[[2]facts.ID]bool{}
	for _, l := range m.Links() {
		if !l.Kind.Mutual() {
			a, b := in(l.From), in(l.To)
			joined[[2]facts.ID{a, b}], joined[[2]facts.ID{b, a}] = true, true
		}
	}
	return func(from, to string) bool {
		a, b := in(facts.File(from)), in(facts.File(to))
		return a == b || joined[[2]facts.ID{a, b}]
	}
}

// reaches answers every file of the repository that one leads to, by any
// number of links, itself and the rest of its module included. No test is one.
func reaches(m *facts.Map) func(from facts.ID) map[facts.ID]bool {
	tests, modules := m.Tests(), history.Modules(m)
	files, uses := map[facts.ID][]facts.ID{}, map[facts.ID][]facts.ID{}
	for file, module := range modules {
		files[module] = append(files[module], file)
	}
	for _, l := range m.Links() {
		if from := m.Holder(l.From); !l.Kind.Mutual() && !tests[from] {
			uses[from] = append(uses[from], m.Holder(l.To))
		}
	}
	return func(from facts.ID) map[facts.ID]bool {
		seen, out := map[facts.ID]bool{from: true}, map[facts.ID]bool{}
		next := []facts.ID{from}
		visit := func(id facts.ID) {
			if !seen[id] && !tests[id] {
				seen[id] = true
				next = append(next, id)
			}
		}
		for len(next) > 0 {
			id := next[0]
			next = next[1:]
			for _, used := range uses[id] {
				visit(used)
			}
			for _, file := range files[id] {
				visit(file)
			}
			if id.Grain() != facts.GrainFile {
				continue
			}
			out[id] = true
			// The files of a package see each other with no link to say so. Those
			// of a directory nobody named do not.
			if module := modules[id]; module.Toolchain() != history.Directory || id == from {
				visit(module)
			}
		}
		return out
	}
}

// Due is an entry point to read again, or a changed file nobody read.
type Due struct {
	Entry facts.ID
	// Changed are the files it leads to that changed since it was read, in
	// order. There are none when it is due for another reason, which Why says.
	Changed []facts.ID
	Why     string
}

// Changed answers which files changed between a commit and the one on the map,
// and false when this clone does not hold that commit.
type Changed func(commit string) (map[facts.ID]bool, bool)

// DueOn answers what to read again: each entry point that leads to a change,
// and each changed file nobody has read, since a new entry point may be in it.
// known is false when nobody reviewed any of it, and then all of it is due.
func DueOn(m *facts.Map, changed Changed) (due []Due, known bool) {
	reach := reaches(m)
	var last facts.Look
	looked, covered, enters := map[facts.ID]bool{}, map[facts.ID]bool{}, false
	for _, l := range m.Looks() {
		if l.How != facts.Reviewer {
			continue
		}
		known = true
		looked[l.Part] = true
		if l.When > last.When {
			last = l
		}
		if !l.Entry {
			continue
		}
		enters = true
		if l.Method != Method {
			due = append(due, Due{Entry: l.Part, Why: "an older method read it"})
			continue
		}
		since, held := changed(l.Commit)
		if !held {
			due = append(due, Due{Entry: l.Part, Why: "this clone does not hold the commit it was read at"})
			continue
		}
		var touched []facts.ID
		if len(since) > 0 {
			for file := range reach(l.Part) {
				if since[file] {
					covered[file] = true
					touched = append(touched, file)
				}
			}
		}
		if len(touched) > 0 {
			slices.SortFunc(touched, byLabel)
			due = append(due, Due{Entry: l.Part, Changed: touched})
		}
	}
	if !known {
		return nil, false
	}
	since, held := changed(last.Commit)
	if !held && !enters {
		return nil, false
	}
	tests := m.Tests()
	for file := range history.Modules(m) {
		// With no entry point known, any change may bring the first one.
		if since[file] && !covered[file] && !tests[file] && checkers.Code(file.Path()) && (!looked[file] || !enters) {
			due = append(due, Due{Entry: file, Why: "it changed, and nobody has read it since"})
		}
	}
	slices.SortFunc(due, func(a, b Due) int { return byLabel(a.Entry, b.Entry) })
	return due, true
}

func byLabel(a, b facts.ID) int { return cmp.Compare(a.Label(), b.Label()) }

// Part is a module of the repository, and when the reviewer last read it.
type Part struct {
	Module facts.ID
	// Files is how many files of code it holds, tests left out, and Read how
	// many of them were read and have not changed since.
	Files, Read int
	// Changed is how many were read and have changed since, or were read by an
	// older method.
	Changed int
	// Commit and When are of the last look at any of them.
	Commit string
	When   int64
}

// Parts answers each module that holds code, the ones nobody read among them.
func Parts(m *facts.Map, changed Changed) []Part {
	tests, modules := m.Tests(), history.Modules(m)
	looks := map[facts.ID]facts.Look{}
	for _, l := range m.Looks() {
		if l.How == facts.Reviewer {
			looks[l.Part] = l
		}
	}
	parts := map[facts.ID]*Part{}
	for file, module := range modules {
		l, looked := looks[file]
		if tests[file] || !checkers.Code(file.Path()) {
			continue
		}
		p := parts[module]
		if p == nil {
			p = &Part{Module: module}
			parts[module] = p
		}
		p.Files++
		if !looked {
			continue
		}
		if since, held := changed(l.Commit); !held || since[file] || l.Method != Method {
			p.Changed++
		} else {
			p.Read++
		}
		if l.When > p.When {
			p.When, p.Commit = l.When, l.Commit
		}
	}
	out := make([]Part, 0, len(parts))
	for _, p := range slices.Collect(maps.Values(parts)) {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b Part) int { return byLabel(a.Module, b.Module) })
	return out
}
