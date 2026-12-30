package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/read"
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
	folder := os.Getenv(plansVar)
	var text []byte
	var links int
	err := t.open(func(from *read.Checkout) (err error) {
		var m *facts.Map
		if m, err = from.At(c.ctx, t.commit, read.Terraform); err == nil {
			text, links, err = from.Keep(c.ctx, m, folder)
		}
		return err
	})
	if err != nil {
		return t.fail(err)
	}
	// The note alone goes to standard output, and what became of the records
	// where a person sees it: a wrong name in one would else pass in silence.
	switch {
	case folder == "":
		fmt.Fprintf(c.stderr, "caliper keep: %s names no folder of records, so the last links kept still stand\n", plansVar)
	case len(text) == 0:
		fmt.Fprintf(c.stderr, "caliper keep: %s from plans, as the last landing kept them\n", count(links, "link", "links"))
	default:
		fmt.Fprintf(c.stderr, "caliper keep: %s from plans to keep\n", count(links, "link", "links"))
	}
	c.stdout.Write(text)
	return exitOK
}
