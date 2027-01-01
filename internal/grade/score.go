package grade

import "slices"

// Finding is one thing a checker says is wrong.
type Finding struct {
	// Weaknesses are the CWE numbers it calls it by. A finding with none is
	// about something other than security, and is not scored.
	Weaknesses []int
	// At is where it says the flaw is, and then each step of the path to it.
	At []Place
}

// Reading is what one checker made of one case.
type Reading struct {
	Findings []Finding
	// Failed is why the checker did not read the case, and is empty when it
	// did. Nothing it did not read is scored.
	Failed string
	// Doubts is how many times the checker said it could not read a part, or
	// had to give a rule up.
	Doubts int
}

// Verdict is how one checker did on one case, or several did together.
type Verdict struct {
	// Found says of each flaw whether a finding named it: on its lines, and by
	// a weakness it goes by. Near says a finding was on its lines and called
	// it something else, which is worth a look and counts as a miss.
	Found, Near []bool
	// Wrong says of each safe place whether a finding named it.
	Wrong []bool
	// Unjudged is how many findings are about neither. They may be real.
	Unjudged int
}

// Judge holds what a checker found in a case against its answers.
func (c Case) Judge(a Answers, found []Finding) Verdict {
	v := Verdict{Found: make([]bool, len(a.Flaws)), Near: make([]bool, len(a.Flaws)), Wrong: make([]bool, len(a.Safe))}
	for _, f := range found {
		if len(f.Weaknesses) == 0 || !Within(f.At[0].Path, c.Scope) && !a.onPath(f) {
			continue
		}
		judged := false
		for i, flaw := range a.Flaws {
			// A path to the flaw that passes through its lines found it too.
			if !slices.ContainsFunc(f.At, flaw.holds) {
				continue
			}
			judged = true
			if flaw.goesBy(f.Weaknesses) {
				v.Found[i] = true
			} else {
				v.Near[i] = true
			}
		}
		if judged {
			continue
		}
		for i, safe := range a.Safe {
			if (len(safe.At) == 0 || safe.holds(f.At[0])) && safe.goesBy(f.Weaknesses) {
				v.Wrong[i], judged = true, true
			}
		}
		if !judged {
			v.Unjudged++
		}
	}
	v.settle()
	return v
}

// onPath says a finding's path passes through a flaw, wherever it ends.
func (a Answers) onPath(f Finding) bool {
	return slices.ContainsFunc(a.Flaws, func(flaw Flaw) bool { return slices.ContainsFunc(f.At, flaw.holds) })
}

func (v Verdict) settle() {
	for i := range v.Near {
		v.Near[i] = v.Near[i] && !v.Found[i]
	}
}

// With is the verdict on two checkers used together.
func (v Verdict) With(o Verdict) Verdict {
	sum := Verdict{either(v.Found, o.Found), either(v.Near, o.Near), either(v.Wrong, o.Wrong), v.Unjudged + o.Unjudged}
	sum.settle()
	return sum
}

func either(a, b []bool) []bool {
	out := make([]bool, len(a))
	for i := range a {
		out[i] = a[i] || b[i]
	}
	return out
}

func (f Flaw) holds(p Place) bool {
	return slices.ContainsFunc(f.At, func(at Place) bool {
		return at.Path == p.Path && p.First <= at.Last && at.First <= p.Last
	})
}

func (f Flaw) goesBy(weaknesses []int) bool {
	return len(f.Weaknesses) == 0 || slices.ContainsFunc(weaknesses, func(n int) bool { return slices.Contains(f.Weaknesses, n) })
}

// Graded is one case with each checker's reading of it, by the checker's
// name.
type Graded struct {
	Set     *Set
	Case    Case
	Answers Answers
	Read    map[string]Reading
}

// Tally is a score over some cases.
type Tally struct {
	Cases, Flaws, Found, Near, Safe, Wrong, Unjudged, Doubts int
	// HiddenFlaws and HiddenFound are the part of them that is hidden.
	HiddenFlaws, HiddenFound int
	// Missed names each flaw that was not found and is not hidden.
	Missed []string
	// Unread is each case it did not read, with why.
	Unread []string
}

// Score adds up how some checkers did together, over the cases that every one
// of them read. One checker alone is a list of one.
func Score(cases []Graded, checkers ...string) Tally {
	return ScoreOver(cases, checkers, checkers)
}

// ScoreOver is Score over the cases that every one of shared read, so a
// checker alone and one with help are scored on the same cases.
func ScoreOver(cases []Graded, shared, checkers []string) Tally {
	var t Tally
next:
	for _, g := range cases {
		name := g.Case.Name
		if g.Set.Hidden {
			name = "a hidden case"
		}
		for _, c := range shared {
			r, asked := g.Read[c]
			if !asked || r.Failed != "" {
				if asked {
					t.Unread = append(t.Unread, name+": "+r.Failed)
				}
				continue next
			}
		}
		var v Verdict
		for i, c := range checkers {
			one := g.Case.Judge(g.Answers, g.Read[c].Findings)
			if t.Doubts += g.Read[c].Doubts; i == 0 {
				v = one
			} else {
				v = v.With(one)
			}
		}
		t.Cases++
		t.Flaws, t.Found, t.Near = t.Flaws+len(v.Found), t.Found+trues(v.Found), t.Near+trues(v.Near)
		t.Safe, t.Wrong, t.Unjudged = t.Safe+len(v.Wrong), t.Wrong+trues(v.Wrong), t.Unjudged+v.Unjudged
		if g.Set.Hidden {
			t.HiddenFlaws, t.HiddenFound = t.HiddenFlaws+len(v.Found), t.HiddenFound+trues(v.Found)
			continue
		}
		for i, found := range v.Found {
			if !found {
				t.Missed = append(t.Missed, g.Case.Name+"/"+g.Answers.Flaws[i].Name)
			}
		}
	}
	return t
}

func trues(of []bool) int {
	n := 0
	for _, b := range of {
		if b {
			n++
		}
	}
	return n
}
