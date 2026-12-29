package cli

import (
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/read"
)

func runTies(args []string, stdout, stderr io.Writer) int {
	t, fs := newTarget("ties", stderr)
	from := fs.Int("from", 1, "the `pair` to start at")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: caliper ties [flags] [file]\n\nA file is named by its path from the repository's root.\n\n")
		fs.PrintDefaults()
	}
	if code, ok := t.parse(fs, args, 1); !ok {
		return code
	}
	m, err := t.read(read.History)
	if err != nil {
		return fail(stderr, t.verb, err)
	}
	ties := history.Together(m)
	var file facts.ID
	rest := ""
	if fs.NArg() == 1 {
		file = facts.File(path.Clean(fs.Arg(0)))
		if _, held := m.Part(file); !held {
			return fail(stderr, t.verb, fmt.Errorf("%q is no file at %.12s; name it by its path from the repository's root", fs.Arg(0), t.commit))
		}
		ties = ties.Of(file)
		rest = " -- " + quote(file.Path())
	}
	if *from < 1 || *from > max(1, len(ties.Hidden)) {
		return refuse(stderr, t.verb, fmt.Errorf("--from %d is not one of the %d pairs", *from, len(ties.Hidden)))
	}
	table := [][]string{{"pair", "together", "either", "files"}}
	for i, p := range ties.Hidden {
		names := short(p.A.Label()) + "  " + short(p.B.Label())
		if other, in := p.Other(file); in {
			names = short(other.Label())
		}
		table = append(table, []string{strconv.Itoa(i + 1), strconv.Itoa(p.Both), strconv.Itoa(p.Either), names})
	}
	rows := align(table)
	head := tiesHead(ties, file, t)
	if len(ties.Hidden) > 0 {
		head += rows[0] + "\n"
	}
	fmt.Fprint(stdout, page(head, rows[1:], *from, func(next int) string {
		return t.again(fmt.Sprintf("--from %d%s", next, rest))
	}))
	return exitOK
}

// tiesHead says how many pairs there are, and what the count means here.
func tiesHead(ties history.Ties, file facts.ID, t *target) string {
	var b strings.Builder
	if file.IsZero() {
		fmt.Fprintf(&b, "%s often change together with no link between them, at %.12s.\n", count(len(ties.Hidden), "pair of files", "pairs of files"), t.commit)
	} else {
		fmt.Fprintf(&b, "%s often changed together with %s with no link between them, at %.12s.\n", count(len(ties.Hidden), "file", "files"), short(file.Label()), t.commit)
	}
	if ties.Links {
		fmt.Fprintf(&b, "%s left out, since a link explains them.\n", count(len(ties.Linked), "more is", "more are"))
	} else {
		b.WriteString("No reader found links in this code, so some of these may have one.\n")
	}
	if t.shallow {
		b.WriteString("This clone's history is cut off, so older changes are not counted.\n")
	}
	return b.String()
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
