package ties

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
)

// Part is what a question is about: a file, a unit, or a directory that is
// no unit, with everything under it.
type Part struct {
	ID facts.ID
	// Files are the part's own. A part the repository only uses has none.
	Files map[facts.ID]bool
}

// NotFound says a name leads to no part, or to more than one.
type NotFound struct {
	Name string
	// Near are parts that may have been meant, at most a few. When the name
	// means several parts, they are those.
	Near    []facts.ID
	Several bool
}

func (e NotFound) Error() string {
	near := make([]string, len(e.Near))
	for i, id := range e.Near {
		if near[i] = id.Label(); e.Several {
			near[i] = id.String()
		}
	}
	if e.Several {
		return fmt.Sprintf("%q names several parts; ask for one of %s", e.Name, strings.Join(near, ", "))
	}
	text := fmt.Sprintf("no part is named %q; name a file or directory by its path from the repository's root, or a package by its name", e.Name)
	if len(near) > 0 {
		text += ", such as " + strings.Join(near, ", ")
	}
	return text
}

// nearest is the most parts NotFound offers.
const nearest = 5

// Find answers the part a person or an agent means: a file or a directory
// by its path from the repository's root, a unit by its name in its
// toolchain, or any part by its whole name on the map. The directory a unit
// sits in means the unit.
func Find(m *facts.Map, name string) (Part, error) {
	if id, err := facts.ParseID(name); err == nil {
		if _, held := m.Part(id); held {
			return partOf(m, id), nil
		}
	}
	clean := path.Clean(name)
	if _, held := m.Part(facts.File(clean)); held {
		return partOf(m, facts.File(clean)), nil
	}
	homes := homesOf(m)
	var here, elsewhere, near []facts.ID
	under := map[facts.ID]bool{}
	for _, p := range m.Parts() {
		id, held := p.ID, !p.In.IsZero()
		switch id.Grain() {
		case facts.GrainFile:
			if clean == "." || strings.HasPrefix(id.Path(), clean+"/") {
				under[id] = true
			}
		case facts.GrainUnit:
			home, placed := homes[id]
			switch {
			case held && (id.Path() == name || placed && home == clean):
				here = append(here, id)
			case !held && id.Path() == name:
				elsewhere = append(elsewhere, id)
			}
		}
		if id.Grain() != facts.GrainRepository && strings.HasSuffix("/"+id.Path(), "/"+clean) {
			near = append(near, id)
		}
	}
	// A name the repository holds comes before one it only uses, and a
	// directory that is no unit comes between the two.
	switch {
	case len(here) == 1:
		return partOf(m, here[0]), nil
	case len(here) > 1:
		return Part{}, NotFound{Name: name, Near: here, Several: true}
	case len(under) > 0:
		return Part{facts.Unit(history.Directory, clean), under}, nil
	case len(elsewhere) == 1:
		return partOf(m, elsewhere[0]), nil
	case len(elsewhere) > 1:
		return Part{}, NotFound{Name: name, Near: elsewhere, Several: true}
	}
	slices.SortFunc(near, func(a, b facts.ID) int {
		return cmp.Or(cmp.Compare(len(a.Path()), len(b.Path())), cmp.Compare(a.String(), b.String()))
	})
	return Part{}, NotFound{Name: name, Near: near[:min(len(near), nearest)]}
}

// partOf is the part itself, with the files in it. A symbol is asked about
// through its file.
func partOf(m *facts.Map, id facts.ID) Part {
	id = m.Holder(id)
	part := Part{id, map[facts.ID]bool{}}
	for _, p := range m.Parts() {
		if p.ID.Grain() == facts.GrainFile && (p.ID == id || p.In == id || id.Grain() == facts.GrainRepository) {
			part.Files[p.ID] = true
		}
	}
	return part
}

// homesOf answers the directory of each unit that holds files: the deepest
// one that all of them are under.
func homesOf(m *facts.Map) map[facts.ID]string {
	homes := map[facts.ID]string{}
	for _, p := range m.Parts() {
		if p.ID.Grain() != facts.GrainFile || p.In.Grain() != facts.GrainUnit {
			continue
		}
		dir := path.Dir(p.ID.Path())
		if home, held := homes[p.In]; held {
			for home != "." && dir != home && !strings.HasPrefix(dir, home+"/") {
				home = path.Dir(home)
			}
			dir = home
		}
		homes[p.In] = dir
	}
	return homes
}
