package laws

import (
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
)

// Proof is whether a law can fail. What should break it was put on paper, and
// the law judged again.
type Proof struct {
	Law string
	// Tried are the breaks, and Missed the ones the law did not notice.
	Tried, Missed []Break
}

// CanFail says the law noticed everything that should break it, and that
// there was one. A law that cannot fail guards nothing.
func (p Proof) CanFail() bool { return len(p.Tried) > 0 && len(p.Missed) == 0 }

// Two parts no repository has: a package no law names, and a file only a
// name for the whole repository takes in.
var (
	stranger = facts.Unit(onPaper, "a-package-nobody-has")
	outsider = facts.File("caliper-on-paper/a-file-nobody-has")
)

// onPaper is the toolchain and the reader of what was only made up.
const onPaper = "paper"

// Prove breaks each law on paper, and says which laws noticed. Each name a
// law gives is tried where code can stand on that side of the law.
func (f *File) Prove(m *facts.Map) ([]Proof, error) {
	c := codeOf(m)
	proofs := make([]Proof, len(f.Laws))
	all := m.Clone() // a link breaks these laws whatever other links there are
	for i, law := range f.Laws {
		p := prover{judge{code: c, file: f, law: law}}
		proofs[i] = Proof{Law: law.Name, Tried: p.breaks()}
		paper := all
		if law.Rule == NoCycles {
			paper = m.Clone() // another law's links might close the cycle
		}
		if err := draw(paper, proofs[i].Tried); err != nil {
			return nil, err
		}
		if law.Rule == NoCycles {
			proofs[i].settle(f.judge(codeOf(paper), law))
		}
	}
	drawn := codeOf(all)
	for i, law := range f.Laws {
		if law.Rule != NoCycles {
			proofs[i].settle(f.judge(drawn, law))
		}
	}
	return proofs, nil
}

// settle keeps the breaks a result does not hold.
func (p *Proof) settle(r Result) {
	noticed := map[string]bool{}
	for _, b := range r.Breaks {
		noticed[b.Name()] = true
	}
	for _, b := range p.Tried {
		if !noticed[b.Name()] {
			p.Missed = append(p.Missed, b)
		}
	}
}

// draw puts on a map what each break is made of, with the ends it lacks.
func draw(m *facts.Map, breaks []Break) error {
	for _, b := range breaks {
		if b.Found() {
			if err := m.AddFinding(b.Finding); err != nil {
				return err
			}
			continue
		}
		l := b.Link
		for _, id := range []facts.ID{l.From, l.To} {
			if _, held := m.Part(id); held {
				continue
			}
			p := facts.Part{ID: id}
			if id.Grain() == facts.GrainFile {
				p.In = facts.Repository()
			}
			if err := m.AddPart(p); err != nil {
				return err
			}
		}
		if err := m.AddLink(l); err != nil {
			return err
		}
	}
	return nil
}

// prover works out what should break one law.
type prover struct{ judge }

func (p *prover) breaks() []Break {
	var out []Break
	for _, checker := range p.law.Checkers {
		out = append(out, Break{Law: p.law.Name, Nth: 1,
			Finding: facts.Finding{Part: facts.Repository(), Checker: checker, Rule: "a-rule-nobody-has", Count: 1, Reader: onPaper}})
	}
	for _, l := range p.links() {
		out = append(out, Break{Law: p.law.Name, Link: l})
	}
	return out
}

func link(from, to facts.ID) facts.Link {
	return facts.Link{From: from, To: to, Kind: facts.Imports, Sources: []facts.Source{{Provenance: facts.Declared, Reader: onPaper}}}
}

func (p *prover) links() []facts.Link {
	var out []facts.Link
	any := func(facts.ID) bool { return true }
	switch p.law.Rule {
	case UsesOnly:
		for _, from := range p.users(p.law.Parts, any) {
			out = append(out, link(from, stranger))
		}
	case NeverUses:
		others := p.group(p.law.Others, true)
		froms := p.users(p.law.Parts, func(id facts.ID) bool { return !others.holds(id) })
		tos := p.used(p.law.Others)
		if len(froms) == 0 || len(tos) == 0 {
			return nil
		}
		for _, to := range tos {
			out = append(out, link(froms[0], to))
		}
		for _, from := range froms[1:] {
			out = append(out, link(from, tos[0]))
		}
	case UsedOnlyBy:
		for _, to := range p.used(p.law.Parts) {
			out = append(out, link(outsider, to))
		}
	case Layers:
		// One link up from each layer into the one above it.
		for i := 1; i < len(p.law.Order); i++ {
			above := p.group(slices.Concat(p.law.Order[:i]...), true)
			froms := p.users(p.law.Order[i], func(id facts.ID) bool { return !above.holds(id) })
			tos := p.used(p.law.Order[i-1])
			if len(froms) > 0 && len(tos) > 0 {
				out = append(out, link(froms[0], tos[0]))
			}
		}
	case NoCycles:
		return p.circle()
	}
	return out
}

// patterns are the lines some names of the law stand for.
func (p *prover) patterns(parts []string) (out []pattern) {
	for _, part := range parts {
		out = append(out, p.file.parts[part]...)
	}
	return out
}

// users answers, for each line, a file of it that may break a law: no test,
// and one that fits. One a reader put in a unit comes first. A line for code
// the repository does not hold has none, since such code uses nothing here.
func (p *prover) users(parts []string, fits func(facts.ID) bool) (out []facts.ID) {
	for _, line := range p.patterns(parts) {
		var best facts.ID
		for _, file := range p.code.paths {
			id, unit := facts.File(file), p.code.in[file]
			if !line.path(file) && !line.unit(unit) || p.code.tests[id] || !fits(id) {
				continue
			}
			if best.IsZero() || !unit.IsZero() {
				best = id
			}
			if !unit.IsZero() {
				break
			}
		}
		if !best.IsZero() {
			out = append(out, best)
		}
	}
	return out
}

// used answers, for each line, what a link into it leads to. A package
// nobody uses yet is made up, since a law may keep out what never came in.
func (p *prover) used(parts []string) (out []facts.ID) {
	all := p.group(parts, true)
	for _, line := range p.patterns(parts) {
		var best facts.ID
		if line.here {
			for _, file := range p.code.paths {
				if !line.path(file) {
					continue
				}
				if to := p.code.leads(file); best.IsZero() || all.holds(to) {
					best = to
				}
				if all.holds(best) {
					break
				}
			}
		} else if i := slices.IndexFunc(p.code.units, line.unit); i >= 0 {
			best = p.code.units[i]
		} else {
			best = line.made()
		}
		if !best.IsZero() {
			out = append(out, best)
		}
	}
	return out
}

// leads answers what an import of a file leads to: its unit where the unit
// is used as one piece, and the file where it is not.
func (c *code) leads(file string) facts.ID {
	if unit := c.in[file]; !unit.IsZero() && !unit.Wide() {
		return unit
	}
	return facts.File(file)
}

// made is a package a line names, made up.
func (p pattern) made() facts.ID {
	toolchain, name := p.toolchain, p.name
	if toolchain == "" {
		toolchain = onPaper
	}
	if name == "" {
		name = stranger.Path()
	}
	return facts.Unit(toolchain, name)
}

// circle is two modules of the law that use each other.
func (p *prover) circle() []facts.Link {
	in := p.group(p.law.Parts, true)
	modules := history.Modules(p.code.m)
	var file, module facts.ID
	for _, at := range p.code.paths {
		id := facts.File(at)
		if p.code.tests[id] || !in.holds(modules[id]) {
			continue
		}
		if file.IsZero() {
			file, module = id, modules[id]
		} else if modules[id] != module {
			return []facts.Link{link(file, p.code.leads(at)), link(id, p.code.leads(file.Path()))}
		}
	}
	return nil
}
