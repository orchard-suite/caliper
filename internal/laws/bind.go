package laws

import (
	"maps"
	"reflect"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Bond is a law that binds some code.
type Bond struct {
	Law Law
	// Uses says the law limits what the code may use, and Users that it
	// limits what may use the code.
	Uses, Users bool
	// Named says the law names the code. Any other law binds it as it binds
	// the rest of the repository.
	Named bool
}

// Bonds answers the laws that bind some files or packages, the ones that
// name them first. A law binds code that could break it with an import, and
// code it guards. Leave to be used is no bond, and a test is bound by none.
func (f *File) Bonds(m *facts.Map, ids []facts.ID) []Bond {
	c := codeOf(m)
	ids = slices.DeleteFunc(slices.Clone(ids), func(id facts.ID) bool { return c.tests[id] })
	var bonds []Bond
	for _, law := range f.Laws {
		b := Bond{Law: law}
		binds := (&judge{code: c, file: f, law: law}).binds()
		for _, id := range ids {
			uses, users, named := binds(id)
			// Code another repository holds breaks no law of this one.
			if part, _ := m.Part(id); part.In.IsZero() {
				uses = false
			}
			b.Uses, b.Users = b.Uses || uses, b.Users || users
			b.Named = b.Named || named && (uses || users)
		}
		if b.Uses || b.Users {
			bonds = append(bonds, b)
		}
	}
	rank := func(b Bond) int {
		if b.Named {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(bonds, func(a, b Bond) int { return rank(a) - rank(b) })
	return bonds
}

// binds answers how the law binds one file or package.
func (j *judge) binds() func(id facts.ID) (uses, users, named bool) {
	if j.law.Rule == Layers {
		layers := make([]*group, len(j.law.Order))
		for i, parts := range j.law.Order {
			layers[i] = j.group(parts, true)
		}
		return func(id facts.ID) (uses, users, named bool) {
			at := slices.IndexFunc(layers, func(g *group) bool { return g.holds(id) })
			// The top layer may use all of them, and all may use the lowest.
			return at > 0, at >= 0 && at < len(layers)-1, at >= 0
		}
	}
	part, others := j.group(j.law.Parts, true), j.group(j.law.Others, true)
	return func(id facts.ID) (uses, users, named bool) {
		in, other := part.holds(id), others.holds(id)
		switch j.law.Rule {
		case NoCycles:
			return in, in, in
		case UsesOnly:
			return in, false, in
		case NeverUses:
			return in && !other, other, in || other
		case UsedOnlyBy:
			// Every other part is kept out, if a reader knows what it imports.
			_, read := j.code.in[id.Path()]
			return !in && !other && read, in, in
		}
		return false, false, false
	}
}

// Same says two files hold the same laws, however each is written.
func (f *File) Same(other *File) bool { return reflect.DeepEqual(f, other) }

// Joined answers these laws, where each name stands for the code another
// file gives it too. So a law still judges a folder that moved, or a package
// that is new, once a later file names it.
func (f *File) Joined(later *File) *File {
	out := &File{Laws: f.Laws, parts: maps.Clone(f.parts)}
	if later != nil {
		for name, patterns := range later.parts {
			out.parts[name] = slices.Concat(out.parts[name], patterns)
		}
	}
	return out
}
