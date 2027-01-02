package numbers

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/laws"
)

// world is a map under construction.
type world struct {
	*facts.Map
	t *testing.T
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{facts.New(), t}
	w.must(w.AddPart(facts.Part{ID: facts.Repository()}))
	return w
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// file puts a file in a unit, or in the repository where unit is zero.
func (w *world) file(path string, unit facts.ID) facts.ID {
	w.t.Helper()
	in := facts.Repository()
	if !unit.IsZero() {
		w.must(w.AddPart(facts.Part{ID: unit, In: in}))
		in = unit
	}
	w.must(w.AddPart(facts.Part{ID: facts.File(path), In: in}))
	return facts.File(path)
}

func (w *world) link(from, to facts.ID) {
	w.t.Helper()
	if _, held := w.Part(to); !held {
		w.must(w.AddPart(facts.Part{ID: to}))
	}
	w.must(w.AddLink(facts.Link{From: from, To: to, Kind: facts.Imports,
		Sources: []facts.Source{{Provenance: facts.Declared, Reader: "test"}}}))
}

func (w *world) change(files ...facts.ID) {
	w.t.Helper()
	n := len(w.Changes()) + 1
	c := facts.Change{Commit: fmt.Sprintf("c%03d", n), When: int64(n)}
	for _, f := range files {
		c.Files = append(c.Files, facts.Touch{File: f})
	}
	w.must(w.AddChange(c))
}

func (w *world) numbers(text string) Numbers {
	w.t.Helper()
	w.must(w.Check())
	var file *laws.File
	if text != "" {
		var err error
		file, err = laws.Parse([]byte(text))
		w.must(err)
	}
	n, err := Of(w.Map, file)
	w.must(err)
	return n
}

func says(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("it does not say %q:\n%s", want, text)
		}
	}
}

func law(name, rule string) string {
	return "- name: " + name + "\n  says: It is so.\n  from: {decision: ADR-1}\n  fix: Mend it.\n  " + rule + "\n"
}

// far is a package the repository does not hold.
var far = facts.Unit("go", "example.com/far")

// A law judges a package, a module, or a Terraform root, and no smaller part.
func TestALawNamesThePartsThatBreakItAtItsGrain(t *testing.T) {
	w := newWorld(t)
	store := facts.Unit("go", "example.com/acme/store")
	for _, f := range []string{"store/a.go", "store/b.go"} {
		w.link(w.file(f, store), far)
	}
	w.link(w.file("web/page.ts", facts.Unit("npm", "@acme/web")), far)
	w.link(w.file("network/main.tf", facts.Unit(facts.TerraformRoot, "github/acme/infra/network")), far)
	w.link(w.file("modules/tags/main.tf", facts.Unit(facts.TerraformModule, "./modules/tags")), far)
	n := w.numbers("parts:\n  all: ./...\n  far: example.com/far\n  none: example.com/none\nlaws:\n" +
		law("alone", "part: all\n  never-uses: far\n  ceiling: 4") + law("kept", "part: all\n  never-uses: none"))
	want := []Part{
		{"example.com/acme/store", Package, 2},
		{"./modules/tags", Module, 1},
		{"github/acme/infra/network", Root, 1},
		{"web/", Module, 1},
	}
	if l := n.Laws[0]; !reflect.DeepEqual(l.Parts, want) || l.Stand != Broken || l.Breaks != 5 || !l.Over {
		t.Errorf("the law stands as %+v, want the parts %v", l, want)
	}
	if l := n.Laws[1]; l.Stand != Holds || l.Breaks != 0 || l.Over || l.Parts != nil {
		t.Errorf("the kept law stands as %+v", l)
	}
	if *n.OldBreaks.Value != 5 {
		t.Errorf("old breaks = %v, want 5", *n.OldBreaks.Value)
	}
}

// One link may break two laws. The cut counts the link once, and both breaks.
func TestTheCutOfOldBreaksIsTheFewestLinksBetweenTwoParts(t *testing.T) {
	w := newWorld(t)
	app, web := facts.Unit("go", "example.com/acme/app"), facts.Unit("go", "example.com/acme/web")
	for _, f := range []string{"app/a.go", "app/b.go"} {
		w.link(w.file(f, app), far)
	}
	w.link(w.file("web/web.go", web), far)
	n := w.numbers("parts:\n  app: ./app\n  web: ./web\n  all: ./...\n  far: example.com/far\nlaws:\n" +
		law("all-apart", "part: all\n  never-uses: far") + law("web-apart", "part: web\n  never-uses: far"))
	if *n.OldBreaks.Value != 4 {
		t.Errorf("old breaks = %v, want 4", *n.OldBreaks.Value)
	}
	says(t, n.OldBreaks.Evidence, "4 breaks, of 2 of 2 laws.", "- `all-apart`: 3 breaks, 2 of them in `example.com/acme/app`")
	says(t, n.OldBreaks.Cut, "Cut 1 link: `example.com/acme/web` uses `example.com/far`. That ends 2 breaks of `all-apart`, `web-apart`.")
}

// A law that cannot be judged says nothing, so no break of it is not 0.
func TestWhatNoLawCouldJudgeIsNotKnown(t *testing.T) {
	w := newWorld(t)
	w.link(w.file("web/web.go", facts.Unit("go", "example.com/acme/web")), far)
	parts := "parts:\n  web: ./web\n  gone: ./gone\n  far: example.com/far\nlaws:\n"
	blind := law("blind", "part: gone\n  never-uses: far")
	n := w.numbers(parts + blind)
	if n.OldBreaks.Value != nil || n.Laws[0].Stand != Unjudged {
		t.Errorf("old breaks = %+v, and the law %+v", n.OldBreaks, n.Laws[0])
	}
	n = w.numbers(parts + blind + law("web-apart", "part: web\n  never-uses: far"))
	if n.OldBreaks.Value == nil || *n.OldBreaks.Value != 1 {
		t.Errorf("old breaks = %+v, want 1", n.OldBreaks)
	}
	says(t, n.OldBreaks.Evidence, "Not judged in full, so there may be more: `blind`.")
	if n = w.numbers(""); n.OldBreaks.Value != nil || n.Laws != nil {
		t.Errorf("with no law file, old breaks = %+v", n.OldBreaks)
	}
}

// With no history, neither number read from it is known.
func TestWithNoChangeTheHistoryNumbersAreNotKnown(t *testing.T) {
	w := newWorld(t)
	w.file("a.txt", facts.ID{})
	n := w.numbers("")
	for name, one := range map[string]Number{"change spread": n.Spread, "hidden ties": n.HiddenTies} {
		if one.Value != nil || one.Cut != "" || !strings.HasPrefix(one.Evidence, "Not known") {
			t.Errorf("%s = %+v", name, one)
		}
	}
}

// A cycle up to 16 parts has a cut that is proven the cheapest. A bigger one
// does not, and the words say so.
func TestTheWordsClaimNoMoreThanIsProven(t *testing.T) {
	ring := func(size int) string {
		w := newWorld(t)
		var files, units []facts.ID
		for i := range size {
			units = append(units, facts.Unit("go", fmt.Sprintf("example.com/acme/p%02d", i)))
			files = append(files, w.file(fmt.Sprintf("p%02d/p.go", i), units[i]))
		}
		for i, f := range files {
			w.link(f, units[(i+1)%size])
		}
		w.change(files...)
		return w.numbers("").Spread.Cut
	}
	says(t, ring(3), "Cut 1 link, and no module uses itself through others (1 cycle now).", "No cut with fewer links does that.", "How far it lowers the spread is not proven.")
	says(t, ring(17), "This cut is good, and not proven the smallest.")

	w := newWorld(t)
	w.change(w.file("a/a.txt", facts.ID{}))
	n := w.numbers("")
	if *n.Spread.Value != 1 || *n.HiddenTies.Value != 0 {
		t.Errorf("spread = %v and ties = %v, want 1 and 0", *n.Spread.Value, *n.HiddenTies.Value)
	}
	says(t, n.Spread.Cut, "Nothing to cut")
	says(t, n.HiddenTies.Cut, "Nothing to cut")
}

func TestFindingsAreCountedByKind(t *testing.T) {
	w := newWorld(t)
	a, b := w.file("a.js", facts.ID{}), w.file("b.js", facts.ID{})
	find := func(part facts.ID, checker, rule string, times int) {
		w.must(w.AddFinding(facts.Finding{Part: part, Checker: checker, Rule: rule, Count: times, Reader: "test"}))
	}
	ran := func(checker string) {
		w.must(w.AddMeasure(facts.Measure{Part: facts.Repository(), Kind: facts.KindRan + checker, Value: 1, Reader: "test"}))
	}
	// What a reader of Caliper's own could not read is no checker's.
	find(a, "terraform", "unread", 1)
	if f := w.numbers("").Found; f.Known {
		t.Errorf("no checker ran, and found = %+v", f)
	}
	ran("scan")
	if f := w.numbers("").Found; !f.Known || f.Total != 0 || len(f.Kinds) != 0 {
		t.Errorf("one checker ran and found nothing, and found = %+v", f)
	}
	ran("lint")
	find(a, "lint", "unused", 2)
	find(b, "lint", "unused", 3)
	find(b, "lint", "shadow", 1)
	find(b, "scan", "key", 4)
	want := Found{Known: true, Ran: []string{"lint", "scan"}, Total: 10, Kinds: []Kind{{"lint", "shadow", 1}, {"lint", "unused", 5}, {"scan", "key", 4}}}
	if got, text := want.Text(), "lint unused: 5, scan key: 4, lint shadow: 1"; got != text {
		t.Errorf("the kinds read %q, want %q", got, text)
	}
	if got := (Found{Known: true, Kinds: make([]Kind, shown+2)}).Text(); !strings.HasSuffix(got, ", and 2 more kinds") {
		t.Errorf("many kinds read %q", got)
	}
	if f := w.numbers("").Found; !reflect.DeepEqual(f, want) {
		t.Errorf("found = %+v, want %+v", f, want)
	}
}

// What a law holds of a checker is a finding, and no break of the structure.
// So a push with no findings file never reads as breaks that were mended.
func TestALawOnFindingsIsNoStructure(t *testing.T) {
	w := newWorld(t)
	w.file("src/a.js", facts.ID{})
	const text = `
laws:
  - name: nothing-new
    says: A change adds nothing our scanner flags.
    from: { decision: "SEC-1, scan" }
    nothing-new-from: scan
    fix: Mend it.
    ceiling: 3
`
	n := w.numbers(text)
	if l := n.Laws[0]; l.Stand != Unjudged || n.OldBreaks.Value != nil {
		t.Errorf("no scan ran, and the law is %+v with old breaks %v", l, n.OldBreaks.Value)
	}
	w.must(w.AddMeasure(facts.Measure{Part: facts.Repository(), Kind: facts.KindRan + "scan", Value: 1, Reader: "test"}))
	w.must(w.AddFinding(facts.Finding{Part: facts.File("src/a.js"), Checker: "scan", Rule: "key", Count: 2, Reader: "test"}))
	w.must(w.AddFinding(facts.Finding{Part: facts.Repository(), Checker: "scan", Rule: "key", Count: 1, Reader: "test"}))
	n = w.numbers(text)
	l := n.Laws[0]
	want := []Part{{"src/", Module, 2}, {"the repository", Whole, 1}}
	if l.Stand != Broken || l.Breaks != 3 || l.Over || !reflect.DeepEqual(l.Parts, want) || n.OldBreaks.Value != nil || n.Found.Total != 3 {
		t.Errorf("the law is %+v with old breaks %v and found %+v", l, n.OldBreaks.Value, n.Found)
	}
}

func TestALongNameIsCut(t *testing.T) {
	if got := name(strings.Repeat("é", 500) + "`"); len([]rune(got)) > nameLimit+2 || strings.Count(got, "`") != 2 {
		t.Errorf("a long name reads %q", got)
	}
}
