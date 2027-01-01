package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
)

// runLaws shows a repository's laws and how its code stands against each. It
// gates nothing, so a broken law is an answer and no failure.
func runLaws(c *call) int {
	t, fs := newTarget(c)
	t.takesWord("law", "the name of one law, to see all of its breaks")
	from := fs.Int("from", 1, "the `row` to start at")
	if code, ok := t.parse(); !ok {
		return code
	}
	var file *laws.File
	var m *facts.Map
	var checked bool
	err := t.open(func(checkout *read.Checkout) (err error) {
		if file, err = t.laws(checkout, t.commit); err != nil || file == nil {
			return err
		}
		if t.findings = len(file.Checkers()) > 0; t.findings {
			if checked, err = t.checked(checkout); err != nil {
				return err
			}
		}
		m, err = t.mapOf(checkout, t.commit, nil)
		return err
	})
	if err != nil {
		return t.fail(err)
	}
	if file == nil {
		fmt.Fprintf(c.stdout, "No laws at %s: it holds no %s.\n", t.name(), laws.Path)
		return exitOK
	}
	proofs, err := file.Prove(m)
	if err != nil {
		return t.fail(err)
	}
	stands := standings(file.Judge(m), proofs)
	rows := lawRows(t, stands)
	if t.word != "" && len(rows) == 0 {
		return t.refuse(fmt.Errorf("no law is named %q", t.word))
	}
	if *from < 1 || *from > len(rows) {
		return t.refuse(fmt.Errorf("--from %d is not one of the %d rows", *from, len(rows)))
	}
	head := lawHead(t, stands)
	switch {
	case !t.findings || checked:
	case len(m.Ran()) > 0:
		head += "Note: what checkers find is as the last landing kept it, and not of this tree. Name what they wrote in " + findingsVar + " to see it as it is.\n"
	default:
		head += "Note: nothing says what checkers find here. Name the SARIF they wrote in " + findingsVar + ".\n"
	}
	fmt.Fprint(c.stdout, page(head, rows, *from, func(next int) string {
		return t.again("from", strconv.Itoa(next))
	}))
	return exitOK
}

// errRefused is what a law file that cannot be used comes to.
var errRefused = errors.New(laws.Path + " is refused")

// laws reads the law file of a commit, and nil where there is none.
func (t *target) laws(c *read.Checkout, commit string) (*laws.File, error) {
	text, held, err := c.Text(t.call.ctx, commit, laws.Path)
	if err != nil || !held {
		return nil, err
	}
	file, err := laws.Parse(text)
	if err != nil {
		return nil, fmt.Errorf("%w:\n%w", errRefused, err)
	}
	return file, nil
}

// lawHead counts the laws by how the code stands against them.
func lawHead(t *target, results []standing) string {
	stands := map[string]int{}
	for _, r := range results {
		stands[r.how]++
	}
	var counts []string
	for _, how := range []string{holds, broken, blind, toothless} {
		if n := stands[how]; n > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", n, how))
		}
	}
	return fmt.Sprintf("%s in %s at %s: %s.\n", count(len(results), "law", "laws"), laws.Path, t.name(), strings.Join(counts, ", "))
}

// How the code stands against a law.
const (
	holds     = "kept"
	broken    = "broken"
	blind     = "not judged in full"
	toothless = "cannot fail"
)

// standing is a law, and how the code stands against it.
type standing struct {
	laws.Result
	proof laws.Proof
	how   string
}

func standings(results []laws.Result, proofs []laws.Proof) []standing {
	out := make([]standing, len(results))
	for i, r := range results {
		how := holds
		switch {
		case len(r.Breaks) > 0:
			how = broken
		case r.Blind():
			how = blind
		case !proofs[i].CanFail():
			how = toothless
		}
		out[i] = standing{r, proofs[i], how}
	}
	return out
}

// breaksShown is how many breaks of a law are named beside the others, so one
// law with many hides none that comes after it.
const breaksShown = 5

// lawRows are each law, with its first breaks under it, or the one law asked
// for with all of them.
func lawRows(t *target, results []standing) []string {
	var rows []string
	for _, r := range results {
		if t.word != "" && t.word != r.Law.Name {
			continue
		}
		title := r.Law.Name + ": " + r.how
		if n := len(r.Breaks); n > 0 {
			title += ", " + count(n, "break", "breaks")
		}
		if r.Law.Ceiling != nil {
			title += fmt.Sprintf(", ceiling %d", *r.Law.Ceiling)
		}
		rows = append(append(rows, title), lawText(r.Law)...)
		for _, d := range r.Doubts {
			rows = append(rows, "  note: "+d.String())
		}
		if r.how == toothless {
			rows = append(rows, toothlessText(r.proof))
		}
		breaks, more := breakRows(r.Breaks), 0
		if t.word == "" && len(breaks) > breaksShown {
			breaks, more = breaks[:breaksShown], len(breaks)-breaksShown
		}
		rows = append(rows, breaks...)
		if more > 0 {
			one := *t
			one.word = r.Law.Name
			rows = append(rows, fmt.Sprintf("  and %d more: %s", more, one.again("from", "1")))
		}
	}
	return rows
}

// lawText is what a law says, where it comes from, and how to fix a break.
func lawText(l laws.Law) []string {
	return []string{"  " + l.Says, fmt.Sprintf("  from the %s %s", l.Origin, l.Source), "  fix: " + l.Fix}
}

// breakRows names the breaks of a law. What one checker's rule found in one
// place is one row, with how often: nothing tells one time from another.
func breakRows(breaks []laws.Break) []string {
	var rows []string
	for i := 0; i < len(breaks); i++ {
		b := breaks[i]
		if !b.Found() {
			rows = append(rows, "  break: "+breakText(b))
			continue
		}
		times := 1
		for i+1 < len(breaks) && breaks[i+1].Found() && breaks[i+1].Finding.Name() == b.Finding.Name() {
			i, times = i+1, times+1
		}
		row := fmt.Sprintf("  break: %s, %s", breakText(b), count(times, "time", "times"))
		if before := b.Nth - 1; before > 0 {
			row += fmt.Sprintf(" more than the %d there already", before)
		}
		rows = append(rows, row)
	}
	return rows
}

// breakText is what a break is, in a few words.
func breakText(b laws.Break) string {
	if b.Found() {
		in := partLabel(b.Finding.Part)
		if b.Finding.Part == facts.Repository() {
			in = "in no file of this commit"
		}
		return fmt.Sprintf("%s: %s %s", in, short(b.Finding.Checker), short(b.Finding.Rule))
	}
	return short(b.Link.From.Label()) + " -> " + short(b.Link.To.Label())
}

// toothlessText says why a law guards nothing.
func toothlessText(p laws.Proof) string {
	if len(p.Missed) == 0 {
		return "  note: no import of this code could break it, so it guards nothing"
	}
	return fmt.Sprintf("  note: it did not notice %s, tried on paper", breakText(p.Missed[0]))
}
