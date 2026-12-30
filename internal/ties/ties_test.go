package ties

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

// drawn makes a map up. Each line is one of:
//
//	in <unit> <files>    the files of a unit
//	test <files>         the ones that are tests
//	<from> -> <to>...    links; a name with a slash or a dot is a file
//	together <a> <b>     two files that change together
//
// A unit is written toolchain:path.
func drawn(t *testing.T, text string) *facts.Map {
	t.Helper()
	m := facts.New()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id := func(word string) facts.ID {
		if chain, name, found := strings.Cut(word, ":"); found {
			return facts.Unit(chain, name)
		}
		return facts.File(word)
	}
	file := func(word string) { check(m.AddPart(facts.Part{ID: facts.File(word), In: facts.Repository()})) }
	check(m.AddPart(facts.Part{ID: facts.Repository()}))
	commits := 0
	for line := range strings.Lines(text) {
		w := strings.Fields(line)
		switch {
		case len(w) == 0:
		case w[0] == "in":
			check(m.AddPart(facts.Part{ID: id(w[1]), In: facts.Repository()}))
			for _, f := range w[2:] {
				check(m.AddPart(facts.Part{ID: id(f), In: id(w[1])}))
			}
		case w[0] == "test":
			for _, f := range w[1:] {
				check(m.AddMeasure(facts.Measure{Part: id(f), Kind: facts.KindTest, Value: 1, Reader: "made up"}))
			}
		case w[0] == "together":
			for range 5 {
				commits++
				check(m.AddChange(facts.Change{Commit: fmt.Sprint(commits), Files: []facts.Touch{{File: id(w[1])}, {File: id(w[2])}}}))
			}
		case w[1] == "->":
			for _, to := range w[2:] {
				for _, end := range []string{w[0], to} {
					if id(end).Grain() == facts.GrainFile {
						file(end)
					} else {
						check(m.AddPart(facts.Part{ID: id(end)}))
					}
				}
				check(m.AddLink(facts.Link{From: id(w[0]), To: id(to), Kind: facts.Imports,
					Sources: []facts.Source{{Provenance: facts.Declared, Reader: "made up"}}}))
			}
		default:
			t.Fatalf("what is %q?", line)
		}
	}
	check(m.Check())
	return m
}

func ask(t *testing.T, m *facts.Map, name string) Ties {
	t.Helper()
	part, err := Find(m, name)
	if err != nil {
		t.Fatal(err)
	}
	return Of(m, nil, part)
}

// told writes the ties as short text, to compare.
func told(ties Ties) string {
	var b strings.Builder
	list := func(name string, rows []string) { fmt.Fprintf(&b, "%s: %s\n", name, strings.Join(rows, ", ")) }
	tie := func(all []Tie) (rows []string) {
		for _, t := range all {
			row := fmt.Sprintf("%s %d/%d", t.ID.Path(), t.Files, t.Tests)
			if !t.Held {
				row += " out"
			}
			rows = append(rows, row)
		}
		return rows
	}
	list("used by", tie(ties.UsedBy))
	list("uses", tie(ties.Uses))
	var rows []string
	for _, r := range ties.Reach {
		row := fmt.Sprintf("%d %s %d", r.Steps, r.ID.Path(), r.Tests)
		if r.OnlyTests {
			row += " tests only"
		}
		rows = append(rows, row)
	}
	list(fmt.Sprintf("reach with %d own tests", ties.OwnTests), rows)
	return b.String()
}

// packages is a map whose links lead to whole packages, as Go's do.
const packages = `
	in go:acme/store store/store.go store/disk.go store/store_test.go
	in go:acme/api api/api.go api/api_test.go
	in go:acme/app app/main.go
	in go:acme/fake fake/fake.go
	in go:acme/check check/check.go check/check_test.go
	in go:acme/lint lint/lint.go
	test store/store_test.go api/api_test.go check/check_test.go
	store/store.go -> go:example.net/db go-std:os
	store/disk.go -> go-std:os
	store/store_test.go -> go-std:testing go:acme/store
	api/api.go -> go:acme/store
	api/api_test.go -> go:acme/store go:acme/fake
	app/main.go -> go:acme/api
	check/check_test.go -> go:acme/store
	lint/lint.go -> go:acme/check
`

func TestTiesOfAPackage(t *testing.T) {
	m := drawn(t, packages)
	// A package that only tests with the store is reached, and the lint that
	// uses that package is not.
	want := `used by: acme/api 2/1, acme/check 1/1
uses: example.net/db 1/0 out, os 2/0 out, testing 1/1 out
reach with 1 own tests: 1 acme/api 1, 1 acme/check 1 tests only, 2 acme/app 0
`
	for _, name := range []string{"acme/store", "store", "./store/", "unit:go:acme/store"} {
		got := ask(t, m, name)
		if told(got) != want || !got.Whole.IsZero() || !got.Read {
			t.Errorf("%s:\n%s\nwant\n%s", name, told(got), want)
		}
	}
	// A file is answered for by its package, but its own links are known.
	got := ask(t, m, "store/disk.go")
	if want := strings.Replace(want, "example.net/db 1/0 out, os 2/0 out, testing 1/1 out", "os 1/0 out", 1); told(got) != want {
		t.Errorf("one file:\n%s\nwant\n%s", told(got), want)
	}
	if got.Whole != facts.Unit("go", "acme/store") {
		t.Errorf("the file is answered for by %q", got.Whole)
	}
	// Nothing uses a test.
	if got := ask(t, m, "store/store_test.go"); len(got.UsedBy)+len(got.Reach) > 0 || len(got.Uses) != 2 {
		t.Errorf("a test:\n%s", told(got))
	}
	// What the repository only uses can be asked about too.
	if got, want := told(ask(t, m, "example.net/db")), "used by: acme/store 1/0\nuses: \nreach with 0 own tests: 1 acme/store 1, 2 acme/api 1, 2 acme/check 1 tests only, 3 acme/app 0\n"; got != want {
		t.Errorf("a third-party package:\n%s\nwant\n%s", got, want)
	}
}

func TestTiesOfADirectoryAreOfAllUnderIt(t *testing.T) {
	m := drawn(t, `
		in go:acme/in/a in/a/a.go
		in go:acme/in/b in/b/b.go
		in go:acme/out out/out.go
		in/a/a.go -> go:acme/in/b
		out/out.go -> go:acme/in/a
	`)
	want := "used by: acme/out 1/0\nuses: \nreach with 0 own tests: 1 acme/out 0\n"
	if got := told(ask(t, m, "in")); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Where links lead to files, only the files they lead to are reached.
func TestTiesOfFilesWithNoWholePackage(t *testing.T) {
	m := drawn(t, `
		web/b.zorp -> web/a.zorp
		web/c.zorp -> web/b.zorp
		web/b.test.zorp -> web/b.zorp
		web/d.zorp -> web/e.zorp
		web/a.zorp -> web/c.zorp
		test web/b.test.zorp
	`)
	want := "used by: web/b.zorp 1/0\nuses: web/c.zorp 1/0\n" +
		"reach with 0 own tests: 1 web/b.zorp 0, 2 web/b.test.zorp 1 tests only, 2 web/c.zorp 0\n"
	if got := told(ask(t, m, "web/a.zorp")); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// An npm package may be a whole system, so its files stand for themselves. A
// link that names only the package may mean any file in it.
func TestTiesInsideAWidePackage(t *testing.T) {
	m := drawn(t, `
		in npm:web web/a.ts web/b.ts web/c.ts
		in npm:tool tool/t.ts
		web/b.ts -> web/a.ts
		tool/t.ts -> npm:web
	`)
	got := ask(t, m, "web/a.ts")
	want := "used by: tool/t.ts 1/0, web/b.ts 1/0\nuses: \nreach with 0 own tests: 1 tool/t.ts 0, 1 web/b.ts 0\n"
	if told(got) != want || !got.Whole.IsZero() {
		t.Errorf("got\n%s\nwant\n%s", told(got), want)
	}
	if got, want := told(ask(t, m, "web")), "used by: tool/t.ts 1/0\nuses: \nreach with 0 own tests: 1 tool/t.ts 0\n"; got != want {
		t.Errorf("the package:\n%s\nwant\n%s", got, want)
	}
}

func TestTiesSayWhatChangesTogether(t *testing.T) {
	m := drawn(t, packages+`
		together store/disk.go api/api.go
		together store/disk.go store/store_test.go
		together lint/lint.go store/store.go
		together check/check.go app/main.go
	`)
	var got []string
	for _, c := range ask(t, m, "store").Changes {
		got = append(got, fmt.Sprintf("%s %s %v", c.A.Path(), c.B.Path(), c.Linked))
	}
	// The part's own file comes first, and the pair no link explains leads.
	if want := []string{"store/store.go lint/lint.go false", "store/disk.go api/api.go true"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := ask(t, m, "store/disk.go").Changes; len(got) != 2 {
		t.Errorf("one file changes with %v", got)
	}
}

func TestTiesSayWhenNoReaderKnowsTheCode(t *testing.T) {
	if !ask(t, drawn(t, "a.zorp -> b.zorp"), "a.zorp").Read {
		t.Error("a file with a link is one a reader knows")
	}
	plain := facts.New()
	for _, p := range []facts.Part{{ID: facts.Repository()}, {ID: facts.File("notes/a.txt"), In: facts.Repository()}} {
		if err := plain.AddPart(p); err != nil {
			t.Fatal(err)
		}
	}
	if ask(t, plain, "notes").Read {
		t.Error("nobody read notes/a.txt")
	}
}

func TestFindSaysWhatWasMeant(t *testing.T) {
	m := drawn(t, packages+`
		in npm:web both/web.zorp
		in go:acme/both both/both.go
		api/api.go -> go-std:store
	`)
	for _, c := range []struct {
		name    string
		several bool
		near    string
	}{
		{"both", true, "unit:go:acme/both unit:npm:web"},
		{"disk.go", false, "file:store/disk.go"},
		{"no/such", false, ""},
	} {
		_, err := Find(m, c.name)
		var missing NotFound
		if !errors.As(err, &missing) {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		var near []string
		for _, id := range missing.Near {
			near = append(near, id.String())
		}
		if missing.Several != c.several || strings.Join(near, " ") != c.near {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// The repository's own store comes before the standard library's.
	if part, err := Find(m, "store"); err != nil || part.ID != facts.Unit("go", "acme/store") {
		t.Errorf("store is %s: %v", part.ID, err)
	}
}
