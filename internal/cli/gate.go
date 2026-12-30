package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/delta"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
	"github.com/orchard-suite/caliper/internal/sarif"
)

// runGate stops a change that breaks a law anew, or that touched more than
// its plan named. It is the one command that
// fails on a break, with an exit code of its own.
func runGate(c *call) int {
	t, fs := newTarget(c)
	onto := fs.String("onto", "", "the `branch` or commit the change lands on; left out, the main branch of origin")
	out := fs.String("sarif", "", "a `file` to write what was found to, in SARIF")
	from := fs.Int("from", 1, "the `row` to start at")
	if code, ok := t.parse(); !ok {
		return code
	}
	var g delta.Gate
	var base string
	var file, old *laws.File
	var plans []read.ChangePlan
	err := t.open(func(checkout *read.Checkout) (err error) {
		checkout = checkout.Guarded()
		if base, err = checkout.LandsOn(c.ctx, t.commit, *onto); err != nil {
			return err
		}
		if file, err = t.laws(checkout, t.commit); err != nil {
			return err
		}
		// A law file that was refused before the change judged nothing then.
		if old, err = t.laws(checkout, base); err != nil && !errors.Is(err, errRefused) {
			return err
		}
		var plan *delta.Plan
		if plans, plan, err = t.planned(checkout, base); err != nil {
			return err
		}
		if file == nil && old == nil && plan == nil {
			return nil
		}
		was, m, err := t.beside(checkout, base, nil)
		if err != nil {
			return err
		}
		g = delta.AtGate(was.carried, delta.Tree{Map: was.m, Laws: old}, delta.Tree{Map: m, Laws: file}, plan)
		return nil
	})
	if err != nil {
		return t.fail(err)
	}
	if *out != "" {
		text, err := sarif.Of(g, Version)
		if err == nil {
			err = os.WriteFile(*out, text, 0o644)
		}
		if err != nil {
			return t.fail(err)
		}
	}
	rows := append(gateRows(g), pastRows(t, g.Reach, plans, *onto)...)
	if *from < 1 || *from > max(1, len(rows)) {
		return t.refuse(fmt.Errorf("--from %d is not one of the %d rows", *from, len(rows)))
	}
	fmt.Fprint(c.stdout, page(gateHead(t, base, g, file, old, plans), rows, *from, func(next int) string {
		return t.again("onto", base, "from", strconv.Itoa(next))
	}))
	if g.Stops() {
		return exitStopped
	}
	return exitOK
}

// gateHead says what was judged, and what it comes to.
func gateHead(t *target, base string, g delta.Gate, file, old *laws.File, plans []read.ChangePlan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The gate judges %s by what it adds to %.12s.\n", t.name(), base)
	var broken, over, edited []string
	standing, ended := 0, 0
	var e delta.Effect
	for _, h := range g.Laws {
		e.Laws = append(e.Laws, h.Law)
		standing, ended = standing+len(h.Standing), ended+len(h.Ended)
		if h.Over() {
			over = append(over, h.Law.Law.Name)
		}
	}
	broken, _ = tally(e)
	for _, l := range g.Edited {
		edited = append(edited, l.Law.Name)
	}
	if len(broken) > 0 {
		fmt.Fprintf(&b, "STOP: it breaks %d of %s: %s.\n", len(broken), count(len(g.Laws), "law", "laws"), few(broken))
	}
	if len(over) > 0 {
		fmt.Fprintf(&b, "STOP: more breaks than the ceiling allows: %s.\n", few(over))
	}
	if len(edited) > 0 {
		fmt.Fprintf(&b, "STOP: it breaks a law and edits that law too: %s.\n", few(edited))
	}
	b.WriteString(reachText(g.Reach, plans))
	switch {
	case g.Stops():
	case file == nil && old == nil:
		b.WriteString(noLaws)
	default:
		fmt.Fprintf(&b, "It may land: it breaks none of %s anew.\n", count(len(g.Laws), "law", "laws"))
	}
	if standing+ended > 0 {
		fmt.Fprintf(&b, "Old breaks: %d left, which caliper laws shows, and %d ended.\n", standing, ended)
	}
	switch {
	case old != nil && file == nil:
		fmt.Fprintf(&b, "Note: the change takes %s away, and every law with it.\n", laws.Path)
	case !file.Same(old):
		fmt.Fprintf(&b, "Note: the change edits the laws in %s. Only their owner changes what a law says.\n", laws.Path)
	}
	b.WriteString(blindNote(e))
	return b.String()
}

// gateRows are each law that stops the change, with its fix and every break
// that does.
func gateRows(g delta.Gate) []string {
	var rows []string
	for _, h := range g.Laws {
		var why string
		switch {
		case h.Over():
			why = fmt.Sprintf("%s, and it may have %d", count(len(h.Breaks), "break", "breaks"), h.Limit)
		case len(h.New) > 0:
			why = fmt.Sprintf("%s, %d there already", count(len(h.New), "new break", "new breaks"), len(h.Standing))
		default:
			continue
		}
		rows = slices.Concat(rows, []string{h.Law.Law.Name + ": " + why}, brokenText(h.Law.Law), breakRows(h.New, len(h.New)))
	}
	for _, l := range g.Edited {
		rows = slices.Concat(rows, []string{l.Law.Name + ": " + count(len(l.New), "new break", "new breaks") + " of the law as it stood"},
			brokenText(l.Law), breakRows(l.New, len(l.New)),
			[]string{"  A change is judged by the law it met. If the owner agrees to the edit, land it alone first."})
	}
	return rows
}
