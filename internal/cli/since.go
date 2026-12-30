package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/delta"
	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
)

// changed is what is new, gone, or changed between two commits, the biggest
// parts first.
func changed(t *target, was *before, then, now view) (string, []string) {
	d := delta.Between(was.carried, now.m)
	l := delta.Layouts(was.carried, then.graph, now.graph, then.layers.Cycles, now.layers.Cycles)
	r := &changeRows{level: now.level, count: map[string]int{}}
	r.layout(l)
	r.facts(d)
	shown := len(r.rows) - r.derived

	var b strings.Builder
	fmt.Fprintf(&b, "From %.12s to %s, facts: %d new, %d gone, %d changed, %d moved.\n",
		was.commit, t.name(), r.count[isNew], r.count[isGone], r.count[isChanged], r.count[isMoved])
	_, many := now.parts()
	fmt.Fprintf(&b, "%s%s: %s. Links between them: %s. Links that point up: %s. Layers: %s. Cycles: %s.\n",
		strings.ToUpper(many[:1]), many[1:], step(len(then.graph.Parts), len(now.graph.Parts)),
		step(links(then.graph.Edges), links(now.graph.Edges)), step(links(then.layers.Up()), links(now.layers.Up())),
		step(then.layers.Count, now.layers.Count), step(len(then.layers.Cycles), len(now.layers.Cycles)))
	if then.spans && now.spans {
		fmt.Fprintf(&b, "Change spread: %.1f to %.1f modules touched by a typical change.\n", then.spread.Modules, now.spread.Modules)
	}
	b.WriteString(t.cutOff())
	if rest := d.Len() - shown; rest > 0 {
		next := facts.GrainFile
		if now.level == facts.GrainRepository {
			next = facts.GrainUnit
		}
		fmt.Fprintf(&b, "Not shown at this level: %s. To see more: %s\n", count(rest, "fact", "facts"),
			t.again("since", was.commit, "level", string(next)))
	}
	return b.String(), r.lines()
}

// grains are the sizes of part, the biggest first.
var grains = []facts.Grain{facts.GrainRepository, facts.GrainUnit, facts.GrainFile, facts.GrainSymbol}

// The words for what became of a fact.
const (
	isNew     = "new"
	isGone    = "gone"
	isChanged = "changed"
	isMoved   = "moved"
)

// changeRows gathers a row for each thing a level shows.
type changeRows struct {
	level facts.Grain
	rows  []changeRow
	// derived is how many of the rows are no facts of the map: what facts on
	// smaller parts add up to.
	derived int
	count   map[string]int // of every fact, shown or not
}

func (r *changeRows) row(how, kind, text string) {
	r.rows = append(r.rows, changeRow{kind, fmt.Sprintf("%-7s  %-8s  %s", how, kind, text)})
}

type changeRow struct{ kind, text string }

// kinds are what a row can be about, in the order the rows are read: the
// biggest parts first, and what follows from the rest last.
var kinds = []string{"cycle", "unit", "use", "outside", "file", "symbol", "link", "finding", "owner", "coverage", "measure", "commit"}

// lines are the rows in that order.
func (r *changeRows) lines() []string {
	slices.SortStableFunc(r.rows, func(a, b changeRow) int {
		return cmp.Compare(slices.Index(kinds, a.kind), slices.Index(kinds, b.kind))
	})
	out := make([]string, len(r.rows))
	for i, row := range r.rows {
		out[i] = row.text
	}
	return out
}

// layout adds what became of the cycles, and among units, of the directories
// that stand for one and of which unit uses which. Among files those are
// facts of the map.
func (r *changeRows) layout(l delta.Layout) {
	if r.level == facts.GrainRepository {
		return
	}
	for _, c := range l.Cycles.New {
		text := "of " + cycleText(c) + "; " + cutText(c)
		if len(c.Cut) == 1 {
			text += ": " + useText(c.Cut[0])
		}
		r.row(isNew, "cycle", text)
	}
	for _, c := range l.Cycles.Gone {
		r.row(isGone, "cycle", "of "+cycleText(c))
	}
	for _, c := range l.Cycles.Changed {
		text := fmt.Sprintf("of %d is now of %d", len(c.Was.Parts), len(c.Is.Parts))
		if len(c.Joined) > 0 {
			text += "; joined: " + some(c.Joined)
		}
		if len(c.Left) > 0 {
			text += "; left: " + some(c.Left)
		}
		r.row(isChanged, "cycle", text+"; "+cutText(c.Is))
	}
	if r.level == facts.GrainUnit {
		directory := func(how string, ids []facts.ID) {
			for _, id := range ids {
				if id.Toolchain() == history.Directory {
					r.row(how, "unit", short(moduleLabel(id)))
				}
			}
		}
		directory(isNew, l.Parts.New)
		directory(isGone, l.Parts.Gone)
		for _, e := range l.Edges.New {
			r.row(isNew, "use", useText(e))
		}
		for _, e := range l.Edges.Gone {
			r.row(isGone, "use", useText(e))
		}
	}
	r.derived = len(r.rows)
}

// facts adds a row for each fact on a part no smaller than the level, and
// counts them all.
func (r *changeRows) facts(d delta.Delta) {
	for _, p := range d.Moved {
		r.fact(isMoved, said{grain: p.Is.Grain(), kind: string(p.Is.Grain()), text: short(p.Was.Label()) + " to " + short(p.Is.Label())})
	}
	add(r, d.Parts, func(p facts.Part) said {
		s := said{grain: p.ID.Grain(), kind: string(p.ID.Grain()), text: short(moduleLabel(p.ID))}
		switch {
		case p.In.IsZero():
			s.kind = "outside"
			if s.grain == facts.GrainUnit {
				s.value = p.ID.Toolchain()
			}
		case p.In.Grain() != facts.GrainRepository:
			s.value = "in " + short(moduleLabel(p.In))
		case s.grain == facts.GrainFile:
			s.value = "in no unit"
		}
		return s
	})
	add(r, d.Links, func(l facts.Link) said {
		var by []string
		for _, from := range l.Sources {
			by = append(by, fmt.Sprintf("%s by %s", from.Provenance, from.Reader))
		}
		return said{
			grain: grains[max(slices.Index(grains, l.From.Grain()), slices.Index(grains, l.To.Grain()))],
			kind:  "link", text: fmt.Sprintf("%s %s %s", short(moduleLabel(l.From)), l.Kind, short(moduleLabel(l.To))),
			value: strings.Join(by, " and "), quiet: true,
		}
	})
	add(r, d.Findings, func(f facts.Finding) said {
		return about(f.Part, "finding", f.Checker+" "+f.Rule, count(f.Count, "time", "times"))
	})
	add(r, d.Owners, func(f facts.Owner) said { return about(f.Part, "owner", f.Owner, "") })
	add(r, d.Coverage, func(f facts.Coverage) said {
		return about(f.Part, "coverage", "lines", fmt.Sprintf("ran %s, missed %s", f.Ran, f.Missed))
	})
	add(r, d.Measures, func(f facts.Measure) said {
		return about(f.Part, "measure", f.Kind, strconv.FormatFloat(f.Value, 'f', -1, 64))
	})
	// A commit is about the files it touched.
	add(r, d.Changes, func(c facts.Change) said {
		return said{grain: facts.GrainFile, kind: "commit", text: fmt.Sprintf("%.12s", c.Commit),
			value: fmt.Sprintf("%s, %s", day(c.When), count(len(c.Files), "file", "files"))}
	})
}

// said is a fact in words.
type said struct {
	grain facts.Grain // the size of the smallest part it is about
	kind  string
	text  string // what names it
	value string // what it says, which can change
	quiet bool   // the value is worth saying only when it changed
}

func about(part facts.ID, kind, name, value string) said {
	return said{grain: part.Grain(), kind: kind, text: short(moduleLabel(part)) + " " + short(name), value: short(value)}
}

func (s said) String() string {
	if s.value == "" || s.quiet {
		return s.text
	}
	return s.text + ": " + s.value
}

func add[F any](r *changeRows, set delta.Set[F], say func(F) said) {
	for _, f := range set.New {
		r.fact(isNew, say(f))
	}
	for _, f := range set.Gone {
		r.fact(isGone, say(f))
	}
	for _, p := range set.Changed {
		s := say(p.Is)
		s.value, s.quiet = say(p.Was).value+" to "+s.value, false
		r.fact(isChanged, s)
	}
}

// fact counts a fact, and adds its row when the level shows it.
func (r *changeRows) fact(how string, s said) {
	r.count[how]++
	if r.level != facts.GrainRepository && slices.Index(grains, s.grain) <= slices.Index(grains, r.level) {
		r.row(how, s.kind, s.String())
	}
}

// step is a count before and after.
func step(was, is int) string {
	if was == is {
		return strconv.Itoa(is)
	}
	return fmt.Sprintf("%d to %d", was, is)
}
