package laws_test

import (
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
)

// own reads Caliper's own laws, and judges its code as it stands.
func own(t *testing.T, r *gittest.Repo) (*facts.Map, *laws.File) {
	t.Helper()
	r.Commit("a change")
	c, err := read.Open(t.Context(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	text, held, err := c.Text(t.Context(), "HEAD", laws.Path)
	if err != nil || !held {
		t.Fatalf("Caliper has no laws: %v", err)
	}
	f, err := laws.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.At(t.Context(), "HEAD", read.Code...)
	if err != nil {
		t.Fatal(err)
	}
	return m, f
}

// Caliper is guarded by its own laws. Each is broken on paper, so none is a
// law that cannot fail.
func TestCaliperKeepsItsOwnLaws(t *testing.T) {
	r := gittest.New(t)
	r.Copy("../..")
	m, f := own(t, r)
	for _, l := range f.Judge(m) {
		for _, b := range l.Breaks {
			t.Errorf("%s uses %s, and that breaks %s.\n%s\nFix: %s\nWhen the law and the work disagree, stop and ask the owner.",
				b.Link.From.Path(), b.Link.To.Path(), l.Law.Name, l.Law.Says, l.Law.Fix)
		}
		for _, d := range l.Doubts {
			t.Errorf("%s is not judged in full: %s", l.Law.Name, d)
		}
		if l.Law.Origin != laws.Decision || !strings.HasPrefix(l.Law.Source, "ORC-0083") {
			t.Errorf("%s comes from the %s %q, not from the design", l.Law.Name, l.Law.Origin, l.Law.Source)
		}
	}
	proofs, err := f.Prove(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range proofs {
		if !p.CanFail() {
			t.Errorf("%s cannot fail: %d links should break it, and it did not notice %v", p.Law, len(p.Tried), p.Missed)
		}
	}
}

// A new package joins a part, or no law would guard it.
func TestEachOfCalipersPackagesIsInItsLaws(t *testing.T) {
	r := gittest.New(t)
	r.Copy("../..")
	m, _ := own(t, r)
	c, err := read.Open(t.Context(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	text, _, err := c.Text(t.Context(), "HEAD", laws.Path)
	if err != nil {
		t.Fatal(err)
	}
	const module = "github.com/orchard-suite/caliper/"
	for _, p := range m.Parts() {
		name, ours := strings.CutPrefix(p.ID.Path(), module+"internal/")
		if p.ID.Grain() != facts.GrainUnit || !ours || p.In.IsZero() || name == "plugin" {
			continue // The plugin holds a test alone.
		}
		if !strings.Contains(string(text), "./internal/"+name) {
			t.Errorf("internal/%s is in no part of %s", name, laws.Path)
		}
	}
}
