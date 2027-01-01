package facts

import (
	"errors"
	"fmt"
	"slices"
)

// Reviewer is the name Caliper's AI reviewer goes by, as a checker and in each
// look. Its first word is Caliper, so no law can hold what it finds.
const Reviewer = "caliper-reviewer"

// Look is the last time something read a part, and how. A part with no look
// was not read, which is never the same as read and clear.
type Look struct {
	Part ID `json:"part"`
	// How names what read it, and Method is the version of the method it used.
	How    string `json:"how"`
	Method int    `json:"method"`
	// Commit is the commit it was read at, and When is in seconds since 1970
	// began.
	Commit string `json:"commit"`
	When   int64  `json:"when"`
	// Entry says requests enter the system in this part.
	Entry bool `json:"entry,omitempty"`
	// Unsure is how many claims about the part nobody could settle.
	Unsure int    `json:"unsure,omitempty"`
	Reader string `json:"reader"`
}

// Name is the part and what read it. A later look takes the place of an
// earlier one, so neither the commit nor the time is in it.
func (l Look) Name() string { return join(l.Part.String(), escape(l.How, "")) }

func (l Look) check() error {
	if l.When <= 0 || l.Unsure < 0 {
		return fmt.Errorf("facts: the look %q does not say when it was, or counts less than nothing", l.Name())
	}
	return checkOn(l.Part, l.Reader, "a look", l.How, l.Commit)
}

// AddLook adds a look. Of two at one part, the later one stands.
func (m *Map) AddLook(l Look) error {
	if err := l.check(); err != nil {
		return err
	}
	if was, held := m.looks[l.Name()]; !held || l.When > was.When {
		m.looks[l.Name()] = l
	}
	return nil
}

// Looks are every look.
func (m *Map) Looks() []Look { return byName(m.looks) }

// SetReview takes off a map all the reviewer found and read, and puts there
// what the latest of several maps says of each part. A review reads some parts
// and not others, so what it did not read stands as it last was. What a map
// says of a part nobody says was read counts only where no other map knows
// better.
func (m *Map) SetReview(from ...*Map) error {
	latest := map[ID]Look{}
	source := map[ID]*Map{}
	for _, each := range from {
		for _, l := range each.Looks() {
			if was, held := latest[l.Part]; l.How == Reviewer && (!held || l.When > was.When) {
				latest[l.Part], source[l.Part] = l, each
			}
		}
	}
	ran := false
	var found []Finding
	for _, each := range from {
		ran = ran || slices.Contains(each.Ran(), Reviewer)
		for _, f := range each.Findings() {
			if f.Checker != Reviewer {
				continue
			}
			if source[f.Part] == nil {
				source[f.Part] = each
			}
			if source[f.Part] == each {
				found = append(found, f)
			}
		}
	}
	for name, f := range m.findings {
		if f.Checker == Reviewer {
			delete(m.findings, name)
		}
	}
	for name, l := range m.looks {
		if l.How == Reviewer {
			delete(m.looks, name)
		}
	}
	var errs []error
	for _, l := range latest {
		errs = append(errs, m.AddLook(l))
	}
	errs = append(errs, each(found, m.AddFinding))
	if ran && !slices.Contains(m.Ran(), Reviewer) {
		errs = append(errs, m.AddMeasure(Measure{Part: Repository(), Kind: KindRan + Reviewer, Value: 1, Reader: "findings"}))
	}
	return errors.Join(errs...)
}
