package facts

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

// LinkKind says how one part ties to another.
type LinkKind string

// The kinds of link.
const (
	Imports     LinkKind = "imports"
	Calls       LinkKind = "calls"
	Reads       LinkKind = "reads"
	ChangesWith LinkKind = "changes-with"
	CopyOf      LinkKind = "copy-of"
)

func (k LinkKind) known() bool {
	switch k {
	case Imports, Calls, Reads, ChangesWith, CopyOf:
		return true
	}
	return false
}

// Mutual says the link reads the same from either end, so it says nothing of
// which part uses the other.
func (k LinkKind) Mutual() bool { return k == ChangesWith || k == CopyOf }

// Provenance says where a link came from.
type Provenance string

const (
	// Declared links are read from code.
	Declared Provenance = "declared"
	// Resolved links are worked out from a plan, a trace, or history.
	Resolved Provenance = "resolved"
)

// Part is one node of the map and the part it belongs to. A unit or a symbol
// that belongs to nothing is code the repository does not hold: what it
// uses, such as a third-party package, or what uses it.
type Part struct {
	ID ID `json:"id"`
	In ID `json:"in,omitzero"`
}

// Name is the part's ID as text.
func (p Part) Name() string { return p.ID.String() }

func (p Part) check() error {
	if err := p.ID.check(); err != nil {
		return err
	}
	if p.In.IsZero() {
		if p.ID.grain == GrainFile {
			return fmt.Errorf("facts: %s belongs to no part", p.ID)
		}
		return nil
	}
	if err := p.In.check(); err != nil {
		return err
	}
	if p.In.grain.rank() >= p.ID.grain.rank() {
		return fmt.Errorf("facts: %s cannot belong to %s", p.ID, p.In)
	}
	return nil
}

// Source is one reader's word for a link.
type Source struct {
	Provenance Provenance `json:"provenance"`
	Reader     string     `json:"reader"`
}

// Link ties one part to another. Several readers may see the same link; it
// stays one link, with each of them as a source.
type Link struct {
	From    ID       `json:"from"`
	To      ID       `json:"to"`
	Kind    LinkKind `json:"kind"`
	Sources []Source `json:"sources"`
}

// Name is the link's two ends and its kind.
func (l Link) Name() string { return join(l.From.String(), string(l.Kind), l.To.String()) }

// settled puts the ends of a mutual link in one order, so it has one name.
func (l Link) settled() Link {
	if l.Kind.Mutual() && l.From.String() > l.To.String() {
		l.From, l.To = l.To, l.From
	}
	return l
}

func (l Link) check() error {
	if err := errors.Join(l.From.check(), l.To.check()); err != nil {
		return err
	}
	if !l.Kind.known() {
		return fmt.Errorf("facts: %q is not a kind of link", l.Kind)
	}
	if len(l.Sources) == 0 {
		return fmt.Errorf("facts: the link %q has no source", l.Name())
	}
	for _, s := range l.Sources {
		if s.Provenance != Declared && s.Provenance != Resolved {
			return fmt.Errorf("facts: %q is not where a link comes from", s.Provenance)
		}
		if s.Reader == "" {
			return fmt.Errorf("facts: the link %q names no reader", l.Name())
		}
	}
	return nil
}

// Measure is one number about a part, such as its lines or its changes.
type Measure struct {
	Part   ID      `json:"part"`
	Kind   string  `json:"kind"`
	Value  float64 `json:"value"`
	Reader string  `json:"reader"`
}

// The kinds of measure Caliper's own engines read.
const (
	// KindLines is how many lines a file holds.
	KindLines = "lines"
	// KindOrder is a Terraform root's place, from 1, in the order its company
	// runs a change through its roots.
	KindOrder = "order"
	// KindRan opens the measure that says a checker looked at the repository,
	// always as 1. The checker's name follows it. A checker that looked and
	// found nothing is told by it from one that never ran.
	KindRan = "ran "
)

// KindTest is the measure that says a file is a test, always as 1. Only the
// reader of a language writes it, since each language says it another way.
const KindTest = "test"

// Name is the part and the kind of measure.
func (m Measure) Name() string { return join(m.Part.String(), escape(m.Kind, "")) }

func (m Measure) check() error {
	if math.IsNaN(m.Value) || math.IsInf(m.Value, 0) {
		return fmt.Errorf("facts: the measure %q has no value", m.Name())
	}
	return checkOn(m.Part, m.Reader, "a measure", m.Kind)
}

// Finding is what a checker found on a part, and how many times. It says
// nothing of how bad that is: a map holds no verdict.
type Finding struct {
	Part    ID     `json:"part"`
	Checker string `json:"checker"`
	Rule    string `json:"rule"`
	Count   int    `json:"count"`
	Reader  string `json:"reader"`
}

// Name is the part, the checker, and its rule.
func (f Finding) Name() string {
	return join(f.Part.String(), escape(f.Checker, ""), escape(f.Rule, ""))
}

func (f Finding) check() error {
	if f.Count < 1 {
		return fmt.Errorf("facts: the finding %q counts nothing", f.Name())
	}
	return checkOn(f.Part, f.Reader, "a finding", f.Checker, f.Rule)
}

// Coverage is which lines of a file or a symbol the tests ran, and which
// they could have run and did not. The lines are its content: its name is
// its part.
type Coverage struct {
	Part   ID     `json:"part"`
	Ran    Lines  `json:"ran"`
	Missed Lines  `json:"missed"`
	Reader string `json:"reader"`
}

// Name is the part.
func (c Coverage) Name() string { return c.Part.String() }

func (c Coverage) check() error {
	if g := c.Part.grain; g != GrainFile && g != GrainSymbol {
		return fmt.Errorf("facts: coverage sits on a file or a symbol, not on %s", c.Part)
	}
	return checkOn(c.Part, c.Reader, "coverage")
}

// Owner is one who answers for a unit or a file. A part may have several.
type Owner struct {
	Part   ID     `json:"part"`
	Owner  string `json:"owner"`
	Reader string `json:"reader"`
}

// Name is the part and its owner.
func (o Owner) Name() string { return join(o.Part.String(), escape(o.Owner, "")) }

func (o Owner) check() error {
	if g := o.Part.grain; g != GrainUnit && g != GrainFile {
		return fmt.Errorf("facts: a unit or a file has an owner, not %s", o.Part)
	}
	return checkOn(o.Part, o.Reader, "an owner", o.Owner)
}

// Change is one commit: who made it, when, and the files it touched. The
// files that change together are the ones one change names.
type Change struct {
	Commit string `json:"commit"`
	// Author is one name for one person, and empty when the commit gives none.
	Author string `json:"author"`
	// When is in seconds since 1970 began.
	When int64 `json:"when"`
	// Files holds only files on the map, by the names they have there: one
	// that is gone since is not counted here.
	Files []Touch `json:"files"`
}

// Touch is one file a change touched.
type Touch struct {
	File ID `json:"file"`
	// From is the name the file had until this change renamed it. It is what
	// was true that day, so it never follows the file, and no part has to have
	// it now.
	From ID `json:"from,omitzero"`
}

// Name is the commit.
func (c Change) Name() string { return escape(c.Commit, "") }

// settled puts the files in the order of their names.
func (c Change) settled() Change {
	c.Files = slices.SortedFunc(slices.Values(c.Files), func(a, b Touch) int {
		return cmp.Compare(a.File.String(), b.File.String())
	})
	return c
}

// check is of a settled change.
func (c Change) check() error {
	if c.Commit == "" {
		return errors.New("facts: a change names no commit")
	}
	if len(c.Files) == 0 {
		return fmt.Errorf("facts: the change %s touched no file", c.Commit)
	}
	for i, t := range c.Files {
		if err := t.File.check(); err != nil {
			return err
		}
		if t.File.grain != GrainFile || (!t.From.IsZero() && t.From.grain != GrainFile) {
			return fmt.Errorf("facts: the change %s touched %s, which is not a file", c.Commit, t.File)
		}
		if i > 0 && c.Files[i-1].File == t.File {
			return fmt.Errorf("facts: the change %s names %s twice", c.Commit, t.File)
		}
	}
	return nil
}

func checkOn(part ID, reader, what string, words ...string) error {
	if err := part.check(); err != nil {
		return err
	}
	for _, w := range append(words, reader) {
		if w == "" {
			return fmt.Errorf("facts: %s on %s is missing a word that names it or its reader", what, part)
		}
	}
	return nil
}

// join makes one name of several words. No word holds a tab: escape writes
// one as %09.
func join(words ...string) string { return strings.Join(words, "\t") }
