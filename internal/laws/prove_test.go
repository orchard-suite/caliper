package laws

import (
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

func TestALawThatGuardsNothingCannotFail(t *testing.T) {
	uses := []string{"web/web.go > acme/store", "mail/mail.go > acme/store", "store/store.go > github.com/lib/pq"}
	const names = `web: ./web/..., mail: ./mail, store: ./store, driver: github.com/lib/pq, pad: example.com/left-pad, ` +
		`std: "unit:go-std:...", kit: ./ui/kit, page: ./ui/page, one: ./store/more.go, test: ./store/store_test.go, all: ./..., gone: ./gone`
	for _, c := range []struct {
		name, rule string
		tried      int
		can        bool
	}{
		{"each name of the part is tried", "part: [web, mail], uses-only: store", 2, true},
		{"each name on both sides is tried", "part: [web, mail], never-uses: [store, driver, std]", 4, true},
		{"a package nobody uses yet", "part: web, never-uses: pad", 1, true},
		{"one user", "part: driver, used-only-by: store", 1, true},
		{"files used by name", "part: kit, used-only-by: page", 1, true},
		{"each layer into the one above", "layers: [web, mail, store]", 2, true},
		{"a package under every layer", "layers: [web, store, driver]", 1, true},
		{"cycles between packages", "no-cycles: all", 2, true},
		{"cycles between folders of one package", "no-cycles: [kit, page]", 2, true},

		{"everyone may use it", "part: driver, used-only-by: all", 1, false},
		{"what is kept out is the part itself", "part: web, never-uses: all", 0, false},
		{"a package here uses nothing", "part: driver, uses-only: std", 0, false},
		{"only a test is held to it", "part: test, uses-only: std", 0, false},
		{"nothing sits above a package", "layers: [web, driver]", 0, false},
		{"one module makes no cycle", "no-cycles: store", 0, false},
		{"no link says one file of a package is used", "part: web, never-uses: one", 1, false},
		{"no code is there", "part: gone, uses-only: store", 0, false},
	} {
		m := world(t, uses...)
		links := len(m.Links())
		f, err := Parse([]byte("parts: {" + names + "}\nlaws:\n- {name: a-law, says: A., from: {decision: B}, fix: C., " + c.rule + "}\n"))
		if err != nil {
			t.Fatal(err)
		}
		proofs, err := f.Prove(m)
		if err != nil {
			t.Fatal(err)
		}
		if p := proofs[0]; len(p.Tried) != c.tried || p.CanFail() != c.can {
			t.Errorf("%s (%s): can fail %v after %d links, want %v after %d; missed %v", c.name, c.rule, p.CanFail(), len(p.Tried), c.can, c.tried, p.Missed)
		}
		if _, held := m.Part(stranger); held || len(m.Links()) != links {
			t.Fatalf("%s: what was on paper is on the map", c.name)
		}
	}
}

// One law's links on paper never stand in for another's.
func TestLawsAreProvenApart(t *testing.T) {
	m := world(t)
	f, err := Parse([]byte(`
parts: {web: ./web, store: ./store, all: ./...}
laws:
- {name: down, says: A., from: {decision: B}, fix: C., layers: [web, store]}
- {name: loose, says: A., from: {decision: B}, fix: C., part: store, used-only-by: all}
- {name: round, says: A., from: {decision: B}, fix: C., no-cycles: all}
`))
	if err != nil {
		t.Fatal(err)
	}
	proofs, err := f.Prove(m)
	if err != nil {
		t.Fatal(err)
	}
	for i, can := range []bool{true, false, true} {
		if p := proofs[i]; p.Law != f.Laws[i].Name || p.CanFail() != can {
			t.Errorf("%s can fail: %v, want %v", p.Law, p.CanFail(), can)
		}
	}
	// A law that stops noticing is caught, whatever the reason.
	blind := Proof{Tried: proofs[0].Tried}
	blind.settle(Result{Breaks: []Break{{Law: "down", Link: facts.Link{}}}})
	if blind.CanFail() || len(blind.Missed) != 1 {
		t.Errorf("a law that notices another link passes for one that can fail: %+v", blind)
	}
}

// A law about a checker notices a finding, whether or not any is known.
func TestALawOfFindingsCanFail(t *testing.T) {
	f, err := Parse([]byte("laws:\n- {name: held, says: A., from: {decision: B}, fix: C., nothing-new-from: [lint, scan]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	m := world(t)
	proofs, err := f.Prove(m)
	if err != nil {
		t.Fatal(err)
	}
	if p := proofs[0]; len(p.Tried) != 2 || !p.CanFail() || len(m.Findings()) != 0 {
		t.Errorf("the law reads as one that cannot fail: %+v", p)
	}
	if r := f.Judge(m)[0]; !r.Blind() || len(r.Breaks) != 0 {
		t.Errorf("with no word from a checker the law reads as kept: %+v", r)
	}
}
