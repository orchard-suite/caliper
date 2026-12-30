package delta

import (
	"path"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/laws"
)

// Plan is what a change was agreed to touch, and the paths it did.
type Plan struct {
	Scope *laws.Scope
	Paths []string
}

// Reach is how a change stands against its plan.
type Reach struct {
	// Parts is how many parts the change touched.
	Parts int
	// Past are the ones with a file the plan does not name.
	Past []Past
}

// Past is a part a change touched past its plan.
type Past struct {
	// Name is the part as a plan would name it.
	Name string
	// Files are the paths there that the plan does not name.
	Files []string
}

// reach sorts what a change touched by the part it is in: the module that
// holds it after the change, or held it before where it is gone. So a part
// the change made, moved, or took away is touched as an edited one is.
func reach(was, is *facts.Map, plan Plan) *Reach {
	before, after := history.Modules(was), history.Modules(is)
	home := map[facts.ID]string{}
	for _, modules := range []map[facts.ID]facts.ID{before, after} {
		for file, module := range modules {
			dir := path.Dir(file.Path())
			if known, held := home[module]; held && known != dir {
				dir = "" // its files are in several, so no one directory is it
			}
			home[module] = dir
		}
	}
	name := func(module facts.ID) string {
		dir, held := home[module]
		switch {
		case module.Toolchain() == history.Directory:
			dir = module.Path()
		case !held || dir == "":
			return module.Path()
		}
		if dir == "." {
			return "."
		}
		return "./" + dir
	}
	r := &Reach{}
	past := map[string][]string{}
	touched := map[string]bool{}
	for _, file := range plan.Paths {
		module, held := after[facts.File(file)]
		if !held {
			module, held = before[facts.File(file)]
		}
		if !held { // a link or a submodule, which is no file of the map
			module = facts.Unit(history.Directory, path.Dir(file))
		}
		part := name(module)
		touched[part] = true
		if !plan.Scope.Holds(file, module) {
			past[part] = append(past[part], file)
		}
	}
	r.Parts = len(touched)
	for part, files := range past {
		r.Past = append(r.Past, Past{part, files})
	}
	slices.SortFunc(r.Past, func(a, b Past) int { return strings.Compare(a.Name, b.Name) })
	return r
}
