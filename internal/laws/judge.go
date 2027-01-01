package laws

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/graph"
	"github.com/orchard-suite/caliper/internal/history"
)

// Result is how a repository stands against one of its laws.
type Result struct {
	Law Law
	// Breaks are the links, or the findings, that break it, in the order of
	// their names.
	Breaks []Break
	// Doubts are the names in the law the code has no answer for.
	Doubts []Doubt
}

// Blind says some of the law cannot be judged, so finding no break in it
// proves nothing.
func (r Result) Blind() bool {
	return slices.ContainsFunc(r.Doubts, func(d Doubt) bool { return d.Why != Unused })
}

// Break is one link that breaks a law, or one time a checker met its rule in
// one place.
type Break struct {
	Law  string
	Link facts.Link
	// Finding and Nth are set where a checker found it, and Link is not. Nth
	// counts from 1. A finding holds no line, so which of several is the new
	// one is not known: the last ones are, when there are more than before.
	Finding facts.Finding
	Nth     int
}

// Found says a checker found it, and no link makes it.
func (b Break) Found() bool { return b.Nth > 0 }

// At is the part that breaks the law.
func (b Break) At() facts.ID {
	if b.Found() {
		return b.Finding.Part
	}
	return b.Link.From
}

// Name is the law and the link, or the law and the finding, which last when
// the code moves.
func (b Break) Name() string {
	if b.Found() {
		return b.Law + "\t" + b.Finding.Name() + "\t" + strconv.Itoa(b.Nth)
	}
	return b.Law + "\t" + b.Link.Name()
}

// Why says why a name in a law has no answer.
type Why string

const (
	// Gone is a path with no file at it.
	Gone Why = "no file is there"
	// Unused is a package nothing here uses or holds. That is no fault: a law
	// may keep out what never came in.
	Unused Why = "nothing here uses or holds it"
	// PathAsPackage is a path of the repository written as a package's name.
	PathAsPackage Why = "no package has that name, and a path starts with ./"
	// InsidePackage is a file whose package answers for it, so no link says it
	// is used.
	InsidePackage Why = "what uses one file of a package is not known, so name its directory"
	// TwoLayers is code that two layers of one law hold.
	TwoLayers Why = "another layer holds some of it too"
	// NeverRan is a checker nobody brought findings of. That is never the same
	// as one that found nothing.
	NeverRan Why = "no findings of this checker are known here, not even that it found none"
)

// Doubt is one name in a law the code has no answer for.
type Doubt struct {
	// Part is the name the law uses, and Code what the file says it is, which
	// is nothing for a checker.
	Part, Code string
	Why        Why
}

func (d Doubt) String() string {
	if d.Code == "" {
		return fmt.Sprintf("%s: %s", d.Part, d.Why)
	}
	return fmt.Sprintf("%s is %s: %s", d.Part, d.Code, d.Why)
}

// Judge answers how a map stands against each law. A link a test makes
// breaks none: a test may reach what the code it tests may not. Neither does
// a link of code another repository holds. What a checker finds in a test
// counts, since a secret there is no less known.
func (f *File) Judge(m *facts.Map) []Result {
	c := codeOf(m)
	results := make([]Result, 0, len(f.Laws))
	for _, law := range f.Laws {
		results = append(results, f.judge(c, law))
	}
	return results
}

func (f *File) judge(c *code, law Law) Result {
	j := judge{code: c, file: f, law: law}
	switch law.Rule {
	case Layers:
		j.layers()
	case NoCycles:
		j.cycles()
	case NothingNew:
		j.found()
	default:
		j.uses()
	}
	return Result{law, j.breaks, j.doubts}
}

// code is a map, laid out to ask which part of a law a link's ends are in.
type code struct {
	m *facts.Map
	// links are the ones a law can break.
	links []facts.Link
	// units are every unit on the map, and files the files of each unit and of
	// each directory that stands for a module.
	units []facts.ID
	files map[facts.ID][]string
	// paths are every file, and in the unit each is in, if any.
	paths []string
	in    map[string]facts.ID
	tests map[facts.ID]bool
}

func codeOf(m *facts.Map) *code {
	c := &code{m: m, files: map[facts.ID][]string{}, in: map[string]facts.ID{}, tests: m.Tests()}
	for _, p := range m.Parts() {
		switch p.ID.Grain() {
		case facts.GrainUnit:
			c.units = append(c.units, p.ID)
		case facts.GrainFile:
			c.paths = append(c.paths, p.ID.Path())
			if p.In.Grain() == facts.GrainUnit {
				c.in[p.ID.Path()] = p.In
				c.files[p.In] = append(c.files[p.In], p.ID.Path())
			}
		}
	}
	for file, module := range history.Modules(m) {
		if module.Toolchain() == history.Directory {
			c.files[module] = append(c.files[module], file.Path())
		}
	}
	for _, l := range m.Links() {
		l.From, l.To = m.Holder(l.From), m.Holder(l.To)
		from, _ := m.Part(l.From)
		if !l.Kind.Mutual() && !c.tests[l.From] && !from.In.IsZero() {
			c.links = append(c.links, l)
		}
	}
	return c
}

// group is the code some names of a law stand for.
type group struct {
	code     *code
	patterns []pattern
	known    map[facts.ID]bool
}

// holds says a file or a unit is in the group. A unit is in a path when all
// of its files are.
func (g *group) holds(id facts.ID) bool {
	held, known := g.known[id]
	if !known {
		held = g.finds(id)
		g.known[id] = held
	}
	return held
}

func (g *group) finds(id facts.ID) bool {
	unit := id
	if id.Grain() == facts.GrainFile {
		if slices.ContainsFunc(g.patterns, func(p pattern) bool { return p.path(id.Path()) }) {
			return true
		}
		unit = g.code.in[id.Path()]
	}
	if slices.ContainsFunc(g.patterns, func(p pattern) bool { return p.unit(unit) }) {
		return true
	}
	files := g.code.files[id]
	return len(files) > 0 && !slices.ContainsFunc(files, func(f string) bool { return !g.holds(facts.File(f)) })
}

// judge holds a map to one law.
type judge struct {
	code   *code
	file   *File
	law    Law
	breaks []Break
	doubts []Doubt
}

func (j *judge) broken(l facts.Link) { j.breaks = append(j.breaks, Break{Law: j.law.Name, Link: l}) }

// group answers the code of some names, and doubts each name that has none.
// used says the law asks what uses that code.
func (j *judge) group(parts []string, used bool) *group {
	g := &group{code: j.code, known: map[facts.ID]bool{}}
	for _, part := range parts {
		for _, p := range j.file.parts[part] {
			g.patterns = append(g.patterns, p)
			if why := j.code.doubt(p, used); why != "" {
				j.doubts = append(j.doubts, Doubt{part, p.text, why})
			}
		}
	}
	return g
}

func (c *code) doubt(p pattern, used bool) Why {
	if !p.here {
		if slices.ContainsFunc(c.units, p.unit) {
			return ""
		}
		as := pattern{here: true, name: p.name, under: true}
		if p.toolchain == "" && slices.ContainsFunc(c.paths, as.path) {
			return PathAsPackage
		}
		return Unused
	}
	if !slices.ContainsFunc(c.paths, p.path) {
		return Gone
	}
	// Files of a wide unit are used by name, and so is a file no reader put in
	// a unit, if anything uses it.
	if unit := c.in[p.name]; used && !unit.IsZero() && !unit.Wide() && len(c.files[unit]) > 1 {
		return InsidePackage
	}
	return ""
}

// uses judges the rules that say which part may use which.
func (j *judge) uses() {
	guards := j.law.Rule == UsedOnlyBy
	part, others := j.group(j.law.Parts, guards), j.group(j.law.Others, !guards)
	if j.law.Rule != NeverUses {
		// Leave to use a package is no less for nobody using it.
		j.doubts = slices.DeleteFunc(j.doubts, func(d Doubt) bool { return d.Why == Unused && slices.Contains(j.law.Others, d.Part) })
	}
	for _, l := range j.code.links {
		var broken bool
		switch j.law.Rule {
		case UsesOnly:
			broken = part.holds(l.From) && !part.holds(l.To) && !others.holds(l.To)
		case NeverUses:
			// What both names hold uses itself, and that is no use of the other.
			broken = part.holds(l.From) && others.holds(l.To) && !others.holds(l.From)
		case UsedOnlyBy:
			broken = part.holds(l.To) && !part.holds(l.From) && !others.holds(l.From)
		}
		if broken {
			j.broken(l)
		}
	}
}

// layers judges an order. Code in no layer is not in the order.
func (j *judge) layers() {
	groups := make([]*group, len(j.law.Order))
	for i, parts := range j.law.Order {
		groups[i] = j.group(parts, true)
	}
	const none = -1
	layer := func(id facts.ID) int {
		return slices.IndexFunc(groups, func(g *group) bool { return g.holds(id) })
	}
	for _, l := range j.code.links {
		if from, to := layer(l.From), layer(l.To); from != none && to != none && to < from {
			j.broken(l)
		}
	}
	// Code in two layers has no one place, and the first would win in silence.
	for i, parts := range j.law.Order {
		for _, part := range parts {
			for _, p := range j.file.parts[part] {
				if j.code.shared(p, groups[:i]) {
					j.doubts = append(j.doubts, Doubt{part, p.text, TwoLayers})
				}
			}
		}
	}
}

// shared says some code a pattern names is in one of the groups too.
func (c *code) shared(p pattern, groups []*group) bool {
	taken := func(id facts.ID) bool {
		return slices.ContainsFunc(groups, func(g *group) bool { return g.holds(id) })
	}
	return slices.ContainsFunc(c.paths, func(file string) bool {
		return (p.path(file) || p.unit(c.in[file])) && taken(facts.File(file))
	}) || slices.ContainsFunc(c.units, func(id facts.ID) bool { return p.unit(id) && taken(id) })
}

// cycles judges the modules of some parts. Every link between two modules of
// one cycle breaks the law. So a cycle that shrinks holds no new break, and
// one that grows does.
func (j *judge) cycles() {
	in := j.group(j.law.Parts, true)
	all := graph.Of(j.code.m, facts.GrainUnit)
	some := &graph.Graph{}
	for _, id := range all.Parts {
		if in.holds(id) {
			some.Parts = append(some.Parts, id)
		}
	}
	for _, e := range all.Edges {
		if in.holds(e.From) && in.holds(e.To) {
			some.Edges = append(some.Edges, e)
		}
	}
	cycle := map[facts.ID]int{} // of each module in one, from 1
	for i, c := range some.Layers().Cycles {
		for _, id := range c.Parts {
			cycle[id] = i + 1
		}
	}
	for _, e := range some.Edges {
		if n := cycle[e.From]; n != 0 && n == cycle[e.To] {
			for _, l := range e.Links {
				j.broken(l)
			}
		}
	}
	slices.SortFunc(j.breaks, func(a, b Break) int { return cmp.Compare(a.Name(), b.Name()) })
}

// found judges what checkers found. Each time a rule was met is a break, so a
// law's count, its ceiling, and what is new are told as for links.
func (j *judge) found() {
	ran := j.code.m.Ran()
	for _, checker := range j.law.Checkers {
		if !slices.Contains(ran, checker) {
			j.doubts = append(j.doubts, Doubt{Part: checker, Why: NeverRan})
		}
	}
	for _, f := range j.code.m.Findings() {
		if !slices.Contains(j.law.Checkers, f.Checker) {
			continue
		}
		for n := range f.Count {
			j.breaks = append(j.breaks, Break{Law: j.law.Name, Finding: f, Nth: n + 1})
		}
	}
}
