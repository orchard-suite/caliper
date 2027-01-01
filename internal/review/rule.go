package review

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Rule is a scanner rule that was proved on a flaw: it finds the flaw where it
// was, and nothing once it was fixed.
type Rule struct {
	File string `json:"file"`
	// Shared says the file is kept in another repository, whose rules this one's
	// scanner reads too.
	Shared  bool   `json:"shared,omitempty"`
	Checker string `json:"checker"`
	// Before and Fix are the commits it was proved on.
	Before string `json:"before"`
	Fix    string `json:"fix"`
}

// Ruled says a proved rule still looks for the claim: its file is there, and
// names the claim.
func (c Settled) Ruled(files Files) bool {
	if c.Rule == nil || c.Rule.Shared {
		return c.Rule != nil
	}
	text, held := files(c.Rule.File)
	return held && strings.Contains(text, c.Name)
}

// Scan is what one checker said of one tree when it had one rule to go by.
type Scan struct {
	Checker string
	// Hits are the lines of each thing it found, and Quiet of each it was told
	// in the code to say nothing of.
	Hits, Quiet [][]Span
	// Doubts are what it said it could not read, or gave up.
	Doubts []string
}

// Places answers every line of a claim as it was at a commit: where the flaw
// is, and each step to it. next answers where a file is there. It is false when
// the flaw was not there.
func (c Claim) Places(next func(path string) (string, bool), files Files) ([]Span, bool) {
	c, whole := c.on(next, files)
	if !whole {
		return nil, false
	}
	places := []Span{c.At}
	for _, s := range c.Path {
		places = append(places, Span{s.File, s.Line, s.Line})
	}
	return places, true
}

// Claimed are the claims that go by a name. Two reviews of one flaw leave one,
// and a claim made twice in one review leaves two.
func (r *Record) Claimed(name string) []*Settled {
	var out []*Settled
	for i := range r.Claims {
		if r.Claims[i].Name == name {
			out = append(out, &r.Claims[i])
		}
	}
	return out
}

// Prove holds a rule to a flaw that was fixed. Its text must name the flaw, it
// must find the flaw at one of its places before the fix, and it must find
// nothing at all on the fix: what it finds there is a false alarm or the same
// flaw in another place, and either would stop the change that adds the rule.
// It answers where the rule found the flaw.
func Prove(name, text string, places []Span, before, fix Scan) (Span, error) {
	var at Span
	var errs []error
	if !strings.Contains(text, name) {
		errs = append(errs, fmt.Errorf("it does not name the finding it came from: write %s in it, such as in its metadata", name))
	}
	for _, hit := range before.Hits {
		if i := slices.IndexFunc(hit, func(s Span) bool {
			return slices.ContainsFunc(places, func(p Span) bool { return s.meets(p) })
		}); i >= 0 && at == (Span{}) {
			at = hit[i]
		}
	}
	switch {
	case at != (Span{}):
	case len(before.Hits) > 0:
		errs = append(errs, fmt.Errorf("before the fix it finds %s, and not the flaw, which is at %s", listed(before.Hits), listed([][]Span{places[:1]})))
	default:
		errs = append(errs, fmt.Errorf("before the fix it finds nothing, and the flaw is at %s", listed([][]Span{places[:1]})))
	}
	if len(fix.Hits) > 0 {
		errs = append(errs, fmt.Errorf("on the fix it still finds %s. Each is a false alarm to rule out, or the same flaw to fix too", listed(fix.Hits)))
	}
	if len(fix.Quiet) > 0 {
		errs = append(errs, fmt.Errorf("on the fix it finds %s, where a comment tells the scanner to keep quiet, which fixes nothing", listed(fix.Quiet)))
	}
	// A scanner that could not read the code finds nothing in it.
	for _, d := range fix.Doubts {
		if slices.ContainsFunc(places, func(p Span) bool { return strings.Contains(d, p.File) }) {
			errs = append(errs, fmt.Errorf("on the fix the scanner could not read all of the code the flaw was in, so that it finds nothing there proves nothing: %s", flat(d)))
		}
	}
	if len(errs) == 0 && len(fix.Doubts) > len(before.Doubts) {
		errs = append(errs, fmt.Errorf("on the fix the scanner gave up in %d places, and in %d before it, so what it did not find proves nothing: %s",
			len(fix.Doubts), len(before.Doubts), flat(fix.Doubts[len(fix.Doubts)-1])))
	}
	return at, errors.Join(errs...)
}

// meets says two places share a line. A scanner may write the whole path of a
// file, which ends as the repository names it.
func (s Span) meets(p Span) bool {
	return (s.File == p.File || strings.HasSuffix(s.File, "/"+p.File)) && s.First <= p.Last && p.First <= s.Last
}

// listed names the first few places a rule found something.
func listed(hits [][]Span) string {
	const most = 5
	var out []string
	for _, h := range hits {
		if len(out) == most {
			out = append(out, fmt.Sprintf("and %d more", len(hits)-most))
			break
		}
		if len(h) == 0 {
			out = append(out, "something in no file")
			continue
		}
		place := fmt.Sprintf("%s:%d", h[0].File, h[0].First)
		if h[0].Last > h[0].First {
			place += fmt.Sprintf("-%d", h[0].Last)
		}
		out = append(out, place)
	}
	return strings.Join(out, ", ")
}
