package facts

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Map holds the facts about one repository at one commit. A reader fills
// one, and Merge joins the maps of several.
type Map struct {
	parts    map[ID]ID
	links    map[string]Link
	measures map[string]Measure
	findings map[string]Finding
	coverage map[string]Coverage
	owners   map[string]Owner
	changes  map[string]Change
	looks    map[string]Look
}

// New is an empty map.
func New() *Map {
	return &Map{
		parts:    map[ID]ID{},
		links:    map[string]Link{},
		measures: map[string]Measure{},
		findings: map[string]Finding{},
		coverage: map[string]Coverage{},
		owners:   map[string]Owner{},
		changes:  map[string]Change{},
		looks:    map[string]Look{},
	}
}

// Clone answers a map of the same facts. A change to one is none to the
// other, so a change can be tried on paper.
func (m *Map) Clone() *Map {
	return &Map{
		parts:    maps.Clone(m.parts),
		links:    maps.Clone(m.links),
		measures: maps.Clone(m.measures),
		findings: maps.Clone(m.findings),
		coverage: maps.Clone(m.coverage),
		owners:   maps.Clone(m.owners),
		changes:  maps.Clone(m.changes),
		looks:    maps.Clone(m.looks),
	}
}

// Cut takes a link off the map. Its ends stay.
func (m *Map) Cut(l Link) { delete(m.links, l.settled().Name()) }

// AddPart adds a part. Readers know different things about where a part
// belongs, so the finest answer stands: a file git puts in the repository
// moves into the unit a lister names. Two answers of one grain are refused.
func (m *Map) AddPart(p Part) error {
	if err := p.check(); err != nil {
		return err
	}
	was, held := m.parts[p.ID]
	switch {
	case !held || was.grain.rank() < p.In.grain.rank():
		m.parts[p.ID] = p.In
	case was != p.In && was.grain == p.In.grain:
		return fmt.Errorf("facts: %s belongs to both %s and %s", p.ID, was, p.In)
	}
	return nil
}

// AddLink adds a link, or its sources to the link already held.
func (m *Map) AddLink(l Link) error {
	if err := l.check(); err != nil {
		return err
	}
	l = l.settled()
	name := l.Name()
	sources := append(slices.Clone(l.Sources), m.links[name].Sources...)
	slices.SortFunc(sources, func(a, b Source) int {
		return cmp.Or(cmp.Compare(a.Provenance, b.Provenance), cmp.Compare(a.Reader, b.Reader))
	})
	l.Sources = slices.Compact(sources)
	m.links[name] = l
	return nil
}

// AddMeasure adds a measure. A second value for the same one is refused.
func (m *Map) AddMeasure(f Measure) error {
	if err := f.check(); err != nil {
		return err
	}
	if was, held := m.measures[f.Name()]; held && was != f {
		return fmt.Errorf("facts: two values for the measure %q", f.Name())
	}
	m.measures[f.Name()] = f
	return nil
}

// AddFinding adds a finding, and counts it with the ones already held under
// its name.
func (m *Map) AddFinding(f Finding) error {
	if err := f.check(); err != nil {
		return err
	}
	if was, held := m.findings[f.Name()]; held {
		if was.Reader != f.Reader {
			return twoReaders(f.Name(), was.Reader, f.Reader)
		}
		f.Count += was.Count
	}
	m.findings[f.Name()] = f
	return nil
}

// AddCoverage adds coverage to a part. A line any run of the tests ran was
// run.
func (m *Map) AddCoverage(f Coverage) error {
	if err := f.check(); err != nil {
		return err
	}
	was, held := m.coverage[f.Name()]
	if held && was.Reader != f.Reader {
		return twoReaders(f.Name(), was.Reader, f.Reader)
	}
	f.Ran = f.Ran.with(was.Ran)
	f.Missed = f.Missed.with(was.Missed).without(f.Ran)
	m.coverage[f.Name()] = f
	return nil
}

// AddOwner adds one who answers for a part.
func (m *Map) AddOwner(f Owner) error {
	if err := f.check(); err != nil {
		return err
	}
	if was, held := m.owners[f.Name()]; held && was.Reader != f.Reader {
		return twoReaders(f.Name(), was.Reader, f.Reader)
	}
	m.owners[f.Name()] = f
	return nil
}

// AddChange adds a change. A second account of the same commit is refused.
func (m *Map) AddChange(f Change) error {
	f = f.settled()
	if err := f.check(); err != nil {
		return err
	}
	if was, held := m.changes[f.Name()]; held && !(was.Author == f.Author && was.When == f.When && slices.Equal(was.Files, f.Files)) {
		return fmt.Errorf("facts: two accounts of the change %s", f.Commit)
	}
	m.changes[f.Name()] = f
	return nil
}

func twoReaders(name, a, b string) error {
	return fmt.Errorf("facts: the readers %s and %s both give %q", a, b, name)
}

// Parts are every part, by name. The other lists are in that order too.
func (m *Map) Parts() []Part {
	named := make(map[string]Part, len(m.parts))
	for id, in := range m.parts {
		named[id.String()] = Part{ID: id, In: in}
	}
	return byName(named)
}

// Part answers one part, and false when the map does not hold it.
func (m *Map) Part(id ID) (Part, bool) {
	in, held := m.parts[id]
	return Part{ID: id, In: in}, held
}

// Holder answers the file a symbol is in, or its unit where the map names no
// file for it. Any other part answers for itself.
func (m *Map) Holder(id ID) ID {
	for id.grain == GrainSymbol {
		in := m.parts[id]
		if in.IsZero() {
			break
		}
		id = in
	}
	return id
}

// Links are every link.
func (m *Map) Links() []Link { return byName(m.links) }

// Measures are every measure.
func (m *Map) Measures() []Measure { return byName(m.measures) }

// Tests are the files a reader said are tests.
func (m *Map) Tests() map[ID]bool {
	tests := map[ID]bool{}
	for _, f := range m.measures {
		if f.Kind == KindTest {
			tests[f.Part] = true
		}
	}
	return tests
}

// Ran are the checkers that looked at the repository, in the order of their
// names. What any other one would find is not known.
func (m *Map) Ran() []string {
	var out []string
	for _, f := range m.measures {
		if name, ran := strings.CutPrefix(f.Kind, KindRan); ran && f.Part == Repository() {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Findings are every finding.
func (m *Map) Findings() []Finding { return byName(m.findings) }

// Coverage is every part's coverage.
func (m *Map) Coverage() []Coverage { return byName(m.coverage) }

// Owners are every owner of every part.
func (m *Map) Owners() []Owner { return byName(m.owners) }

// Changes are every change, in the order of their commits' ids, which says
// nothing of when they were made.
func (m *Map) Changes() []Change { return byName(m.changes) }

func byName[F any](held map[string]F) []F {
	out := make([]F, 0, len(held))
	for _, name := range slices.Sorted(maps.Keys(held)) {
		out = append(out, held[name])
	}
	return out
}

// Merge adds every fact of another map to this one.
func (m *Map) Merge(other *Map) error { return m.addAll(other.document()) }

// Check says whether every part a fact names is on the map. A reader's own
// map may name parts another reader adds; a whole map may not.
func (m *Map) Check() error {
	var errs []error
	need := func(id ID, name string) {
		if _, held := m.parts[id]; !held {
			errs = append(errs, fmt.Errorf("facts: %q names %s, which is not on the map", name, id))
		}
	}
	for _, p := range m.Parts() {
		if !p.In.IsZero() {
			need(p.In, p.Name())
		}
	}
	for _, l := range m.Links() {
		need(l.From, l.Name())
		need(l.To, l.Name())
	}
	for _, f := range m.Measures() {
		need(f.Part, f.Name())
	}
	for _, f := range m.Findings() {
		need(f.Part, f.Name())
	}
	for _, f := range m.Coverage() {
		need(f.Part, f.Name())
	}
	for _, f := range m.Owners() {
		need(f.Part, f.Name())
	}
	for _, f := range m.Looks() {
		need(f.Part, f.Name())
	}
	for _, f := range m.Changes() {
		for _, t := range f.Files {
			need(t.File, f.Name())
		}
	}
	return errors.Join(errs...)
}

// Carried is a map under the names its files have at another commit, so
// its facts compare by name with the facts found there.
type Carried struct {
	// Kept holds the facts that are still about something.
	Kept *Map
	// Lost holds the facts that went with files that are gone, under the
	// names they had.
	Lost *Map
	// Moved holds each part whose name changed, by its name before.
	Moved map[ID]ID
}

// Now answers the name a part of the first map has now, and false when it
// went with a file that is gone.
func (c *Carried) Now(id ID) (ID, bool) {
	if _, lost := c.Lost.parts[id]; lost {
		return id, false
	}
	if now, moved := c.Moved[id]; moved {
		return now, true
	}
	return id, true
}

// Follow answers this map under the names its files have at another commit.
// next gives a file's path there, and false when the file is gone; a file
// that is gone takes its facts, its symbols, and its links with it, and a
// change goes when every file it touched has.
func (m *Map) Follow(next func(path string) (string, bool)) (*Carried, error) {
	out := &Carried{Kept: New(), Lost: New(), Moved: map[ID]ID{}}
	from := map[ID]ID{}
	d := m.document()
	// A symbol is gone with the file it is in, whatever names it.
	gone := func(id ID) bool {
		for !id.IsZero() {
			if _, ok := id.follow(next); !ok {
				return true
			}
			id = m.parts[id]
		}
		return false
	}
	// move renames every part a fact names, or none of them when one is gone.
	move := func(ids ...*ID) bool {
		for _, id := range ids {
			if gone(*id) {
				return false
			}
		}
		for _, id := range ids {
			if !id.IsZero() {
				*id, _ = id.follow(next)
			}
		}
		return true
	}
	kept, lost := document{Format: d.Format}, document{Format: d.Format}
	for _, p := range d.Parts {
		was := p.ID
		if !move(&p.ID, &p.In) {
			lost.Parts = append(lost.Parts, p)
			continue
		}
		if other, taken := from[p.ID]; taken {
			return nil, fmt.Errorf("facts: %s and %s would both be named %s", other, was, p.ID)
		}
		from[p.ID] = was
		if was != p.ID {
			out.Moved[was] = p.ID
		}
		kept.Parts = append(kept.Parts, p)
	}
	kept.Links, lost.Links = split(d.Links, func(f *Link) bool { return move(&f.From, &f.To) })
	kept.Measures, lost.Measures = split(d.Measures, func(f *Measure) bool { return move(&f.Part) })
	kept.Findings, lost.Findings = split(d.Findings, func(f *Finding) bool { return move(&f.Part) })
	kept.Coverage, lost.Coverage = split(d.Coverage, func(f *Coverage) bool { return move(&f.Part) })
	kept.Owners, lost.Owners = split(d.Owners, func(f *Owner) bool { return move(&f.Part) })
	kept.Looks, lost.Looks = split(d.Looks, func(f *Look) bool { return move(&f.Part) })
	kept.Changes, lost.Changes = split(d.Changes, func(f *Change) bool {
		files, _ := split(f.Files, func(t *Touch) bool { return move(&t.File) })
		if len(files) > 0 {
			f.Files = files
		}
		return len(files) > 0
	})
	return out, errors.Join(out.Kept.addAll(kept), out.Lost.addAll(lost))
}

// split moves each fact, and answers the ones that moved and the ones that
// could not, which are left as they were.
func split[F any](list []F, move func(*F) bool) (kept, lost []F) {
	for _, f := range list {
		if move(&f) {
			kept = append(kept, f)
		} else {
			lost = append(lost, f)
		}
	}
	return kept, lost
}

// Format is the shape Encode writes. It goes up when that shape, or what a
// name is made of, changes. Maps kept in git notes are read back at every
// later version, and git cannot give their facts again: raise it only with a
// Decode that still reads the ones before.
const Format = 2

// document is the map as it is written: each list in the order of its names,
// so equal maps are equal bytes.
type document struct {
	Format   int        `json:"format"`
	Parts    []Part     `json:"parts"`
	Links    []Link     `json:"links"`
	Measures []Measure  `json:"measures"`
	Findings []Finding  `json:"findings"`
	Coverage []Coverage `json:"coverage"`
	Owners   []Owner    `json:"owners"`
	Changes  []Change   `json:"changes"`
	// Looks came later than the format. A map with none is written as it was
	// before them, and an older Caliper reads past them, so the format stands.
	Looks []Look `json:"looks,omitempty"`
}

func (m *Map) document() document {
	return document{Format, m.Parts(), m.Links(), m.Measures(), m.Findings(), m.Coverage(), m.Owners(), m.Changes(), m.Looks()}
}

func (m *Map) addAll(d document) error {
	return errors.Join(
		each(d.Parts, m.AddPart),
		each(d.Links, m.AddLink),
		each(d.Measures, m.AddMeasure),
		each(d.Findings, m.AddFinding),
		each(d.Coverage, m.AddCoverage),
		each(d.Owners, m.AddOwner),
		each(d.Changes, m.AddChange),
		each(d.Looks, m.AddLook),
	)
}

func each[F any](list []F, add func(F) error) error {
	var errs []error
	for _, f := range list {
		errs = append(errs, add(f))
	}
	return errors.Join(errs...)
}

// Encode writes the map. Two maps of the same facts write the same bytes,
// in whatever order the facts were added.
func (m *Map) Encode() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(m.document())
	return b.Bytes(), err
}

// Decode reads what Encode wrote, and refuses another format.
func Decode(text []byte) (*Map, error) {
	var d document
	if err := json.Unmarshal(text, &d); err != nil {
		return nil, fmt.Errorf("facts: %w", err)
	}
	if d.Format != Format {
		return nil, fmt.Errorf("facts: a map of format %d, and this reads format %d", d.Format, Format)
	}
	m := New()
	if err := m.addAll(d); err != nil {
		return nil, err
	}
	return m, nil
}
