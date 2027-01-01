package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/graph"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/read"
)

// levels are the sizes of part shape can show.
var levels = []facts.Grain{facts.GrainRepository, facts.GrainUnit, facts.GrainFile}

func runShape(c *call) int {
	t, fs := newTarget(c)
	since := fs.String("since", "", "a `commit` to compare with: name what is new, gone, or changed since it")
	level := fs.String("level", string(facts.GrainUnit), "the `size` of part to show: repository, unit, or file")
	from := fs.Int("from", 1, "the `row` to start at")
	if code, ok := t.parse(); !ok {
		return code
	}
	grain := facts.Grain(*level)
	if !slices.Contains(levels, grain) {
		return t.refuse(fmt.Errorf("%q is no level; it is repository, unit, or file", *level))
	}
	var head string
	var rows, flags []string
	if *since == "" {
		t.hint(*from)
		m, err := t.read(read.History, read.Size)
		if err != nil {
			return t.fail(err)
		}
		head, rows = layout(t, look(m, grain))
		head += t.firstRun(m)
	} else {
		t.findings = true
		was, m, err := t.compare(*since, read.History, read.Size)
		if err != nil {
			return t.fail(err)
		}
		flags = []string{"since", was.commit}
		head, rows = changed(t, was, look(was.m, grain), look(m, grain))
	}
	if *from < 1 || *from > max(1, len(rows)) {
		return t.refuse(fmt.Errorf("--from %d is not one of the %d rows", *from, len(rows)))
	}
	fmt.Fprint(c.stdout, page(head, rows, *from, func(next int) string {
		return t.again(append(slices.Clone(flags), "from", strconv.Itoa(next))...)
	}))
	return exitOK
}

// view is a map at one level.
type view struct {
	m      *facts.Map
	level  facts.Grain
	graph  *graph.Graph
	layers graph.Layers
	spread history.Spread
	spans  bool // the map holds changes, so it has a spread
}

// look asks the engines about a map. A whole repository is told by its
// units, with no row for each.
func look(m *facts.Map, level facts.Grain) view {
	v := view{m: m, level: level}
	grain := level
	if level == facts.GrainRepository {
		grain = facts.GrainUnit
	}
	v.graph = graph.Of(m, grain)
	v.layers = v.graph.Layers()
	v.spread, v.spans = history.SpreadOf(m)
	return v
}

// links is how many links some edges hold.
func links(edges []graph.Edge) (n int) {
	for _, e := range edges {
		n += len(e.Links)
	}
	return n
}

// parts names what the view counts.
func (v view) parts() (one, many string) {
	if v.level == facts.GrainFile {
		return "file", "files"
	}
	return "unit", "units"
}

// layout is what a repository looks like: its cycles, its parts from the top
// layer down, and the cuts that had no room beside their cycles.
func layout(t *target, v view) (string, []string) {
	var b strings.Builder
	one, many := v.parts()
	fmt.Fprintf(&b, "%s at %s, in %s, with %s between them.\n", count(len(v.graph.Parts), one, many), t.name(),
		count(v.layers.Count, "layer", "layers"), count(links(v.graph.Edges), "link", "links"))
	if up := v.layers.Up(); len(up) == 0 {
		b.WriteString("No cycles: each layer uses only the ones under it.\n")
	} else {
		how := "the fewest that can"
		for _, c := range v.layers.Cycles {
			if !c.Cheapest {
				how = "in a good order that is not proven the best"
			}
		}
		fmt.Fprintf(&b, "%s. %s up, %s; cut those and no cycle is left.\n",
			count(len(v.layers.Cycles), "cycle", "cycles"), count(links(up), "link points", "links point"), how)
	}
	var aside []string
	if n := v.graph.Tests; n > 0 {
		aside = append(aside, count(n, "link", "links")+" from tests")
	}
	if n := v.graph.Coarse; n > 0 {
		aside = append(aside, count(n, "link", "links")+" to a whole unit, which only the level unit shows")
	}
	if len(aside) > 0 {
		fmt.Fprintf(&b, "Left out: %s.\n", strings.Join(aside, "; "))
	}
	if len(v.graph.Outside) > 0 {
		fmt.Fprintf(&b, "Used from outside: %s.\n", outside(v.graph.Outside))
	}
	b.WriteString(spreadLines(t, v))
	if v.level == facts.GrainRepository {
		fmt.Fprintf(&b, "Its units: %s\n", t.again("level", string(facts.GrainUnit)))
		return b.String(), nil
	}
	return b.String(), slices.Concat(cycleRows(v), partRows(v), cutRows(v))
}

// outside counts the parts the code uses and the repository does not hold,
// by toolchain.
func outside(ids []facts.ID) string {
	n := map[string]int{}
	var kinds []string
	for _, id := range ids {
		kind := id.Toolchain()
		if n[kind]++; n[kind] == 1 {
			kinds = append(kinds, kind)
		}
	}
	slices.Sort(kinds)
	for i, kind := range kinds {
		kinds[i] = fmt.Sprintf("%d %s", n[kind], kind)
	}
	return strings.Join(kinds, ", ")
}

func spreadLines(t *target, v view) string {
	if !v.spans {
		return "Change spread: none, since this clone's history names no file that is still there.\n"
	}
	s := v.spread
	lines := fmt.Sprintf("Change spread: %.1f modules touched by a typical change, as a geometric mean.\n", s.Modules)
	lines += fmt.Sprintf("Changes read: the newest %d, %s to %s. Stayed in one module: %d. Widest: %d modules, in %.12s.\n",
		s.Changes, day(s.From), day(s.To), s.Within, s.WidestModules, s.Widest)
	return lines + t.cutOff()
}

// cutsShown is how many cuts are named beside their cycle.
const cutsShown = 3

// cycleRows are each cycle, with the first edges to cut under it.
func cycleRows(v view) []string {
	var rows []string
	for _, c := range v.layers.Cycles {
		rows = append(rows, "cycle of "+cycleText(c)+"; "+cutText(c))
		rows = append(rows, cuts(c.Cut[:min(cutsShown, len(c.Cut))])...)
		if more := len(c.Cut) - cutsShown; more > 0 {
			_, many := v.parts()
			rows = append(rows, fmt.Sprintf("  and %d more, after the %s", more, many))
		}
	}
	return rows
}

// cutRows are the cuts cycleRows had no room for.
func cutRows(v view) []string {
	var rows []string
	for _, c := range v.layers.Cycles {
		if len(c.Cut) > cutsShown {
			rows = append(rows, "the rest to cut in the cycle of "+cycleText(c))
			rows = append(rows, cuts(c.Cut[cutsShown:])...)
		}
	}
	return rows
}

// cutText says what it costs to end a cycle.
func cutText(c graph.Cycle) string {
	text := fmt.Sprintf("to end it, cut %s", count(links(c.Cut), "link", "links"))
	if len(c.Cut) > 1 {
		text += fmt.Sprintf(" in %d places", len(c.Cut))
	}
	if c.Cheapest {
		return text + ", the least that can"
	}
	return text + ", not proven the least"
}

func cuts(edges []graph.Edge) []string {
	var rows []string
	for _, e := range edges {
		rows = append(rows, "  cut "+useText(e))
	}
	return rows
}

// useText is an edge with its links, and a file that holds one.
func useText(e graph.Edge) string {
	return fmt.Sprintf("%s -> %s: %s, such as in %s", short(moduleLabel(e.From)), short(moduleLabel(e.To)),
		count(len(e.Links), "link", "links"), short(e.Links[0].From.Label()))
}

func cycleText(c graph.Cycle) string { return fmt.Sprintf("%d: %s", len(c.Parts), some(c.Parts)) }

// partsShown is how many parts a list in a row names.
const partsShown = 6

// some names the first parts of a list, and says how many more it holds.
func some(ids []facts.ID) string {
	var names []string
	for _, id := range ids[:min(partsShown, len(ids))] {
		names = append(names, short(moduleLabel(id)))
	}
	if more := len(ids) - partsShown; more > 0 {
		names = append(names, fmt.Sprintf("and %d more", more))
	}
	return strings.Join(names, ", ")
}

// partRows are the parts from the top layer down, the most used first in
// each. One that neither uses nor is used comes last, in no layer.
func partRows(v view) []string {
	uses, usedBy := map[facts.ID]int{}, map[facts.ID]int{}
	for _, e := range v.graph.Edges {
		uses[e.From]++
		usedBy[e.To]++
	}
	lines, files := sizes(v)
	layer := func(id facts.ID) int {
		if uses[id]+usedBy[id] == 0 {
			return 0
		}
		return v.layers.Of[id]
	}
	parts := slices.Clone(v.graph.Parts)
	slices.SortStableFunc(parts, func(a, b facts.ID) int {
		return cmp.Or(cmp.Compare(layer(b), layer(a)), cmp.Compare(usedBy[b], usedBy[a]))
	})
	one, _ := v.parts()
	table := [][]string{{"layer", "used by", "uses", "files", "lines", one}}
	for _, id := range parts {
		in := "-"
		if n := layer(id); n > 0 {
			in = strconv.Itoa(n)
		}
		table = append(table, []string{in, strconv.Itoa(usedBy[id]), strconv.Itoa(uses[id]),
			strconv.Itoa(files[id]), strconv.Itoa(lines[id]), short(moduleLabel(id))})
	}
	if v.level == facts.GrainFile {
		for i, row := range table {
			table[i] = slices.Delete(row, 3, 4) // Each is one file.
		}
	}
	return align(table)
}

// sizes is how many lines and files each part of a view holds.
func sizes(v view) (lines, files map[facts.ID]int) {
	lines, files = map[facts.ID]int{}, map[facts.ID]int{}
	modules := history.Modules(v.m)
	at := func(file facts.ID) facts.ID {
		if v.level == facts.GrainFile {
			return file
		}
		return modules[file]
	}
	for file := range modules {
		files[at(file)]++
	}
	for _, f := range v.m.Measures() {
		if f.Kind == facts.KindLines && f.Part.Grain() == facts.GrainFile {
			lines[at(f.Part)] += int(f.Value)
		}
	}
	return lines, files
}

// day is the date of a time, the same on every machine.
func day(when int64) string { return time.Unix(when, 0).UTC().Format(time.DateOnly) }
