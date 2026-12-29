package facts

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Lines is a set of line numbers, sorted, each once. It is what coverage
// says about a part, and never part of a name.
type Lines []int

// LinesOf is the set of these lines.
func LinesOf(lines ...int) Lines {
	out := slices.Clone(lines)
	slices.Sort(out)
	return slices.Compact(out)
}

func (l Lines) with(other Lines) Lines { return LinesOf(append(slices.Clone(l), other...)...) }

func (l Lines) without(other Lines) Lines {
	out := Lines{}
	for _, n := range l {
		if _, found := slices.BinarySearch(other, n); !found {
			out = append(out, n)
		}
	}
	return out
}

// String is the set as ranges, such as "1-4,9".
func (l Lines) String() string {
	var b strings.Builder
	for i := 0; i < len(l); {
		j := i
		for j+1 < len(l) && l[j+1] == l[j]+1 {
			j++
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(l[i]))
		if j > i {
			fmt.Fprintf(&b, "-%d", l[j])
		}
		i = j + 1
	}
	return b.String()
}

// MarshalText writes the set as String does.
func (l Lines) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// UnmarshalText reads the ranges String writes.
func (l *Lines) UnmarshalText(text []byte) error {
	out := Lines{}
	if len(text) > 0 {
		for _, span := range strings.Split(string(text), ",") {
			from, to, ranged := strings.Cut(span, "-")
			if !ranged {
				to = from
			}
			first, err1 := strconv.Atoi(from)
			last, err2 := strconv.Atoi(to)
			if err1 != nil || err2 != nil || first < 1 || last < first {
				return fmt.Errorf("facts: %q is not a set of lines", text)
			}
			for n := first; n <= last; n++ {
				out = append(out, n)
			}
		}
	}
	*l = LinesOf(out...)
	return nil
}
