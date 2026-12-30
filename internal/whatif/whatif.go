// Package whatif is the engine that tries a change on paper: it adds a link
// to a map, or moves one, and asks the other engines again. It answers what
// the change would break before anyone makes it. It works on a map alone,
// runs no git, and prints nothing.
package whatif

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/delta"
	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/graph"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/ties"
)

// Change is the change to try, in the words of whoever asks.
type Change struct {
	// Part is what would use something: a file, there or not yet, or a
	// package or a directory, which stands for each of its files.
	Part string
	// Uses is what it would use: a name as the code would import it, or a
	// part of the repository.
	Uses string
	// InsteadOf is what it would stop using, for a link that moves, and empty
	// for one that is added.
	InsteadOf string
}

// Draft answers what a reader would say of a file that imports a name: the
// unit the file is in, whether it is a test, and a link to what the name
// leads to. It answers nothing for a file of no language it knows.
type Draft func(file, name string) (*facts.Map, error)

// Answer is what a change would do.
type Answer struct {
	Part ties.Part
	Uses facts.ID
	// Known says something here holds or uses that already.
	Known bool
	// InsteadOf is zero for a link that is added.
	InsteadOf facts.ID
	// Links are the ones the change makes, and Already how many of them are
	// there now.
	Links   []facts.Link
	Already int
	// NewFile says the part is a file nobody has written, and Tests that only
	// tests would make the links, which break no law and close no cycle.
	NewFile, Tests bool
	// Laws are the ones the change touches, in the file's order, and Judged
	// how many there are in all.
	Laws   []Law
	Judged int
	// Blind are the laws that cannot be judged in full.
	Blind []laws.Result
	// Cycles are what becomes of the cycles between modules.
	Cycles delta.Cycles
}

// Law is what a change does to one law.
type Law struct {
	laws.Law
	// New are breaks the change makes, and Ended ones it ends. Standing are
	// links of the change that are there already and break the law now.
	New, Ended, Standing []laws.Break
}

// Try answers what a change would do to a repository. file is nil where the
// repository keeps no laws.
func Try(m *facts.Map, file *laws.File, change Change, draft Draft) (*Answer, error) {
	t := trial{was: m, draft: draft}
	a := &Answer{}
	var err error
	if a.Part, a.NewFile, err = t.part(change); err != nil {
		return nil, err
	}
	files := t.files(a.Part)
	if len(files) == 0 {
		return nil, fmt.Errorf("the repository does not hold %s, so nothing in it can change what that uses", a.Part.ID.Label())
	}
	if a.Uses, err = t.uses(files[0], change.Uses); err != nil {
		return nil, err
	}
	_, a.Known = t.was.Part(a.Uses)

	is := t.was.Clone()
	kinds := map[facts.ID][]facts.LinkKind{}
	if change.InsteadOf == "" {
		for _, f := range files {
			kinds[f] = []facts.LinkKind{facts.Imports}
		}
	} else if a.InsteadOf, err = t.cut(is, files, change.InsteadOf, kinds); err != nil {
		return nil, err
	} else if a.InsteadOf == a.Uses {
		return nil, fmt.Errorf("%q and %q are the same part", change.Uses, change.InsteadOf)
	} else if len(kinds) == 0 {
		return nil, fmt.Errorf("%s does not use %s, so there is no link to move", a.Part.ID.Label(), a.InsteadOf.Label())
	}
	if err := is.AddPart(facts.Part{ID: a.Uses, In: t.in(a.Uses)}); err != nil {
		return nil, err
	}
	there := map[string]bool{}
	for _, l := range t.was.Links() {
		there[l.Name()] = true
	}
	a.Tests = true
	tests := t.was.Tests()
	for _, f := range files {
		// What is in the part it would use is used with no link to say so.
		if f == a.Uses || t.in(f) == a.Uses {
			continue
		}
		for _, kind := range kinds[f] {
			l := facts.Link{From: f, To: a.Uses, Kind: kind, Sources: []facts.Source{{Provenance: facts.Declared, Reader: reader}}}
			if err := is.AddLink(l); err != nil {
				return nil, err
			}
			a.Links = append(a.Links, l)
			a.Tests = a.Tests && tests[f]
			if there[l.Name()] {
				a.Already++
			}
		}
	}
	if len(a.Links) == 0 {
		return nil, fmt.Errorf("%s is in %s already, and a part uses itself with no import", a.Part.ID.Label(), a.Uses.Label())
	}
	if file != nil {
		a.judge(file, t.was, is)
	}
	before, after := graph.Of(t.was, facts.GrainUnit), graph.Of(is, facts.GrainUnit)
	same := &facts.Carried{Kept: t.was, Lost: facts.New()}
	a.Cycles = delta.Layouts(same, before, after, before.Layers().Cycles, after.Layers().Cycles).Cycles
	return a, nil
}

// reader is who says a link that is only on paper.
const reader = "what-if"

// judge asks the laws of both maps, and keeps the ones that differ or that
// the change's own links break.
func (a *Answer) judge(file *laws.File, was, is *facts.Map) {
	own := map[string]bool{}
	for _, l := range a.Links {
		own[l.Name()] = true
	}
	before, after := file.Judge(was), file.Judge(is)
	a.Judged = len(after)
	for i, now := range after {
		if now.Blind() {
			a.Blind = append(a.Blind, now)
		}
		law := Law{Law: now.Law}
		old, left := map[string]bool{}, map[string]bool{}
		for _, b := range before[i].Breaks {
			old[b.Name()] = true
		}
		for _, b := range now.Breaks {
			left[b.Name()] = true
			switch {
			case !old[b.Name()]:
				law.New = append(law.New, b)
			case own[b.Link.Name()]:
				law.Standing = append(law.Standing, b)
			}
		}
		for _, b := range before[i].Breaks {
			if !left[b.Name()] {
				law.Ended = append(law.Ended, b)
			}
		}
		if len(law.New)+len(law.Ended)+len(law.Standing) > 0 {
			a.Laws = append(a.Laws, law)
		}
	}
}

// trial is the map a change is tried on. It gains the file the change is
// about, when nobody has written that yet.
type trial struct {
	was   *facts.Map
	draft Draft
}

func (t *trial) in(id facts.ID) facts.ID {
	p, _ := t.was.Part(id)
	return p.In
}

// part finds the part that would change. A name that leads to none may be a
// file still to be written, which goes where its reader would put it.
func (t *trial) part(change Change) (part ties.Part, isNew bool, err error) {
	part, err = ties.Find(t.was, change.Part)
	var none ties.NotFound
	if err == nil || !errors.As(err, &none) || none.Several {
		return part, false, err
	}
	at := path.Clean(change.Part)
	if path.IsAbs(at) || strings.HasPrefix(at, "../") {
		return part, false, err
	}
	drawn, wrong := t.draft(at, change.Uses)
	if wrong != nil {
		return part, false, wrong
	}
	if drawn == nil {
		return part, false, fmt.Errorf("%w; a file still to be written is named by its whole path, ending and all", err)
	}
	id := facts.File(at)
	t.was = t.was.Clone()
	in := facts.Repository()
	if p, held := drawn.Part(id); held && p.In.Grain() == facts.GrainUnit {
		in = p.In
	}
	if in != facts.Repository() {
		if err := t.was.AddPart(facts.Part{ID: in, In: facts.Repository()}); err != nil {
			return part, false, err
		}
	}
	if err := t.was.AddPart(facts.Part{ID: id, In: in}); err != nil {
		return part, false, err
	}
	for _, f := range drawn.Measures() {
		if f.Part == id {
			if err := t.was.AddMeasure(f); err != nil {
				return part, false, err
			}
		}
	}
	return ties.Part{ID: id, Files: map[facts.ID]bool{id: true}}, true, nil
}

// files are the ones a change to a part is tried in: those a reader put in a
// unit where there are any, and tests only where there is nothing else.
func (t *trial) files(part ties.Part) []facts.ID {
	files := slices.SortedFunc(func(yield func(facts.ID) bool) {
		for id := range part.Files {
			if !yield(id) {
				return
			}
		}
	}, func(a, b facts.ID) int { return cmp.Compare(a.String(), b.String()) })
	tests := t.was.Tests()
	for _, better := range []func(facts.ID) bool{
		func(id facts.ID) bool { return t.in(id).Grain() == facts.GrainUnit },
		func(id facts.ID) bool { return !tests[id] },
	} {
		if slices.ContainsFunc(files, better) {
			files = slices.DeleteFunc(files, func(id facts.ID) bool { return !better(id) })
		}
	}
	return files
}

// named answers the part a name means to a file: what an import of it leads
// to when that is on the map, then a part of the repository, then a package
// nothing here uses yet.
func (t *trial) named(file facts.ID, name string) (ties.Part, error) {
	drawn, err := t.draft(file.Path(), name)
	if err != nil {
		return ties.Part{}, err
	}
	var leads facts.ID
	if drawn != nil {
		for _, l := range drawn.Links() {
			if l.From == file {
				leads = l.To
			}
		}
	}
	if _, held := t.was.Part(leads); held {
		return ties.Find(t.was, leads.String())
	}
	part, err := ties.Find(t.was, name)
	var none ties.NotFound
	if errors.As(err, &none) && !none.Several && !leads.IsZero() {
		return ties.Part{ID: leads}, nil
	}
	return part, err
}

// uses answers what a link to a name would lead to. A file of a package that
// is used as one piece is used through the package.
func (t *trial) uses(file facts.ID, name string) (facts.ID, error) {
	part, err := t.named(file, name)
	if err != nil {
		return facts.ID{}, err
	}
	id := part.ID
	if unit := t.in(id); id.Grain() == facts.GrainFile && unit.Grain() == facts.GrainUnit && !unit.Wide() {
		return unit, nil
	}
	many := id.Grain() == facts.GrainRepository || id.Toolchain() == history.Directory || id.Wide() && !t.in(id).IsZero()
	if many {
		return facts.ID{}, fmt.Errorf("%q holds many parts, and an import leads to one: name the file or the package", name)
	}
	return id, nil
}

// cut takes the links from some files to a part off a map, and notes the
// kinds each file had. The part may be a whole directory.
func (t *trial) cut(is *facts.Map, files []facts.ID, name string, kinds map[facts.ID][]facts.LinkKind) (facts.ID, error) {
	part, err := t.named(files[0], name)
	if err != nil {
		return facts.ID{}, err
	}
	id := part.ID
	if unit := t.in(id); id.Grain() == facts.GrainFile && unit.Grain() == facts.GrainUnit && !unit.Wide() {
		id = unit
	}
	from := map[facts.ID]bool{}
	for _, f := range files {
		from[f] = true
	}
	for _, l := range t.was.Links() {
		to := t.was.Holder(l.To)
		if l.Kind.Mutual() || !from[l.From] || to != id && !part.Files[to] {
			continue
		}
		is.Cut(l)
		if !slices.Contains(kinds[l.From], l.Kind) {
			kinds[l.From] = append(kinds[l.From], l.Kind)
		}
	}
	return id, nil
}
