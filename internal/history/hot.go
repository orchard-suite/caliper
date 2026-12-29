package history

import (
	"cmp"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Hot is one module and how hot it is.
type Hot struct {
	Module facts.ID
	// Changes is how many commits touched the module. A commit counts once,
	// however many of the module's files it touched.
	Changes int
	// Lines is how many lines its files hold now.
	Lines int
}

// Heat is changes times size: a module is hot when it is big and changes
// often.
func (h Hot) Heat() int { return h.Changes * h.Lines }

// Hottest answers every module, hottest first. Every commit counts: one that
// touched the whole repository adds one to each module, so it favors none.
func Hottest(m *facts.Map) []Hot {
	modules := Modules(m)
	held := map[facts.ID]*Hot{}
	for _, module := range modules {
		held[module] = &Hot{Module: module}
	}
	for _, f := range m.Measures() {
		if module, isFile := modules[f.Part]; isFile && f.Kind == facts.KindLines {
			held[module].Lines += int(f.Value)
		}
	}
	for _, c := range m.Changes() {
		touched := map[facts.ID]bool{}
		for _, t := range c.Files {
			if module := modules[t.File]; !touched[module] {
				touched[module] = true
				held[module].Changes++
			}
		}
	}
	hot := make([]Hot, 0, len(held))
	for _, h := range held {
		hot = append(hot, *h)
	}
	slices.SortFunc(hot, func(a, b Hot) int {
		return cmp.Or(cmp.Compare(b.Heat(), a.Heat()), cmp.Compare(b.Changes, a.Changes),
			cmp.Compare(a.Module.String(), b.Module.String()))
	})
	return hot
}
