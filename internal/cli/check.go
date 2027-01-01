package cli

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/delta"
	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
	"github.com/orchard-suite/caliper/internal/review"
	"github.com/orchard-suite/caliper/internal/whatif"
)

// runCheck says which laws a change breaks: one already made, or an import
// nobody has written yet, which it tries on paper. It gates nothing, so a
// broken law is an answer and no failure.
func runCheck(c *call) int {
	t, fs := newTarget(c)
	t.takesWord("part", "the file, written or not, package, or directory that would import")
	uses := fs.String("uses", "", "the `name` it would import, or a part here")
	instead := fs.String("instead-of", "", "the `name` it would drop")
	since := fs.String("since", "", "the `commit` the change starts from; left out, the one before")
	from := fs.Int("from", 1, "the `row` to start at")
	if code, ok := t.parse(); !ok {
		return code
	}
	paper := t.word != "" || *uses != "" || *instead != ""
	switch {
	case paper && (t.word == "" || *uses == ""):
		return t.refuse(errors.New("name the part that would import, and what it would import with uses; or give neither, to check a change already made"))
	case paper && *since != "":
		return t.refuse(errors.New("since is of a change already made, and an import is tried on the code as it stands"))
	}
	var head string
	var rows, flags []string
	err := t.open(func(checkout *read.Checkout) (err error) {
		if paper {
			head, rows, err = t.tried(checkout, whatif.Change{Part: t.word, Uses: *uses, InsteadOf: *instead})
			return err
		}
		var commit string
		if commit, err = t.start(checkout, *since); err != nil {
			return err
		}
		flags = []string{"since", commit}
		head, rows, err = t.made(checkout, commit)
		return err
	})
	if err != nil {
		return t.fail(err)
	}
	if *from < 1 || *from > max(1, len(rows)) {
		return t.refuse(fmt.Errorf("--from %d is not one of the %d rows", *from, len(rows)))
	}
	fmt.Fprint(c.stdout, page(head, rows, *from, func(next int) string {
		return t.again(append(slices.Clone(flags), "from", strconv.Itoa(next))...)
	}))
	return exitOK
}

// start answers the commit a change starts from. The edits of a working tree
// sit on HEAD, and a commit sits on its first parent.
func (t *target) start(c *read.Checkout, since string) (string, error) {
	if since != "" {
		return c.Commit(t.call.ctx, since)
	}
	if t.edited {
		return t.head, nil
	}
	commit, err := c.Commit(t.call.ctx, t.commit+"^")
	if err != nil {
		return "", fmt.Errorf("this clone holds no commit before %s, so name the one the change starts from with since", t.name())
	}
	return commit, nil
}

// tried answers for an import nobody has written yet.
func (t *target) tried(c *read.Checkout, change whatif.Change) (string, []string, error) {
	file, err := t.laws(c, t.commit)
	if err != nil {
		return "", nil, err
	}
	file = file.Structure()
	m, err := t.mapOf(c, t.commit, nil)
	if err != nil {
		return "", nil, err
	}
	a, err := whatif.Try(m, file, change,
		func(file, name string) (*facts.Map, error) { return c.Draft(t.call.ctx, t.commit, file, name) })
	if err != nil {
		return "", nil, err
	}
	return triedHead(t, a, file != nil), effectRows(a.Effect, onPaper), nil
}

// made answers for the change from a commit to what was read.
func (t *target) made(c *read.Checkout, commit string) (string, []string, error) {
	checked, err := t.checked(c)
	if err != nil {
		return "", nil, err
	}
	t.reviews = true
	m, err := t.effect(c, commit, checked)
	if err != nil {
		return "", nil, err
	}
	return madeHead(t, commit, m) + dueNote(review.DueOn(m.m, t.changedSince(c))), effectRows(m.effect, inCode), nil
}

// dueNote says when code that requests reach is not what the reviewer read. It
// says nothing where nobody ever asked for a review.
func dueNote(due []review.Due, known bool) string {
	if !known || len(due) == 0 {
		return ""
	}
	var names []string
	for _, d := range due {
		names = append(names, d.Entry.Path())
	}
	return fmt.Sprintf("Note: a security review is due, since code that requests reach or nobody has read changed: %s. The skill security-review runs one.\n", few(names))
}

// change is one already made, and what it does.
type change struct {
	m      *facts.Map // what was read, after the change
	effect delta.Effect
	laws   *laws.File // the ones it is judged by, and nil where there are none
	edited bool       // it edits the laws
	// unasked is how many laws of what checkers find were left out.
	unasked int
}

// effect works out what the change from a commit to what was read does.
// checked says to judge the laws of what checkers find too, which reads a
// findings file. Any other answer leaves them out.
func (t *target) effect(c *read.Checkout, commit string, checked bool) (*change, error) {
	file, err := t.laws(c, t.commit)
	if err != nil {
		return nil, err
	}
	// A law file that was refused before the change judged nothing then.
	old, err := t.laws(c, commit)
	if err != nil && !errors.Is(err, errRefused) {
		return nil, err
	}
	made := &change{laws: file, edited: !file.Same(old)}
	t.findings = checked && len(file.Checkers()) > 0
	if !t.findings && file != nil {
		all := len(file.Laws)
		file, old = file.Structure(), old.Structure()
		made.unasked = all - len(file.Laws)
	}
	was, m, err := t.beside(c, commit, nil)
	if err != nil {
		return nil, err
	}
	made.m = m
	made.effect = delta.Effects(was.carried, delta.Tree{Map: was.m, Laws: old}, delta.Tree{Map: m, Laws: file})
	return made, nil
}

// triedHead says what was tried on paper, and what it comes to.
func triedHead(t *target, a *whatif.Answer, lawful bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "On paper at %s: %s uses %s", t.name(), partLabel(a.Part.ID), partLabel(a.Uses))
	if chain := a.Uses.Toolchain(); chain != "" {
		b.WriteString(" (" + chain + ")")
	}
	if !a.InsteadOf.IsZero() {
		b.WriteString(" instead of " + partLabel(a.InsteadOf))
	}
	b.WriteString(".\n")
	broken, already := tally(a.Effect)
	switch {
	case !lawful:
		b.WriteString(noLaws)
	case len(broken) > 0:
		fmt.Fprintf(&b, "It would break %d of %s: %s.\n", len(broken), count(len(a.Laws), "law", "laws"), few(broken))
	default:
		fmt.Fprintf(&b, "It would break none of %s anew.\n", count(len(a.Laws), "law", "laws"))
	}
	if len(already) > 0 {
		fmt.Fprintf(&b, "That import is there now, and breaks %s already.\n", count(len(already), "law", "laws"))
	}
	if n := len(a.Cycles.New) + len(grown(a.Cycles, onPaper)); n > 0 {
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
	b.WriteString(blindNote(a.Effect))
	return b.String()
}

// madeHead says which change was read, and what it comes to.
func madeHead(t *target, since string, m *change) string {
	e, file, edited := m.effect, m.laws, m.edited
	var b strings.Builder
	fmt.Fprintf(&b, "The change from %.12s to %s.\n", since, t.name())
	broken, _ := tally(e)
	switch {
	case file == nil:
		b.WriteString(noLaws)
	case len(broken) > 0:
		fmt.Fprintf(&b, "It breaks %d of %s: %s.\n", len(broken), count(len(e.Laws), "law", "laws"), few(broken))
	default:
		fmt.Fprintf(&b, "It breaks none of %s anew.\n", count(len(e.Laws), "law", "laws"))
	}
	if n := len(e.Cycles.New) + len(grown(e.Cycles, inCode)); n > 0 {
		fmt.Fprintf(&b, "It makes or grows %s.\n", count(n, "cycle", "cycles"))
	} else {
		b.WriteString("It makes no cycle.\n")
	}
	old := 0
	for _, l := range e.Laws {
		old += len(l.Standing)
	}
	if old > 0 {
		fmt.Fprintf(&b, "Note: %s there before it, which caliper laws shows.\n", count(old, "break was", "breaks were"))
	}
	switch {
	case edited && file == nil:
		fmt.Fprintf(&b, "Note: the change takes %s away, and every law with it.\n", laws.Path)
	case edited:
		fmt.Fprintf(&b, "Note: the change edits the laws in %s, and is judged by them as they now stand.\n", laws.Path)
	}
	if m.unasked > 0 {
		fmt.Fprintf(&b, "Note: %s what checkers find, which the gate judges and this did not. To ask it now, name what they wrote on this tree in %s.\n",
			count(m.unasked, "law holds", "laws hold"), findingsVar)
	}
	for _, name := range firstLooks(e.Laws) {
		fmt.Fprintf(&b, "Note: what %s found before the change is not known, so nothing it finds reads as new.\n", short(name))
	}
	b.WriteString(blindNote(e))
	return b.String()
}

// firstLooks are the checkers nothing was known of before a change.
func firstLooks(all []delta.Law) []string {
	var names []string
	for _, l := range all {
		names = append(names, l.First...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

const noLaws = "The repository has no laws to break: it holds no " + laws.Path + ".\n"

// tally names the laws a change breaks anew, and the others whose breaks
// were there already.
func tally(e delta.Effect) (broken, already []string) {
	for _, l := range e.Laws {
		if len(l.New) > 0 {
			broken = append(broken, l.Law.Name)
		} else if len(l.Standing) > 0 {
			already = append(already, l.Law.Name)
		}
	}
	return broken, already
}

// few names the first laws of a list, and says how many more it holds.
func few(names []string) string {
	if more := len(names) - partsShown; more > 0 {
		names = append(slices.Clone(names[:partsShown]), fmt.Sprintf("and %d more", more))
	}
	return strings.Join(names, ", ")
}

// blindNote names the laws a check says less of than it seems to.
func blindNote(e delta.Effect) string {
	var blind []string
	for _, l := range e.Laws {
		if l.Blind() {
			blind = append(blind, l.Law.Name)
		}
	}
	if len(blind) == 0 {
		return ""
	}
	return fmt.Sprintf("Note: not judged in full, and caliper laws says why: %s.\n", few(blind))
}

// mood is how a change is spoken of: one on paper would do what one in the
// code did.
type mood struct{ grew, ended, left string }

var (
	onPaper = mood{"would grow", "would end", "would leave"}
	inCode  = mood{"grew", "ended", "left"}
)

// grown are the cycles more parts join.
func grown(cycles delta.Cycles, how mood) (out []string) {
	for _, c := range cycles.Changed {
		if len(c.Joined) > 0 {
			out = append(out, fmt.Sprintf("a cycle %s to %s; joined by %s", how.grew, cycleText(c.Is), some(c.Joined)))
		}
	}
	return out
}

// brokenText is lawText for whoever broke the law: its fix line, the last,
// says who rules when their task cannot be done within the law.
func brokenText(l laws.Law) []string {
	rows := lawText(l)
	rows[len(rows)-1] += fmt.Sprintf(" If your task cannot be done within this law, leave the law as it is: stop, and ask %s, who rules on it.", l.Owner)
	return rows
}

// effectRows are each law the change breaks, with its fix and every new
// break, then the cycles, then what the change mends.
func effectRows(e delta.Effect, how mood) []string {
	var rows, mended []string
	for _, l := range e.Laws {
		if n := len(l.Ended); n > 0 {
			mended = append(mended, fmt.Sprintf("%s: %s %s", l.Law.Name, count(n, "break", "breaks"), how.ended))
		}
		// An import that is there already breaks the law all the same, so who
		// asks of it on paper gets the fix. In a change it is an old break.
		if len(l.New) == 0 && (how == inCode || len(l.Standing) == 0) {
			continue
		}
		title := l.Law.Name + ": " + count(len(l.New), "new break", "new breaks")
		if n := len(l.Standing); n > 0 {
			title += fmt.Sprintf(", %d there already", n)
		}
		rows = append(append(rows, title), brokenText(l.Law)...)
		rows = append(rows, breakRows(l.New)...)
		if how == onPaper {
			rows = append(rows, breakRows(l.Standing)...)
		}
	}
	for _, c := range e.Cycles.New {
		rows = append(rows, "new cycle of "+cycleText(c))
	}
	rows = append(rows, grown(e.Cycles, how)...)
	for _, c := range e.Cycles.Gone {
		mended = append(mended, fmt.Sprintf("a cycle %s: %s", how.ended, cycleText(c)))
	}
	for _, c := range e.Cycles.Changed {
		if len(c.Left) > 0 {
			mended = append(mended, fmt.Sprintf("parts %s a cycle: %s", how.left, some(c.Left)))
		}
	}
	return append(rows, mended...)
}
