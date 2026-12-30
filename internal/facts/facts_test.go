package facts

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"
)

func must(t *testing.T, errs ...error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func encode(t *testing.T, m *Map) string {
	t.Helper()
	text, err := m.Encode()
	must(t, err)
	return string(text)
}

// whole is a map with a part of every size and a fact of every kind, added
// in the order given.
func whole(t *testing.T, backwards bool) *Map {
	t.Helper()
	m := New()
	store, app := Unit("go", "example.com/acme/store"), Unit("go", "example.com/acme/app")
	file, open := File("store/store.go"), SymbolIn("store/store.go", "Open")
	adds := []func() error{
		func() error { return m.AddPart(Part{ID: Repository()}) },
		func() error { return m.AddPart(Part{ID: store, In: Repository()}) },
		func() error { return m.AddPart(Part{ID: app, In: Repository()}) },
		func() error { return m.AddPart(Part{ID: Unit("go", "example.com/lib")}) },
		func() error { return m.AddPart(Part{ID: file, In: Repository()}) },
		func() error { return m.AddPart(Part{ID: file, In: store}) },
		func() error { return m.AddPart(Part{ID: File("app/main.go"), In: app}) },
		func() error { return m.AddPart(Part{ID: open, In: file}) },
		func() error { return m.AddLink(Link{app, store, Imports, []Source{{Declared, "go"}}}) },
		func() error { return m.AddLink(Link{app, store, Imports, []Source{{Resolved, "traces"}}}) },
		func() error {
			return m.AddLink(Link{store, Unit("go", "example.com/lib"), Imports, []Source{{Declared, "go"}}})
		},
		func() error {
			return m.AddLink(Link{file, File("app/main.go"), ChangesWith, []Source{{Resolved, "history"}}})
		},
		func() error {
			return m.AddLink(Link{File("app/main.go"), file, ChangesWith, []Source{{Resolved, "history"}}})
		},
		func() error { return m.AddMeasure(Measure{file, "lines", 40, "syntax"}) },
		func() error { return m.AddMeasure(Measure{Repository(), "changes", 12, "history"}) },
		func() error { return m.AddFinding(Finding{file, "vet", "shadow", 1, "findings"}) },
		func() error { return m.AddFinding(Finding{file, "vet", "shadow", 2, "findings"}) },
		func() error { return m.AddCoverage(Coverage{file, LinesOf(1, 2, 3), LinesOf(7, 8), "coverage"}) },
		func() error { return m.AddCoverage(Coverage{file, LinesOf(7), LinesOf(3, 9), "coverage"}) },
		func() error { return m.AddOwner(Owner{store, "team-store", "owners"}) },
		func() error { return m.AddOwner(Owner{store, "team-data", "owners"}) },
		func() error {
			return m.AddChange(Change{"c1", "user@example.com", 1, []Touch{{File: file, From: File("old.go")}, {File: File("app/main.go")}}})
		},
		func() error {
			return m.AddChange(Change{"c1", "user@example.com", 1, []Touch{{File: File("app/main.go")}, {File: file, From: File("old.go")}}})
		},
		func() error { return m.AddChange(Change{"c2", "", 2, []Touch{{File: file}}}) },
	}
	if backwards {
		slices.Reverse(adds)
	}
	for _, add := range adds {
		must(t, add())
	}
	must(t, m.Check())
	return m
}

func TestTheMapHoldsEveryKindOfFact(t *testing.T) {
	m := whole(t, false)
	grains := map[Grain]int{}
	for _, p := range m.Parts() {
		grains[p.ID.Grain()]++
	}
	if grains[GrainRepository] != 1 || grains[GrainUnit] != 3 || grains[GrainFile] != 2 || grains[GrainSymbol] != 1 {
		t.Errorf("grains = %v", grains)
	}
	if p, _ := m.Part(File("store/store.go")); p.In != Unit("go", "example.com/acme/store") {
		t.Errorf("the file belongs to %s, want its unit", p.In)
	}
	links := m.Links()
	if len(links) != 3 {
		t.Fatalf("links = %v, want 3: a mutual link is one from either end", links)
	}
	for _, l := range links {
		if l.To == Unit("go", "example.com/acme/store") && !slices.Equal(l.Sources, []Source{{Declared, "go"}, {Resolved, "traces"}}) {
			t.Errorf("sources = %v, want both readers", l.Sources)
		}
	}
	if f := m.Findings(); len(f) != 1 || f[0].Count != 3 {
		t.Errorf("findings = %v, want one counted 3 times", f)
	}
	if c := m.Coverage(); len(c) != 1 || c[0].Ran.String() != "1-3,7" || c[0].Missed.String() != "8-9" {
		t.Errorf("coverage = %v", c)
	}
	if len(m.Owners()) != 2 || len(m.Measures()) != 2 {
		t.Errorf("owners %v, measures %v", m.Owners(), m.Measures())
	}
	if c := m.Changes(); len(c) != 2 || len(c[0].Files) != 2 || c[0].Files[1].From != File("old.go") {
		t.Errorf("changes = %v, want c1 with two files and c2", c)
	}
}

func TestEqualMapsAreEqualBytes(t *testing.T) {
	text := encode(t, whole(t, false))
	if other := encode(t, whole(t, true)); other != text {
		t.Errorf("the order facts were added in shows:\n%s\n%s", text, other)
	}
	back, err := Decode([]byte(text))
	must(t, err)
	if encode(t, back) != text {
		t.Error("a map does not read back as it was written")
	}
	if _, err := Decode(bytes.Replace([]byte(text), []byte(`"format":`), []byte(`"format":9`), 1)); err == nil {
		t.Error("a map of another format was read")
	}
}

func TestEveryNameReadsBack(t *testing.T) {
	seen := map[string]ID{}
	for _, id := range []ID{
		Repository(), Unit("go", "example.com/acme/store"), Unit("terraform", "deploy/a:b"),
		File("a.go"), File("a b/ü.go"), File("a:b.go"), File("100%.go"), File("a%3Ab.go"), File("tab\there"),
		File("bad\xffbyte"), File("bad\xfebyte"), File("bad\ufffdbyte"),
		Symbol("scip-go gomod example.com/acme v1 store/Open()."), SymbolIn("a.go", "Open"), SymbolIn("a:b", "c"), SymbolIn("a", "b:c"),
	} {
		text := id.String()
		if other, taken := seen[text]; taken {
			t.Errorf("%#v and %#v share the name %q", other, id, text)
		}
		seen[text] = id
		if back, err := ParseID(text); err != nil || back != id {
			t.Errorf("%q reads back as %#v, %v", text, back, err)
		}
	}
	for _, text := range []string{"", "file", "file:", "file:/etc", "file:../a", "file:a//b", "file:a%zz", "file:a%41", "unit:go", "unit::a", "line:4", "repository:x"} {
		if id, err := ParseID(text); err == nil {
			t.Errorf("%q was read as %#v", text, id)
		}
	}
}

func TestWhatIsNoFactIsRefused(t *testing.T) {
	file := File("a.go")
	src := []Source{{Declared, "go"}}
	for what, err := range map[string]error{
		"a file in nothing":        New().AddPart(Part{ID: file}),
		"a file in a symbol":       New().AddPart(Part{ID: file, In: Symbol("x")}),
		"a part with no name":      New().AddPart(Part{}),
		"a link of no known kind":  New().AddLink(Link{file, file, "likes", src}),
		"a link with no source":    New().AddLink(Link{file, file, Calls, nil}),
		"a link from a guess":      New().AddLink(Link{file, file, Calls, []Source{{"guessed", "go"}}}),
		"a link with no reader":    New().AddLink(Link{file, file, Calls, []Source{{Declared, ""}}}),
		"a measure of nothing":     New().AddMeasure(Measure{file, "lines", math.NaN(), "syntax"}),
		"a measure with no reader": New().AddMeasure(Measure{file, "lines", 1, ""}),
		"a finding with no rule":   New().AddFinding(Finding{file, "vet", "", 1, "findings"}),
		"a finding found 0 times":  New().AddFinding(Finding{file, "vet", "shadow", 0, "findings"}),
		"coverage of a unit":       New().AddCoverage(Coverage{Unit("go", "x"), nil, nil, "coverage"}),
		"an owner of a symbol":     New().AddOwner(Owner{Symbol("x"), "team-a", "owners"}),
		"a change of no commit":    New().AddChange(Change{"", "", 1, []Touch{{File: file}}}),
		"a change of no file":      New().AddChange(Change{"c", "", 1, nil}),
		"a change of a unit":       New().AddChange(Change{"c", "", 1, []Touch{{File: Unit("go", "a")}}}),
		"a change of a file twice": New().AddChange(Change{"c", "", 1, []Touch{{File: file}, {File: file, From: File("b")}}}),
	} {
		if err == nil {
			t.Errorf("%s was taken", what)
		}
	}

	m := New()
	must(t, m.AddPart(Part{file, Unit("go", "a")}), m.AddMeasure(Measure{file, "lines", 1, "syntax"}))
	if m.AddPart(Part{file, Unit("go", "b")}) == nil {
		t.Error("a file was put in two units")
	}
	if m.AddMeasure(Measure{file, "lines", 2, "syntax"}) == nil {
		t.Error("a measure took two values")
	}
	must(t, m.AddChange(Change{"c", "", 1, []Touch{{File: file}}}))
	if m.AddChange(Change{"c", "", 2, []Touch{{File: file}}}) == nil {
		t.Error("one commit was made at two times")
	}
	if err := m.Check(); err == nil || !strings.Contains(err.Error(), "unit:go:a") {
		t.Errorf("a map that lacks a unit it names passes its check: %v", err)
	}
}

func TestFactsFollowARenamedFile(t *testing.T) {
	next := func(path string) (string, bool) {
		if path == "store/store.go" {
			return "data/db.go", true
		}
		return path, true
	}
	m := whole(t, false)
	carried, err := m.Follow(next)
	must(t, err)
	moved := carried.Kept
	must(t, moved.Check())
	// Only the file's own path differs. The mutual link's two ends are put
	// in order again, so the comparison sorts nothing: it renames back.
	back, err := moved.Follow(func(path string) (string, bool) {
		if path == "data/db.go" {
			return "store/store.go", true
		}
		return path, true
	})
	must(t, err)
	if encode(t, back.Kept) != encode(t, m) {
		t.Errorf("a rename there and back changed the facts:\n%s\n%s", encode(t, m), encode(t, back.Kept))
	}
	if text := encode(t, moved); strings.Contains(text, "store.go") {
		t.Errorf("a fact kept the old path:\n%s", text)
	}
	if _, held := moved.Part(SymbolIn("data/db.go", "Open")); !held {
		t.Error("a symbol did not follow its file")
	}
	if now, held := carried.Now(File("store/store.go")); !held || now != File("data/db.go") {
		t.Errorf("the renamed file is now %v, %v", now, held)
	}
	if len(carried.Lost.Parts())+len(carried.Lost.Links()) != 0 {
		t.Errorf("a rename lost facts:\n%s", encode(t, carried.Lost))
	}
}

func TestAFileThatIsGoneTakesItsFacts(t *testing.T) {
	m := whole(t, false)
	must(t, m.AddPart(Part{Symbol("store.Close"), File("store/store.go")}),
		m.AddMeasure(Measure{Symbol("store.Close"), "lines", 3, "syntax"}))
	carried, err := m.Follow(func(path string) (string, bool) { return path, path != "store/store.go" })
	must(t, err)
	left := carried.Kept
	must(t, left.Check())
	if len(left.Findings())+len(left.Coverage()) != 0 || len(left.Links()) != 2 || len(left.Measures()) != 1 {
		t.Errorf("facts of a file that is gone are left:\n%s", encode(t, left))
	}
	if c := left.Changes(); len(c) != 1 || c[0].Commit != "c1" || len(c[0].Files) != 1 || c[0].Files[0].File != File("app/main.go") {
		t.Errorf("changes = %v, want c1 with the file that is left", c)
	}
	if len(left.Owners()) != 2 {
		t.Error("the unit lost its owners")
	}
	// Each fact is on one side or the other, under the name it had.
	lost := carried.Lost
	for what, n := range map[string][3]int{
		"parts":    {len(m.Parts()), len(left.Parts()), len(lost.Parts())},
		"links":    {len(m.Links()), len(left.Links()), len(lost.Links())},
		"measures": {len(m.Measures()), len(left.Measures()), len(lost.Measures())},
		"findings": {len(m.Findings()), len(left.Findings()), len(lost.Findings())},
		"coverage": {len(m.Coverage()), len(left.Coverage()), len(lost.Coverage())},
		"owners":   {len(m.Owners()), len(left.Owners()), len(lost.Owners())},
	} {
		if n[0] != n[1]+n[2] {
			t.Errorf("of %d %s, %d are left and %d are gone", n[0], what, n[1], n[2])
		}
	}
	if _, held := carried.Now(File("store/store.go")); held {
		t.Error("the file that is gone still has a name")
	}
	if _, err := m.Follow(func(string) (string, bool) { return "one.go", true }); err == nil {
		t.Error("two files took one name")
	}
}

func TestLinesReadBack(t *testing.T) {
	for _, l := range []Lines{{}, LinesOf(4), LinesOf(3, 1, 2, 2, 9)} {
		var back Lines
		must(t, back.UnmarshalText([]byte(l.String())))
		if !slices.Equal(back, l) {
			t.Errorf("%v reads back as %v", l, back)
		}
	}
	for _, text := range []string{"0", "3-1", "a", "1,,2", "-1"} {
		var l Lines
		if l.UnmarshalText([]byte(text)) == nil {
			t.Errorf("%q was read as %v", text, l)
		}
	}
}
