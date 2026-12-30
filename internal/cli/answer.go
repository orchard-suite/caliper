package cli

import (
	"strings"
	"unicode/utf8"
)

// answerLimit is the most bytes one answer holds: about a thousand tokens to
// an agent, and one screen or two to a person.
const answerLimit = 4000

// labelLimit is the most bytes a part's name takes in a row, so a row always
// fits an answer.
const labelLimit = 200

// page writes a head and as many rows as fit under the limit, starting at
// row from, which counts from one. When rows are left, its last line names
// the call that reads on from the next one.
func page(head string, rows []string, from int, more func(next int) string) string {
	return cut(head, rows, from, answerLimit, true, more)
}

// cut is page under a limit of its own. With first set, the row it starts at
// goes in however long it is, or the next call would be this one.
func cut(head string, rows []string, from, limit int, first bool, more func(next int) string) string {
	var b strings.Builder
	b.WriteString(head)
	for i := from; i <= len(rows); i++ {
		row := rows[i-1] + "\n"
		rest := ""
		if i < len(rows) {
			rest = "more: " + more(i+1) + "\n"
		}
		// A row goes in only when the line after it would fit too.
		if !(first && i == from) && b.Len()+len(row)+len(rest) > limit {
			b.WriteString("more: " + more(i) + "\n")
			break
		}
		b.WriteString(row)
	}
	return b.String()
}

// short cuts the middle out of a long name.
func short(name string) string {
	if len(name) <= labelLimit {
		return name
	}
	half := (labelLimit - len("...")) / 2
	head, tail := name[:half], name[len(name)-half:]
	for !utf8.ValidString(head) {
		head = head[:len(head)-1]
	}
	for !utf8.ValidString(tail) {
		tail = tail[1:]
	}
	return head + "..." + tail
}
