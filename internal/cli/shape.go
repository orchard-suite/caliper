package cli

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/read"
)

func runShape(args []string, stdout, stderr io.Writer) int {
	t, fs := newTarget("shape", stderr)
	if code, ok := t.parse(fs, args, 0); !ok {
		return code
	}
	m, err := t.read(read.History)
	if err != nil {
		return fail(stderr, t.verb, err)
	}
	s, held := history.SpreadOf(m)
	if !held {
		return fail(stderr, t.verb, errors.New("no change to count: this clone's history names no file that is still there"))
	}
	fmt.Fprintf(stdout, "Change spread at %.12s: %.1f modules touched by a typical change, as a geometric mean.\n", t.commit, s.Modules)
	fmt.Fprintf(stdout, "Changes read: the newest %d, %s to %s. Stayed in one module: %d. Widest: %d modules, in %.12s.\n",
		s.Changes, day(s.From), day(s.To), s.Within, s.WidestModules, s.Widest)
	if t.shallow {
		fmt.Fprintln(stdout, "This clone's history is cut off, so older changes are not counted.")
	}
	return exitOK
}

// day is the date of a time, the same on every machine.
func day(when int64) string { return time.Unix(when, 0).UTC().Format(time.DateOnly) }
