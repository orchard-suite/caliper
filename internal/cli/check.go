package cli

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
	"github.com/orchard-suite/caliper/internal/whatif"
)

// runCheck tries an import on paper and says what it would break. It gates
// nothing, so a law it would break is an answer and no failure.
func runCheck(c *call) int {
	t, fs := newTarget(c)
	t.takesWord("part", "what would import: a file, written yet or not, or a package or directory, for all its files")
	uses := fs.String("uses", "", "what it would import: a `name` as code writes it, or a part here")
	instead := fs.String("instead-of", "", "the `name` of what it would stop importing, to move an import")
	from := fs.Int("from", 1, "the `row` to start at")
	if code, ok := t.parse(); !ok {
		return code
	}
	if t.word == "" || *uses == "" {
		return t.refuse(errors.New("name the part that would import, and what it would import with uses"))
	}
	var file *laws.File
	var a *whatif.Answer
	err := t.open(func(checkout *read.Checkout) (err error) {
		if file, err = t.laws(checkout); err != nil {
			return err
		}
		m, err := t.mapOf(checkout, t.commit, nil)
		if err != nil {
			return err
		}
		a, err = whatif.Try(m, file, whatif.Change{Part: t.word, Uses: *uses, InsteadOf: *instead},
			func(file, name string) (*facts.Map, error) { return checkout.Draft(c.ctx, t.commit, file, name) })
		return err
	})
	if err != nil {
		return t.fail(err)
	}
	rows := checkRows(a)
	if *from < 1 || *from > max(1, len(rows)) {
		return t.refuse(fmt.Errorf("--from %d is not one of the %d rows", *from, len(rows)))
	}
	fmt.Fprint(c.stdout, page(checkHead(t, a, file != nil), rows, *from, func(next int) string {
		return t.again("from", strconv.Itoa(next))
	}))
	return exitOK
}

// checkHead says what was tried, and what it comes to.
func checkHead(t *target, a *whatif.Answer, lawful bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "On paper at %s: %s uses %s", t.name(), partLabel(a.Part.ID), partLabel(a.Uses))
	if chain := a.Uses.Toolchain(); chain != "" {
		b.WriteString(" (" + chain + ")")
	}
	if !a.InsteadOf.IsZero() {
		b.WriteString(" instead of " + partLabel(a.InsteadOf))
	}
	b.WriteString(".\n")
	breaks, already := 0, 0
	for _, l := range a.Laws {
		if len(l.New) > 0 {
			breaks++
		} else if len(l.Standing) > 0 {
			already++
		}
	}
	switch {
	case !lawful:
		fmt.Fprintf(&b, "The repository has no laws to break: it holds no %s.\n", laws.Path)
	case breaks > 0:
		fmt.Fprintf(&b, "It would break %d of %s.\n", breaks, count(a.Judged, "law", "laws"))
	default:
		fmt.Fprintf(&b, "It would break none of %s anew.\n", count(a.Judged, "law", "laws"))
	}
	if already > 0 {
		fmt.Fprintf(&b, "That import is there now, and breaks %s already.\n", count(already, "law", "laws"))
	}
	if n := len(a.Cycles.New) + len(grown(a)); n > 0 {
		fmt.Fprintf(&b, "It would make or grow %s.\n", count(n, "cycle", "cycles"))
	} else {
		b.WriteString("It would make no cycle.\n")
	}
	switch {
	case a.Already == len(a.Links):
		b.WriteString("Note: the code has that import already.\n")
	case a.Tests:
		b.WriteString("Note: only tests would import it. A test breaks no law and closes no cycle.\n")
	}
	if a.NewFile {
		b.WriteString("Note: nobody has written that file yet.\n")
	}
	if !a.Known {
		b.WriteString("Note: nothing here holds or uses what it would import yet, so check its name.\n")
	}
	var blind []string
	for _, r := range a.Blind {
		blind = append(blind, r.Law.Name)
	}
	if n := len(blind); n > 0 {
		if n > partsShown {
			blind = append(blind[:partsShown], fmt.Sprintf("and %d more", n-partsShown))
		}
		fmt.Fprintf(&b, "Note: not judged in full, and caliper laws says why: %s.\n", strings.Join(blind, ", "))
	}
	return b.String()
}

// grown are the cycles more parts would join.
func grown(a *whatif.Answer) (out []string) {
	for _, c := range a.Cycles.Changed {
		if len(c.Joined) > 0 {
			out = append(out, fmt.Sprintf("a cycle would grow to %s; joined by %s", cycleText(c.Is), some(c.Joined)))
		}
	}
	return out
}

// checkRows are each law the change would break, with its fix, then the
// cycles, then what the change would mend.
func checkRows(a *whatif.Answer) []string {
	var rows, mended []string
	for _, l := range a.Laws {
		if len(l.Ended) > 0 {
			mended = append(mended, fmt.Sprintf("%s: %s would end", l.Name, count(len(l.Ended), "break", "breaks")))
		}
		breaks := slices.Concat(l.New, l.Standing)
		if len(breaks) == 0 {
			continue
		}
		title := l.Name + ": " + count(len(l.New), "new break", "new breaks")
		if n := len(l.Standing); n > 0 {
			title += fmt.Sprintf(", %d there already", n)
		}
		rows = append(append(rows, title), lawText(l.Law)...)
		rows = append(rows, breakRows(breaks, breaksShown)...)
		if more := len(breaks) - breaksShown; more > 0 {
			rows = append(rows, fmt.Sprintf("  and %d more like them", more))
		}
	}
	for _, c := range a.Cycles.New {
		rows = append(rows, "new cycle of "+cycleText(c))
	}
	rows = append(rows, grown(a)...)
	for _, c := range a.Cycles.Gone {
		mended = append(mended, "a cycle would end: "+cycleText(c))
	}
	for _, c := range a.Cycles.Changed {
		if len(c.Left) > 0 {
			mended = append(mended, "parts would leave a cycle: "+some(c.Left))
		}
	}
	return append(rows, mended...)
}
