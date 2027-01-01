package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
	"github.com/orchard-suite/caliper/internal/review"
	"github.com/orchard-suite/caliper/internal/sarif"
)

// runRule proves a scanner rule on a flaw that was fixed, from what the scanner
// found with that rule alone on the two commits. It runs no scanner:
// skills/security-review/rule.sh does, and asks this.
func runRule(c *call) int {
	t, fs := newTarget(c)
	t.takesWord("file", "the rule, a file of this repository")
	finding := fs.String("finding", "", "the `name` of the finding it came from, as caliper review shows it; with --place, any name the flaw goes by")
	place := fs.String("place", "", "for a flaw the reviewer did not find, where it was before the fix, as `file:line` or file:first-last")
	fix := fs.String("fix", "HEAD", "the `commit` that fixed it")
	before := fs.String("before", "", "the `commit` before the fix; left out, the fix's first parent")
	was := fs.String("before-findings", "", "the SARIF `file` the scanner wrote with this rule alone on the commit before the fix")
	is := fs.String("fix-findings", "", "the SARIF `file` it wrote on the fix")
	shared := fs.Bool("shared", false, "the rule is kept in another repository, whose rules this one's scanner reads too")
	if code, ok := t.parse(); !ok {
		return code
	}
	if t.word == "" || *finding == "" || *was == "" || *is == "" {
		return t.refuse(errors.New("it takes the rule's file, --finding, --before-findings, and --fix-findings; skills/security-review/rule.sh runs the scanner and gives them"))
	}
	if *before == "" {
		*before = *fix + "^"
	}
	var at review.Span
	var proved review.Rule
	var held, known bool
	err := t.open(func(checkout *read.Checkout) (err error) {
		r := rule{t: t, c: checkout}
		if proved.Before, err = checkout.Commit(c.ctx, *before); err != nil {
			return err
		}
		if proved.Fix, err = checkout.Commit(c.ctx, *fix); err != nil {
			return err
		}
		text := ""
		if proved.File, text, err = r.text(*shared); err != nil {
			return err
		}
		proved.Shared = *shared
		var places []review.Span
		if *place != "" {
			places, err = r.placed(*place, proved.Before)
		} else {
			places, err = r.claimed(*finding, proved.Before)
		}
		if err != nil {
			return err
		}
		red, err := scannedBy(*was)
		if err != nil {
			return err
		}
		green, err := scannedBy(*is)
		if err != nil {
			return err
		}
		if red.Checker != green.Checker {
			return fmt.Errorf("%s ran before the fix and %s on it, and a rule is proved with one scanner", red.Checker, green.Checker)
		}
		proved.Checker = green.Checker
		if at, err = review.Prove(*finding, text, places, red, green); err != nil {
			return fmt.Errorf("%s is refused:\n%w", proved.File, err)
		}
		if *place == "" {
			if err := r.keep(*finding, proved); err != nil {
				return err
			}
			known = true
		}
		file, err := t.laws(checkout, t.commit)
		held = slices.Contains(file.Checkers(), proved.Checker)
		return err
	})
	if err != nil {
		return t.fail(err)
	}
	fmt.Fprintf(c.stdout, "%s is proved for %s: with %s it finds the flaw at %s in %.12s, and nothing in %.12s, which fixed it.\n",
		proved.File, *finding, proved.Checker, placeText(at.File, at.First, at.Last), proved.Before, proved.Fix)
	fmt.Fprintln(c.stdout, "That is one flaw, written one way. Try the rule on the other ways someone might write it.")
	if known {
		fmt.Fprintln(c.stdout, "caliper review now shows the rule beside the finding.")
	}
	if held {
		fmt.Fprintf(c.stdout, "A law here holds what %s finds, so the gate stops a change that brings the flaw back, once the repository's own scan reads this rule.\n", proved.Checker)
	} else {
		fmt.Fprintf(c.stdout, "No law here holds what %s finds, so nothing stops the flaw's return yet. Add one to %s with %s: [%s].\n", proved.Checker, laws.Path, laws.NothingNew, proved.Checker)
	}
	return exitOK
}

// rule is one rule to prove, and where its parts are read from.
type rule struct {
	t *target
	c *read.Checkout
}

// text answers what the rule's file holds, and the path it goes by.
func (r rule) text(shared bool) (path, text string, err error) {
	if shared {
		held, err := os.ReadFile(r.t.word)
		return r.t.word, string(held), err
	}
	within, err := r.c.Within(r.t.call.ctx)
	if err != nil {
		return "", "", err
	}
	path = within(r.t.word)
	text, held := r.t.filesAt(r.c, r.t.commit)(path)
	if !held {
		return "", "", fmt.Errorf("%s is no file of this repository, or git ignores it, so nobody else would have the rule", path)
	}
	return path, text, nil
}

// placed reads where a flaw was from a flag.
func (r rule) placed(place, before string) ([]review.Span, error) {
	file, lines, _ := cutLast(place, ":")
	from, to, more := strings.Cut(lines, "-")
	first, err := strconv.Atoi(from)
	last := first
	if more && err == nil {
		last, err = strconv.Atoi(to)
	}
	text, held := r.t.filesAt(r.c, before)(file)
	if err != nil || !held || first < 1 || last < first || last > strings.Count(text, "\n")+1 {
		return nil, fmt.Errorf("--place %s is no place in the code of %.12s", place, before)
	}
	return []review.Span{{File: file, First: first, Last: last}}, nil
}

func cutLast(text, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(text, sep); i >= 0 {
		return text[:i], text[i+len(sep):], true
	}
	return text, "", false
}

// record answers the last review made in this clone, as it was written.
func (r rule) record() ([]byte, *review.Record, error) {
	text, err := r.c.Review()
	if err == nil && text == nil {
		err = errors.New("no review was made in this clone; name where the flaw was with --place")
	}
	if err != nil {
		return nil, nil, err
	}
	record, err := sarif.Record(text)
	return text, record, err
}

// claimed answers where a finding of the reviewer was before the fix.
func (r rule) claimed(name, before string) ([]review.Span, error) {
	_, record, err := r.record()
	if err != nil {
		return nil, err
	}
	claims := record.Claimed(name)
	if len(claims) == 0 {
		return nil, fmt.Errorf("the reviewer has no finding named %s; caliper review lists each with its name", name)
	}
	next, err := r.c.Next(r.t.call.ctx, record.Commit, before)
	if err != nil {
		return nil, err
	}
	places, there := claims[0].Places(next, r.t.filesAt(r.c, before))
	if !there {
		return nil, fmt.Errorf("the code of %s is not in %.12s as it was found, so that is not the commit before its fix; name the fix with --fix", name, before)
	}
	return places, nil
}

// keep puts a proved rule beside its finding in the review this clone keeps.
func (r rule) keep(name string, proved review.Rule) error {
	text, record, err := r.record()
	if err != nil {
		return err
	}
	for _, c := range record.Claimed(name) {
		c.Rule = &proved
	}
	if text, err = sarif.WithRecord(text, *record); err != nil {
		return err
	}
	return r.c.KeepReview(text)
}

// scannedBy reads what the scanner left of one commit.
func scannedBy(file string) (review.Scan, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return review.Scan{}, err
	}
	scans, err := read.Scans(text)
	if err == nil && len(scans) != 1 {
		err = fmt.Errorf("%d scanners list what they found in it, and a rule is proved with one", len(scans))
	}
	if err != nil {
		return review.Scan{}, fmt.Errorf("%s: %w", file, err)
	}
	s := scans[0]
	return review.Scan{Checker: s.Checker, Hits: spans(s.Found), Quiet: spans(s.Quiet), Doubts: s.Doubts}, nil
}

func spans(found [][]read.Lines) [][]review.Span {
	var out [][]review.Span
	for _, lines := range found {
		var each []review.Span
		for _, l := range lines {
			each = append(each, review.Span{File: l.Path, First: l.First, Last: l.Last})
		}
		out = append(out, each)
	}
	return out
}
