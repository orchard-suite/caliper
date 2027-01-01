package grade

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Answers are what is known of a case, as places in its code.
type Answers struct {
	Flaws []Flaw
	// Safe are the places a finding would be wrong at. One with no place is
	// the whole scope of a case where nothing is wrong.
	Safe []Flaw
}

// Answers finds a case's answers in its code, which is each file's text by
// its path, as it was before Clear. It refuses an answer that is not there,
// since a flaw nobody could find would read as one everybody missed.
func (c Case) Answers(files map[string]string) (Answers, error) {
	if c.Clean {
		return Answers{Safe: []Flaw{{Name: "nothing is wrong"}}}, nil
	}
	if c.Marks != nil {
		return c.marked(files)
	}
	var wrong []error
	for _, f := range slices.Concat(c.Flaws, c.Safe) {
		for _, p := range f.At {
			text, held := files[p.Path]
			switch {
			case !Within(p.Path, c.Scope):
				wrong = append(wrong, fmt.Errorf("%s is outside the scope, so no checker is asked about it", p.Path))
			case !held:
				wrong = append(wrong, fmt.Errorf("the code has no file %s", p.Path))
			case p.Last > lineCount(text):
				wrong = append(wrong, fmt.Errorf("%s has %d lines, and an answer names line %d", p.Path, lineCount(text), p.Last))
			}
		}
	}
	return Answers{c.Flaws, c.Safe}, errors.Join(wrong...)
}

func lineCount(text string) int { return strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1 }

// marked reads the answers a public set carries in its own code.
func (c Case) marked(files map[string]string) (Answers, error) {
	flaws, safe := map[string]*Flaw{}, map[string]*Flaw{}
	add := func(to map[string]*Flaw, name string, weaknesses []int, p Place) {
		if to[name] == nil {
			to[name] = &Flaw{Name: name, Weaknesses: weaknesses}
		}
		to[name].At = append(to[name].At, p)
	}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if !Within(p, c.Scope) {
			continue
		}
		lines := strings.Split(files[p], "\n")
		if c.Marks.Line != nil {
			for i, l := range lines {
				m := c.Marks.Line.FindStringSubmatch(l)
				if m == nil {
					continue
				}
				for _, name := range strings.Fields(m[1]) {
					weaknesses, known := c.Marks.Names[name]
					if !known {
						return Answers{}, fmt.Errorf("%s:%d marks %s, and the case does not say what weakness that is", p, i+1, name)
					}
					if len(weaknesses) == 0 {
						continue // The same flaw as another name on the line.
					}
					add(flaws, name, weaknesses, Place{p, max(1, i+1-c.Marks.Near), i + 1 + c.Marks.Near})
				}
			}
			continue
		}
		test := c.Marks.Test.FindStringSubmatch(p)
		if test == nil {
			continue
		}
		in, first := "", 0
		end := func(last int) {
			where := p + ":" + in
			switch at := (Place{p, first, last}); {
			case in == "":
			case c.Marks.FlawIn.MatchString(where):
				add(flaws, test[1], c.Marks.Weaknesses, at)
			case c.Marks.SafeIn.MatchString(where):
				add(safe, test[1], c.Marks.Weaknesses, at)
			}
		}
		for i, l := range lines {
			if m := c.Marks.Head.FindStringSubmatch(l); m != nil {
				end(i)
				in, first = m[1], i+1
			}
		}
		end(len(lines))
	}
	if len(flaws) == 0 {
		return Answers{}, errors.New("its code carries no mark the case names")
	}
	return Answers{inOrder(flaws), inOrder(safe)}, nil
}

func inOrder(by map[string]*Flaw) []Flaw {
	var out []Flaw
	for _, name := range slices.Sorted(maps.Keys(by)) {
		out = append(out, *by[name])
	}
	return out
}

// Clear takes what gives an answer away out of a file, and moves no line.
func (c Case) Clear(text string) string {
	if c.Tidy == nil {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = c.Tidy.ReplaceAllString(l, "")
	}
	return strings.Join(lines, "\n")
}

// Pick chooses at most n of some cases for a checker that costs money, and
// answers their places in the list. It takes one of each sort in turn, where
// a sort is a kind, a language, a state, and hidden or open, so a small run
// still says something of each. An organization's own come first.
func Pick(n int, sets []*Set) map[string]bool {
	type sort struct {
		language string
		quiet    bool
		hidden   bool
	}
	picked := map[string]bool{}
	for _, kind := range Kinds {
		var order []sort
		waiting := map[sort][]string{}
		for _, s := range sets {
			if s.Kind != kind || s.ScannerOnly != "" {
				continue
			}
			for _, c := range s.Cases {
				k := sort{c.Language, c.Clean || c.State == Fixed, s.Hidden}
				if waiting[k] == nil {
					order = append(order, k)
				}
				waiting[k] = append(waiting[k], s.Name+"/"+c.Name)
			}
		}
		for left := true; left; {
			left = false
			for _, k := range order {
				if len(waiting[k]) == 0 {
					continue
				}
				if len(picked) == n {
					return picked
				}
				picked[waiting[k][0]], waiting[k], left = true, waiting[k][1:], true
			}
		}
	}
	return picked
}
