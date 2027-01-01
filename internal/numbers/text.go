package numbers

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/graph"
	"github.com/orchard-suite/caliper/internal/history"
)

// shown is the most rows a text lists. What a catalog gets is a handful of
// names and never the map.
const shown = 5

// nameLimit is the most characters one name takes in a text.
const nameLimit = 120

// noChange is why a number read from history is not known.
const noChange = "Not known: the history names no file that is still there."

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// short cuts out the middle of a long name.
func short(text string) string {
	if all := []rune(text); len(all) > nameLimit {
		half := (nameLimit - len("...")) / 2
		text = string(all[:half]) + "..." + string(all[len(all)-half:])
	}
	return text
}

// name writes a part's name as code, on one line.
func name(text string) string { return "`" + strings.ReplaceAll(short(text), "`", "'") + "`" }

func part(id facts.ID) string { return name(history.Label(id)) }

// few names the first laws of a list.
func few(names []string) string {
	var out []string
	for _, n := range names[:min(shown, len(names))] {
		out = append(out, name(n))
	}
	if more := len(names) - shown; more > 0 {
		out = append(out, fmt.Sprintf("and %d more", more))
	}
	return strings.Join(out, ", ")
}

// list writes a head, the first rows under it, and how many are left.
func list(head string, rows []string) string {
	if len(rows) == 0 {
		return head
	}
	text := head + "\n"
	for _, r := range rows[:min(shown, len(rows))] {
		text += "\n- " + r
	}
	if more := len(rows) - shown; more > 0 {
		text += fmt.Sprintf("\n\nAnd %d more.", more)
	}
	return text
}

// Text names the kinds met most, in plain words on one line.
func (f Found) Text() string {
	if !f.Known {
		return ""
	}
	if len(f.Kinds) == 0 {
		return "None."
	}
	most := slices.Clone(f.Kinds)
	slices.SortStableFunc(most, func(a, b Kind) int { return cmp.Compare(b.Count, a.Count) })
	var out []string
	for _, k := range most[:min(shown, len(most))] {
		out = append(out, fmt.Sprintf("%s %s: %d", short(k.Checker), short(k.Rule), k.Count))
	}
	if more := len(most) - shown; more > 0 {
		out = append(out, "and "+count(more, "more kind", "more kinds"))
	}
	return strings.Join(out, ", ")
}

func breaksText(total, all int, broken, unjudged []Law) string {
	head := fmt.Sprintf("No break of %s.", count(all, "law", "laws"))
	if total > 0 {
		head = fmt.Sprintf("%s, of %d of %s.", count(total, "break", "breaks"), len(broken), count(all, "law", "laws"))
	}
	if len(unjudged) > 0 {
		var names []string
		for _, l := range unjudged {
			names = append(names, l.Name)
		}
		head += " Not judged in full, so there may be more: " + few(names) + "."
	}
	var rows []string
	for _, l := range broken {
		rows = append(rows, fmt.Sprintf("%s: %s, %d of them in %s", name(l.Name),
			count(l.Breaks, "break", "breaks"), l.Parts[0].Breaks, name(l.Parts[0].Part)))
	}
	return list(head, rows)
}

func bundleText(b bundle) string {
	ends := "That ends " + count(b.breaks, "break", "breaks")
	if b.cycle {
		ends = "That ends at least " + count(b.breaks, "break", "breaks")
	}
	return fmt.Sprintf("Cut %s: %s uses %s. %s of %s. No two other parts have fewer to cut.",
		count(len(b.links), "link", "links"), part(b.from), part(b.to), ends, few(b.laws))
}

func spreadText(s history.Spread) string {
	return fmt.Sprintf("The geometric mean over the newest %s. %d stayed in one module. The widest touched %s: `%.12s`.",
		count(s.Changes, "change", "changes"), s.Within, count(s.WidestModules, "module", "modules"), s.Widest)
}

// tangleText names the links to cut so that no cycle is left. That a tangle
// spreads changes is why it comes first, and by how much is not proven.
func tangleText(cycles []graph.Cycle) string {
	links, proven := 0, true
	var rows []string
	for _, c := range cycles {
		proven = proven && c.Cheapest
		for _, e := range c.Cut {
			links += len(e.Links)
			rows = append(rows, fmt.Sprintf("%s uses %s: %s", part(e.From), part(e.To), count(len(e.Links), "link", "links")))
		}
	}
	how := "No cut with fewer links does that."
	if !proven {
		how = "This cut is good, and not proven the smallest."
	}
	return list(fmt.Sprintf("Cut %s, and no module uses itself through others (%s now). %s How far it lowers the spread is not proven.",
		count(links, "link", "links"), count(len(cycles), "cycle", "cycles"), how), rows)
}

// pairsText names the modules that change together most.
func pairsText(pairs []history.ModulePair) string {
	const head = "No module uses itself through others, so there is no cycle to cut."
	var rows []string
	for _, p := range pairs {
		if p.Both > 1 {
			rows = append(rows, fmt.Sprintf("%s and %s: %s", part(p.A), part(p.B), count(p.Both, "change", "changes")))
		}
	}
	if len(rows) == 0 {
		return head + " No two modules changed together more than once."
	}
	return list(head+" Look at the line between the modules that change together most. That moving it is the cheapest way is not proven.",
		rows[:min(shown, len(rows))])
}

func tiesText(t history.Ties) string {
	head := count(len(t.Hidden), "pair", "pairs") + " of files often change together with no link between them."
	if !t.Links {
		head += " No reader knows links in this code, so some may have one."
	}
	var rows []string
	for _, p := range t.Hidden {
		rows = append(rows, fmt.Sprintf("%s and %s: together in %d of %s", part(p.A), part(p.B), p.Both, count(p.Either, "change", "changes")))
	}
	return list(head, rows)
}

func tieText(p history.Pair) string {
	return fmt.Sprintf("Start with the pair that changes together most, in %d of %s: %s and %s. "+
		"Put what they share in one place, or make the link between them show in the code. That ends this pair. That it is the cheapest to end is not proven.",
		p.Both, count(p.Either, "change", "changes"), part(p.A), part(p.B))
}
