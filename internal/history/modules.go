// Package history is the engine that answers from a repository's changes:
// where they pile up. It works on a map alone, runs no git, and prints
// nothing.
package history

import (
	"path"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Directory is the toolchain of a module that no reader named: a directory
// and the files right in it.
const Directory = "directory"

// Modules answers the module each file on the map belongs to: the unit a
// reader put it in, or its directory where none did or where the unit is a
// wide one. So every repository has modules, in any language, and no module
// is a whole system because its language publishes it as one. A module made of a directory is never on the map
// itself, so a reader that later names a unit there clashes with nothing.
func Modules(m *facts.Map) map[facts.ID]facts.ID {
	modules := map[facts.ID]facts.ID{}
	for _, p := range m.Parts() {
		switch {
		case p.ID.Grain() != facts.GrainFile:
		case p.In.Grain() == facts.GrainUnit && !p.In.Wide():
			modules[p.ID] = p.In
		default:
			modules[p.ID] = facts.Unit(Directory, path.Dir(p.ID.Path()))
		}
	}
	return modules
}

// Label names a module to a person. A directory ends with a slash, so it is
// never taken for a package.
func Label(id facts.ID) string {
	if id.Toolchain() == Directory {
		return id.Label() + "/"
	}
	return id.Label()
}
