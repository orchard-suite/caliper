package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/read"
)

func runShape(c *call) int {
	t, _ := newTarget(c)
	if code, ok := t.parse(); !ok {
		return code
	}
	m, err := t.read(read.History)
	if err != nil {
		return t.fail(err)
	}
	s, held := history.SpreadOf(m)
	if !held {
		return t.fail(errors.New("no change to count: this clone's history names no file that is still there"))
	}
	fmt.Fprintf(c.stdout, "Change spread at %s: %.1f modules touched by a typical change, as a geometric mean.\n", t.name(), s.Modules)
	fmt.Fprintf(c.stdout, "Changes read: the newest %d, %s to %s. Stayed in one module: %d. Widest: %d modules, in %.12s.\n",
		s.Changes, day(s.From), day(s.To), s.Within, s.WidestModules, s.Widest)
	if t.shallow {
		fmt.Fprintln(c.stdout, "This clone's history is cut off, so older changes are not counted.")
	}
	return exitOK
}

// day is the date of a time, the same on every machine.
func day(when int64) string { return time.Unix(when, 0).UTC().Format(time.DateOnly) }
