package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/delta"
	"github.com/orchard-suite/caliper/internal/facts"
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
	var untouched map[string]bool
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
		if t.findings = len(file.Checkers())+len(old.Checkers()) > 0; t.findings {
			if checked, err := t.checked(checkout); err != nil {
				return err
			} else if !checked {
				return fmt.Errorf("a law holds what checkers find, and nothing says what they find in %s. "+
					"Run them on it, and name the SARIF they wrote in %s, which speaks for the working tree, or for HEAD when nothing is edited", t.name(), findingsVar)
			}
			t.onto = base
		}
		was, m, err := t.beside(checkout, base, nil)
		if err != nil {
			return err
		}
		if err := looked(was.m, m, old, file, base); err != nil {
			return err
		}
		g = delta.AtGate(was.carried, delta.Tree{Map: was.m, Laws: old}, delta.Tree{Map: m, Laws: file}, plan)
		if t.findings {
			untouched, err = t.untouched(checkout, base, g)
		}
		return err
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
	rows := append(gateRows(g, untouched, c.getenv(ontoVar) != ""), pastRows(t, g.Reach, plans, *onto)...)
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

// looked says why what checkers find cannot be judged. A checker that did not
// run looks like one that found nothing, and the gate fails closed.
func looked(was, is *facts.Map, old, file *laws.File, base string) error {
	ran := is.Ran()
	for _, name := range slices.Concat(file.Checkers(), old.Checkers()) {
		if slices.Contains(ran, name) {
			continue
		}
		held := "no checker's"
		if len(ran) > 0 {
			held = "those of " + strings.Join(ran, ", ")
		}
		return fmt.Errorf("a law holds what %q finds, and the findings in %s are %s. Run it, or spell it as it names itself. "+
			"To drop it, land the edit that takes it out of the law first", name, findingsVar, held)
	}
	// A checker the law it met did not hold has its first look now. One that
	// was held has an old set, and it is missing.
	before := was.Ran()
	for _, name := range old.Checkers() {
		if !slices.Contains(before, name) {
			return fmt.Errorf("a law holds what %q finds, and nothing says what it found on %.12s, so what is new is not known. "+
				"Run it there too and name what it wrote in %s, or have each landing keep its findings with caliper keep", name, base, ontoVar)
		}
	}
	return nil
}

// untouched are the files a checker found something new in that the change
// does not touch.
func (t *target) untouched(c *read.Checkout, base string, g delta.Gate) (map[string]bool, error) {
	files := map[string]bool{}
	note := func(breaks []laws.Break) {
		for _, b := range breaks {
			if b.Found() && b.Finding.Part.Grain() == facts.GrainFile {
				files[b.Finding.Part.Path()] = true
			}
		}
	}
	for _, l := range g.Laws {
		note(l.New)
	}
	for _, l := range g.Edited {
		note(l.New)
	}
	if len(files) == 0 {
		return nil, nil
	}
	touched, err := c.Touched(t.call.ctx, base, t.commit)
	for _, file := range touched {
		delete(files, file)
	}
	return files, err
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
	for _, name := range firstLooks(e.Laws) {
		finds := map[string]bool{} // two laws may hold one checker
		for _, l := range e.Laws {
			for _, s := range l.Standing {
				if s.Found() && s.Finding.Checker == name {
					finds[strings.TrimPrefix(s.Name(), s.Law)] = true
				}
			}
		}
		fmt.Fprintf(&b, "Note: this is the first look at what %s finds, so all of it is held as old: %s.\n", short(name), count(len(finds), "finding", "findings"))
	}
	loose := 0
	for _, h := range g.Laws {
		for _, b := range h.Breaks {
			if b.Found() && b.Finding.Part == facts.Repository() {
				loose++
			}
		}
	}
	if loose > 0 {
		fmt.Fprintf(&b, "Note: %s in no file of this commit, so one that goes there and one that comes read as no change. A checker that runs elsewhere must write paths from the top of the tree.\n", count(loose, "finding is", "findings are"))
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
func gateRows(g delta.Gate, untouched map[string]bool, both bool) []string {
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
		rows = slices.Concat(rows, []string{h.Law.Law.Name + ": " + why}, brokenText(h.Law.Law), breakRows(h.New), elsewhere(h.New, untouched, both))
	}
	for _, l := range g.Edited {
		rows = slices.Concat(rows, []string{l.Law.Name + ": " + count(len(l.New), "new break", "new breaks") + " of the law as it stood"},
			brokenText(l.Law), breakRows(l.New), elsewhere(l.New, untouched, both),
			[]string{"  A change is judged by the law it met. If the owner agrees to the edit, land it alone first."})
	}
	return rows
}

// elsewhere says which new findings sit in files the change does not touch.
// The change may still have made them, as when it feeds a value to code there.
// Or the checker learned of something old since, which its run on the other
// tree would show. both says it was run there too, and so settles it.
func elsewhere(breaks []laws.Break, untouched map[string]bool, both bool) []string {
	var files []string
	for _, b := range breaks {
		if b.Found() && b.Finding.Part.Grain() == facts.GrainFile && untouched[b.Finding.Part.Path()] {
			files = append(files, short(b.Finding.Part.Label()))
		}
	}
	files = slices.Compact(files)
	if len(files) == 0 {
		return nil
	}
	if both {
		return []string{fmt.Sprintf("  note: the change does not touch %s, and the checker found less there on the tree it lands on. Look at what the change feeds to the code there.", few(files))}
	}
	return []string{fmt.Sprintf("  note: the change does not touch %s. If it feeds nothing to the code there, the checker may have learned of something old: "+
		"run it on the tree the change lands on too, and name what it wrote in %s.", few(files), ontoVar)}
}
