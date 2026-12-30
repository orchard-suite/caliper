package cli

import (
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
	err := t.open(func(checkout *read.Checkout) error {
		text, held, err := checkout.Text(c.ctx, t.commit, laws.Path)
		if err != nil || !held {
			return err
		}
		if file, err = laws.Parse(text); err != nil {
			return fmt.Errorf("%s is refused:\n%w", laws.Path, err)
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
	results := file.Judge(m)
	rows := lawRows(t, results)
	if t.word != "" && len(rows) == 0 {
		return t.refuse(fmt.Errorf("no law is named %q", t.word))
	}
	if *from < 1 || *from > len(rows) {
		return t.refuse(fmt.Errorf("--from %d is not one of the %d rows", *from, len(rows)))
	}
	fmt.Fprint(c.stdout, page(lawHead(t, results), rows, *from, func(next int) string {
		return t.again("from", strconv.Itoa(next))
	}))
	return exitOK
}

// lawHead counts the laws by how the code stands against them.
func lawHead(t *target, results []laws.Result) string {
	stands := map[string]int{}
	for _, r := range results {
		stands[standing(r)]++
	}
	var counts []string
	for _, how := range []string{holds, broken, blind} {
		if n := stands[how]; n > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", n, how))
		}
	}
	return fmt.Sprintf("%s in %s at %s: %s.\n", count(len(results), "law", "laws"), laws.Path, t.name(), strings.Join(counts, ", "))
}

// How the code stands against a law.
const (
	holds  = "kept"
	broken = "broken"
	blind  = "not judged in full"
)

func standing(r laws.Result) string {
	switch {
	case len(r.Breaks) > 0:
		return broken
	case r.Blind():
		return blind
	}
	return holds
}

// breaksShown is how many breaks of a law are named beside the others, so one
// law with many hides none that comes after it.
const breaksShown = 5

// lawRows are each law, with its first breaks under it, or the one law asked
// for with all of them.
func lawRows(t *target, results []laws.Result) []string {
	var rows []string
	for _, r := range results {
		if t.word != "" && t.word != r.Law.Name {
			continue
		}
		title := r.Law.Name + ": " + standing(r)
		if n := len(r.Breaks); n > 0 {
			title += ", " + count(n, "break", "breaks")
		}
		rows = append(rows, title, "  "+r.Law.Says, fmt.Sprintf("  from the %s %s", r.Law.Origin, r.Law.Source), "  fix: "+r.Law.Fix)
		for _, d := range r.Doubts {
			rows = append(rows, "  note: "+d.String())
		}
		shown := len(r.Breaks)
		if t.word == "" {
			shown = min(shown, breaksShown)
		}
		for _, b := range r.Breaks[:shown] {
			rows = append(rows, fmt.Sprintf("  break: %s -> %s", short(b.Link.From.Label()), short(b.Link.To.Label())))
		}
		if more := len(r.Breaks) - shown; more > 0 {
			one := *t
			one.word = r.Law.Name
			rows = append(rows, fmt.Sprintf("  and %d more: %s", more, one.again("from", "1")))
		}
	}
	return rows
}
