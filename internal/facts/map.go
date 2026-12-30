package facts

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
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
	}
}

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
	sources := append(slices.Clone(l.Sources), m.links[l.Name()].Sources...)
	slices.SortFunc(sources, func(a, b Source) int {
		return cmp.Or(cmp.Compare(a.Provenance, b.Provenance), cmp.Compare(a.Reader, b.Reader))
	})
	l.Sources = slices.Compact(sources)
	m.links[l.Name()] = l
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
	out := make([]Part, 0, len(m.parts))
	for id, in := range m.parts {
		out = append(out, Part{ID: id, In: in})
	}
	slices.SortFunc(out, func(a, b Part) int { return cmp.Compare(a.Name(), b.Name()) })
	return out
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
	for _, f := range m.Changes() {
		for _, t := range f.Files {
			need(t.File, f.Name())
		}
	}
	return errors.Join(errs...)
}

// Follow answers this map under the names its files have at another commit.
// next gives a file's path there, and false when the file is gone; a file
// that is gone takes its facts, its symbols, and its links with it, and a
// change goes when every file it touched has.
func (m *Map) Follow(next func(path string) (string, bool)) (*Map, error) {
	out := New()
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
	move := func(ids ...*ID) bool {
		for _, id := range ids {
			if id.IsZero() {
				continue
			}
			if gone(*id) {
				return false
			}
			*id, _ = id.follow(next)
		}
		return true
	}
	kept := document{Format: d.Format}
	for _, p := range d.Parts {
		was := p.ID
		if !move(&p.ID, &p.In) {
			continue
		}
		if other, taken := from[p.ID]; taken {
			return nil, fmt.Errorf("facts: %s and %s would both be named %s", other, was, p.ID)
		}
		from[p.ID] = was
		kept.Parts = append(kept.Parts, p)
	}
	for _, f := range d.Links {
		if move(&f.From, &f.To) {
			kept.Links = append(kept.Links, f)
		}
	}
	for _, f := range d.Measures {
		if move(&f.Part) {
			kept.Measures = append(kept.Measures, f)
		}
	}
	for _, f := range d.Findings {
		if move(&f.Part) {
			kept.Findings = append(kept.Findings, f)
		}
	}
	for _, f := range d.Coverage {
		if move(&f.Part) {
			kept.Coverage = append(kept.Coverage, f)
		}
	}
	for _, f := range d.Owners {
		if move(&f.Part) {
			kept.Owners = append(kept.Owners, f)
		}
	}
	for _, f := range d.Changes {
		var files []Touch
		for _, t := range f.Files {
			if move(&t.File) {
				files = append(files, t)
			}
		}
		if f.Files = files; len(files) > 0 {
			kept.Changes = append(kept.Changes, f)
		}
	}
	return out, out.addAll(kept)
}

// Format is the shape Encode writes. It goes up when that shape, or what a
// name is made of, changes.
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
}

func (m *Map) document() document {
	return document{Format, m.Parts(), m.Links(), m.Measures(), m.Findings(), m.Coverage(), m.Owners(), m.Changes()}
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
