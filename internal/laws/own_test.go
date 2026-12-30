package laws_test

import (
	"path"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
)

// own reads Caliper's own laws, and judges its code as it stands.
func own(t *testing.T, r *gittest.Repo) (*facts.Map, []laws.Result) {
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
	return m, f.Judge(m)
}

// Caliper is guarded by its own laws. Each has an import that would break it,
// so none is a law that cannot fail.
func TestCaliperKeepsItsOwnLaws(t *testing.T) {
	r := gittest.New(t)
	r.Copy("../..")
	_, results := own(t, r)
	for _, l := range results {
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

	if t.Failed() {
		return // A real break would be taken for the made-up one below.
	}

	const code = "github.com/orchard-suite/caliper/internal/"
	breaks := map[string][2]string{
		"readers-never-judge":       {"read", code + "graph"},
		"doors-hold-no-logic":       {"cli", code + "git"},
		"engines-work-on-the-map":   {"graph", "os"},
		"languages-read-text-alone": {"terraform", "example.com/a/client"},
		"only-git-runs-programs":    {"read", "os/exec"},
	}
	for _, b := range breaks {
		r.Write("internal/"+b[0]+"/bad_"+path.Base(b[1])+".go", "package "+b[0]+"\n\nimport _ \""+b[1]+"\"\n")
	}
	_, results = own(t, r)
	if len(results) != len(breaks) {
		t.Errorf("%d laws, and a break of %d", len(results), len(breaks))
	}
	for _, l := range results {
		b := breaks[l.Law.Name]
		if len(l.Breaks) != 1 || l.Breaks[0].Link.To.Path() != b[1] {
			t.Errorf("%s does not notice that %s uses %s: %v", l.Law.Name, b[0], b[1], l.Breaks)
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
