package cli

import (
	"errors"
	"fmt"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/read"
	"github.com/orchard-suite/caliper/internal/review"
)

// runKeep prints the text of the note a landing keeps, and nothing when there
// is nothing new to keep. It writes no note and signs none: whoever lands
// holds the key.
func runKeep(c *call) int {
	t, _ := newTarget(c)
	if code, ok := t.parse(); !ok {
		return code
	}
	if t.at != "" {
		return t.refuse(errors.New("a landing is kept at HEAD, so --at has no meaning here"))
	}
	t.at = "HEAD"
	from := read.Brought{Plans: c.getenv(plansVar), Findings: c.getenv(findingsVar)}
	var text []byte
	var now *facts.Map
	err := t.open(func(checkout *read.Checkout) (err error) {
		var m *facts.Map
		if m, err = checkout.At(c.ctx, t.commit, read.Terraform); err == nil {
			// A review is no reason for a landing to fail.
			var unread error
			if from.Review, unread = t.reviewed(checkout, m, t.commit); unread != nil {
				t.warn(fmt.Errorf("the last review made here: %w", unread))
			}
			text, now, err = checkout.Keep(c.ctx, m, from)
		}
		return err
	})
	if err != nil {
		return t.fail(err)
	}
	// The note alone goes to standard output, and what became of each kind of
	// file where a person sees it: a wrong name in one would else pass in
	// silence.
	became := "to keep"
	if len(text) == 0 {
		became = "as the last landing kept them"
	}
	if from.Plans == "" {
		fmt.Fprintf(c.stderr, "caliper keep: %s names no folder of records, so the last links kept still stand\n", plansVar)
	} else {
		fmt.Fprintf(c.stderr, "caliper keep: %s from plans, %s\n", count(len(now.Links()), "link", "links"), became)
	}
	if from.Findings == "" {
		fmt.Fprintf(c.stderr, "caliper keep: %s names no findings, so the last ones kept still stand\n", findingsVar)
	} else {
		all, loose := 0, 0
		for _, f := range now.Findings() {
			if f.Checker == facts.Reviewer {
				continue
			}
			all += f.Count
			if f.Part == facts.Repository() {
				loose += f.Count
			}
		}
		fmt.Fprintf(c.stderr, "caliper keep: %s from checkers, %d of them in no file of this commit, %s\n", count(all, "finding", "findings"), loose, became)
	}
	if r := t.record; r != nil {
		fmt.Fprintf(c.stderr, "caliper keep: %d found and %d unsure from the AI reviewer, %s\n", len(r.Of(review.Found)), len(r.Of(review.Unsure)), became)
	}
	c.stdout.Write(text)
	return exitOK
}
