package cli

import (
	"fmt"
	"io"
	"strconv"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/read"
)

func runHot(args []string, stdout, stderr io.Writer) int {
	t, fs := newTarget("hot", stderr)
	from := fs.Int("from", 1, "the `rank` to start at")
	if code, ok := t.parse(fs, args, 0); !ok {
		return code
	}
	m, err := t.read(read.History, read.Size)
	if err != nil {
		return fail(stderr, t.verb, err)
	}
	hot := history.Hottest(m)
	if *from < 1 || *from > max(1, len(hot)) {
		return refuse(stderr, t.verb, fmt.Errorf("--from %d is no rank of the %d modules", *from, len(hot)))
	}
	head := fmt.Sprintf("%d modules at %.12s, hottest first. Heat is changes times lines.\n", len(hot), t.commit)
	if t.shallow {
		head += "This clone's history is cut off, so older changes are not counted.\n"
	}
	table := [][]string{{"rank", "heat", "changes", "lines", "module"}}
	for i, h := range hot {
		table = append(table, []string{strconv.Itoa(i + 1), strconv.Itoa(h.Heat()), strconv.Itoa(h.Changes),
			strconv.Itoa(h.Lines), short(moduleLabel(h.Module))})
	}
	rows := align(table)
	fmt.Fprint(stdout, page(head+rows[0]+"\n", rows[1:], *from, func(next int) string {
		return t.again(fmt.Sprintf("--from %d", next))
	}))
	return exitOK
}

// moduleLabel names a module to a person. A directory ends with a slash, so
// it is never taken for a package.
func moduleLabel(id facts.ID) string {
	if id.Toolchain() == history.Directory {
		return id.Label() + "/"
	}
	return id.Label()
}

// align lines up the columns of a table: each to the right, and the last,
// which is words, to the left.
func align(table [][]string) []string {
	widths := make([]int, len(table[0]))
	for _, row := range table {
		for i, cell := range row {
			widths[i] = max(widths[i], len(cell))
		}
	}
	lines := make([]string, len(table))
	for r, row := range table {
		last := len(row) - 1
		for i, cell := range row[:last] {
			lines[r] += fmt.Sprintf("%*s  ", widths[i], cell)
		}
		lines[r] += row[last]
	}
	return lines
}
