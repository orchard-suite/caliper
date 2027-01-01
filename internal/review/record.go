package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
)

// State is what became of a claim.
type State string

// The states of a claim.
const (
	// Found is a claim the second model could not prove wrong.
	Found State = "found"
	// Unsure is one nobody settled.
	Unsure State = "unsure"
	// Wrong is one a guard in the code proves wrong.
	Wrong State = "wrong"
	// Fixed is one that was found, and whose code then changed or got a guard.
	Fixed State = "fixed"
)

// Settled is a claim the code bears out, and what became of it.
type Settled struct {
	Claim
	State State `json:"state"`
	// Why is what the second model said, or why the claim is unsure.
	Why string `json:"why,omitempty"`
	// Guard is the line that proves a claim wrong, or that fixed it.
	Guard *Step `json:"guard,omitempty"`
	// Stood is the last commit a second pass found it at, and empty when none
	// ever did.
	Stood string `json:"stood,omitempty"`
	// Rule is the scanner rule that was proved to find it.
	Rule *Rule `json:"scanner_rule,omitempty"`
}

// Look is the last time a file was read.
type Look struct {
	File   string `json:"file"`
	Commit string `json:"commit"`
	When   int64  `json:"when"`
	Method int    `json:"method"`
}

// Record is all a repository's reviews come to, as of one commit. A new review
// reads some files and keeps what is known of the rest.
type Record struct {
	Commit string `json:"commit"`
	When   int64  `json:"when"`
	// Model and Second are the models of the last review's two passes.
	Model  string `json:"model"`
	Second string `json:"second,omitempty"`
	// Unproven is how many claims of the last review the code did not bear out.
	Unproven int `json:"unproven,omitempty"`
	// Ended is how many claims it ended with no new word on them: their code
	// had changed, and the file was read anew.
	Ended   int       `json:"ended,omitempty"`
	Entries []Step    `json:"entries"`
	Looks   []Look    `json:"looks"`
	Claims  []Settled `json:"claims"`
}

// Question is one claim as the second model is asked of it.
type Question struct {
	ID string `json:"id"`
	Claim
	// Unlinked are the steps that no link on the map leads to, by their place
	// in the path. A queue, a store, or a framework may carry the flow there.
	Unlinked []int `json:"no_link_to_step,omitempty"`
}

// Review is one review under way: what the first pass claimed, held to the
// code.
type Review struct {
	record Record
	asked  []Settled
	// Questions are what the second model is to prove wrong.
	Questions []Question
	// Refused says why each claim the code does not bear out is left out. It is
	// for whoever tunes the method, and never for the reader of a review.
	Refused []string
}

// Start holds a first pass to the code of a commit, and joins what is known
// already. was is the last record as it stands at this commit, and nil when
// there is none.
func Start(p Pass, was *Record, m *facts.Map, files Files, commit string, when int64) (*Review, error) {
	r := &Review{record: Record{Commit: commit, When: when, Model: p.Model}}
	read := map[string]bool{}
	for _, file := range p.Read {
		if _, held := files(file); held {
			read[file] = true
		}
	}
	if len(read) == 0 {
		return nil, errors.New("the model opened no file of this commit, so nothing was read")
	}
	enters := map[string]bool{}
	for _, e := range p.Entries {
		held, err := e.hold(files)
		if err == nil && !read[held.File] {
			err = fmt.Errorf("the model never opened %s", held.File)
		}
		if err != nil {
			r.Refused = append(r.Refused, "an entry point: "+err.Error())
			continue
		}
		if !slices.ContainsFunc(r.record.Entries, func(o Step) bool { return o.File == held.File && o.Line == held.Line }) {
			held.Does = flat(held.Does)
			r.record.Entries = append(r.record.Entries, held)
		}
		enters[held.File] = true
	}
	known := map[string]bool{}
	for file := range enters {
		known[file] = true
	}
	if was != nil {
		for _, e := range was.Entries {
			known[e.File] = true
			if !read[e.File] {
				r.record.Entries = append(r.record.Entries, e)
			}
		}
	}
	in := home(m)
	for i, c := range p.Claims {
		held, err := c.check(files, func(file string) bool {
			for entry := range known {
				if in(facts.File(entry)) == in(facts.File(file)) {
					return true
				}
			}
			return false
		})
		if err != nil {
			r.Refused = append(r.Refused, fmt.Sprintf("finding %d: %v", i+1, err))
			r.record.Unproven++
			continue
		}
		r.asked = append(r.asked, Settled{Claim: held, State: Unsure, Why: "no second pass settled it"})
	}
	fresh := r.asked
	if was != nil {
		for _, c := range was.Claims {
			again := slices.IndexFunc(fresh, func(n Settled) bool { return same(n.Claim, c.Claim) })
			switch {
			case c.State == Fixed:
				// What is fixed stays told, and a like claim now is another one.
				r.record.Claims = append(r.record.Claims, c)
			case again >= 0:
				// The new claim says it again, so it is the same one.
				fresh[again].Name, fresh[again].Stood, fresh[again].Rule = c.Name, c.Stood, c.Rule
			case !read[c.At.File]:
				r.record.Claims = append(r.record.Claims, c)
			case c.State == Wrong:
				r.record.Claims = append(r.record.Claims, c)
			case c.Changed():
				c.State, c.Why = Fixed, "the code on its path changed, and a review that read it again did not find it"
				r.record.Claims = append(r.record.Claims, c)
			case stale(c):
				r.record.Ended++
			default:
				// Still there and not named again. A model may miss one it once
				// found, so the second pass is asked and it ends only on proof.
				r.asked = append(r.asked, c)
			}
		}
		for _, l := range was.Looks {
			if !read[l.File] {
				r.record.Looks = append(r.record.Looks, l)
			}
		}
	}
	for file := range read {
		r.record.Looks = append(r.record.Looks, Look{file, commit, when, Method})
	}
	slices.SortFunc(r.record.Looks, func(a, b Look) int { return strings.Compare(a.File, b.File) })
	linked := links(m)
	for i, c := range r.asked {
		r.asked[i].Claim = c.Claim.named()
		q := Question{ID: fmt.Sprintf("F%d", i+1), Claim: c.Claim}
		q.Name, q.Path = "", slices.Clone(c.Path)
		for j, s := range q.Path {
			text, _ := files(s.File)
			q.Path[j].Code, q.Path[j].Print = strings.TrimSpace(strings.Split(text, "\n")[s.Line-1]), ""
			if j > 0 && !linked(q.Path[j-1].File, s.File) {
				q.Unlinked = append(q.Unlinked, j+1)
			}
		}
		r.Questions = append(r.Questions, q)
	}
	return r, nil
}

// same says two claims are about one flaw: one kind, on lines that meet.
func same(a, b Claim) bool {
	return a.At.File == b.At.File && a.At.First <= b.At.Last && b.At.First <= a.At.Last &&
		slices.ContainsFunc(a.Weaknesses, func(n int) bool { return slices.Contains(b.Weaknesses, n) })
}

// Settle answers the record once the second pass spoke. A claim is proved
// wrong only by a line that is in the code. What the pass left out, or said
// with no such line, is unsure and never gone. second is nil when there was no
// second pass, and then every claim is unsure. then answers the files of an
// older commit, and nil when this clone does not hold it.
func (r *Review) Settle(second *Pass, files Files, then func(commit string) Files) Record {
	out := r.record
	out.Claims = slices.Clone(out.Claims)
	said := map[string]Verdict{}
	if second != nil {
		out.Second = second.Model
		for _, v := range second.Verdicts {
			said[v.ID] = v
		}
	}
	for i, c := range r.asked {
		v, held := said[r.Questions[i].ID]
		secrets := c.secrets(files)
		why := plain(v.Why, secrets)
		switch {
		case !held:
			c.State, c.Why = Unsure, "no second pass settled it"
		case v.Word == saysStands:
			c.State, c.Why, c.Guard, c.Stood = Found, why, nil, out.Commit
		case v.Word == saysWrong && v.Guard != nil:
			guard, err := v.Guard.hold(files)
			if err != nil {
				c.State, c.Why = Unsure, "the second pass called it wrong, and the guard it names is not in the code"
				break
			}
			guard.Does = plain(guard.Does, secrets)
			c.State, c.Why, c.Guard = Wrong, why, &guard
			if c.Stood != "" && c.Stood != out.Commit && isNew(guard, then(c.Stood)) {
				c.State = Fixed
			}
		case v.Word == saysWrong:
			c.State, c.Why = Unsure, "the second pass called it wrong and named no guard: "+why
		default:
			c.State, c.Why = Unsure, why
		}
		out.Claims = append(out.Claims, c)
	}
	return out
}

// isNew says a guard was not there at an older commit, so someone put it there.
// One that was is no fix: the second model only now saw it.
func isNew(guard Step, then Files) bool {
	if then == nil {
		return false
	}
	_, there := guard.again(then)
	return !there
}

// changed is why a claim is unsure once the code on its path is not what it
// was.
const changed = "the code on its path changed since it was read"

// Changed says the claim was found, and its code has changed since. That may
// have fixed it.
func (c Settled) Changed() bool { return stale(c) && c.Stood != "" }

func stale(c Settled) bool { return c.State == Unsure && c.Why == changed }

// At answers the record as it stands at another commit. next answers where a
// file is there. A claim whose code changed is unsure until someone reads it
// again, and so is one whose guard is gone.
func (r Record) At(commit string, next func(path string) (string, bool), files Files) Record {
	out := r
	out.Commit = commit
	out.Entries, out.Looks, out.Claims = nil, nil, nil
	for _, l := range r.Looks {
		if file, held := next(l.File); held {
			l.File = file
			out.Looks = append(out.Looks, l)
		}
	}
	for _, e := range r.Entries {
		if file, held := next(e.File); held {
			e.File = file
			e, _ = e.again(files)
			out.Entries = append(out.Entries, e)
		}
	}
	for _, c := range r.Claims {
		if _, held := next(c.At.File); !held {
			if c.State == Fixed {
				out.Claims = append(out.Claims, c)
			}
			continue // the flaw went with the file
		}
		var whole bool
		c.Claim, whole = c.Claim.on(next, files)
		guarded := false
		if c.Guard != nil {
			guard := *c.Guard
			if file, held := next(guard.File); held {
				guard.File = file
				guard, guarded = guard.again(files)
				c.Guard = &guard
			}
		}
		if c.State == Fixed {
			if whole && !guarded {
				c.State, c.Why, c.Guard = Unsure, "it was fixed, and the code it was found in is back", nil
			}
			out.Claims = append(out.Claims, c)
			continue
		}
		if whole && c.State == Wrong {
			if !guarded {
				c.State, c.Why, c.Guard = Unsure, "the guard that proved it wrong is gone", nil
				out.Claims = append(out.Claims, c)
				continue
			}
		}
		if !whole {
			c.State, c.Why, c.Guard = Unsure, changed, nil
		}
		out.Claims = append(out.Claims, c)
	}
	return out
}

// on carries a claim to another commit, where next answers where each file is.
// It is false when the code on its path is not there as it was.
func (c Claim) on(next func(path string) (string, bool), files Files) (Claim, bool) {
	c.Path = slices.Clone(c.Path)
	file, whole := next(c.At.File)
	if whole {
		c.At.File = file
	}
	for i, s := range c.Path {
		file, held := next(s.File)
		if whole = whole && held; held {
			c.Path[i].File = file
		}
	}
	if !whole {
		return c, false
	}
	return c.again(files)
}

// Facts answers what the record says as facts: which files were read, and how
// many flaws of each kind were found in each. reader names whoever asks.
func (r Record) Facts(m *facts.Map) (*facts.Map, error) {
	const reader = "findings"
	out := facts.New()
	errs := []error{out.AddMeasure(facts.Measure{Part: facts.Repository(), Kind: facts.KindRan + facts.Reviewer, Value: 1, Reader: reader})}
	enters, unsure := map[string]bool{}, map[string]int{}
	for _, e := range r.Entries {
		enters[e.File] = true
	}
	for _, c := range r.Claims {
		switch id := facts.File(c.At.File); {
		case c.State == Unsure:
			unsure[c.At.File]++
		case c.State == Found && on(m, id):
			errs = append(errs, out.AddFinding(facts.Finding{Part: id, Checker: facts.Reviewer, Rule: c.Claim.Rule(), Count: 1, Reader: reader}))
		}
	}
	for _, l := range r.Looks {
		if id := facts.File(l.File); on(m, id) {
			errs = append(errs, out.AddLook(facts.Look{Part: id, How: facts.Reviewer, Method: l.Method, Commit: l.Commit, When: l.When,
				Entry: enters[l.File], Unsure: unsure[l.File], Reader: reader}))
		}
	}
	return out, errors.Join(errs...)
}

func on(m *facts.Map, id facts.ID) bool {
	_, held := m.Part(id)
	return held
}

// Of are the claims in one state, in the order they were ranked.
func (r Record) Of(s State) (out []Settled) {
	for _, c := range r.Claims {
		if c.State == s {
			out = append(out, c)
		}
	}
	return out
}

// Parse reads a record back.
func Parse(text []byte) (*Record, error) {
	var r Record
	if err := json.Unmarshal(text, &r); err != nil {
		return nil, err
	}
	for i, c := range r.Claims {
		if len(c.Weaknesses) == 0 || len(c.Path) == 0 || c.State == Wrong && c.Guard == nil {
			return nil, errors.New("a claim in it is not whole")
		}
		r.Claims[i].Claim = c.Claim.named() // an older record names none
	}
	return &r, nil
}
