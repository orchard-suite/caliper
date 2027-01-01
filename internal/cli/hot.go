package cli

import (
	"fmt"
	"strconv"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/read"
)

func runHot(c *call) int {
	t, fs := newTarget(c)
	from := fs.Int("from", 1, "the `rank` to start at")
	if code, ok := t.parse(); !ok {
		return code
	}
	t.hint(*from)
	m, err := t.read(read.History, read.Size)
	if err != nil {
		return t.fail(err)
	}
	hot := history.Hottest(m)
	if *from < 1 || *from > max(1, len(hot)) {
		return t.refuse(fmt.Errorf("--from %d is no rank of the %d modules", *from, len(hot)))
	}
	head := fmt.Sprintf("%d modules at %s, hottest first. Heat is changes times lines.\n", len(hot), t.name())
	if t.shallow {
		head += "This clone's history is cut off, so older changes are not counted.\n"
	}
	head += t.firstRun(m)
	table := [][]string{{"rank", "heat", "changes", "lines", "module"}}
	for i, h := range hot {
		table = append(table, []string{strconv.Itoa(i + 1), strconv.Itoa(h.Heat()), strconv.Itoa(h.Changes),
			strconv.Itoa(h.Lines), short(moduleLabel(h.Module))})
	}
	rows := align(table)
	fmt.Fprint(c.stdout, page(head+rows[0]+"\n", rows[1:], *from, func(next int) string {
		return t.again("from", strconv.Itoa(next))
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
