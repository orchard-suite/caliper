package grade

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// set is a file of cases, with what each test changes of it.
func set(kind, cases string) string {
	return "name: one\nkind: " + kind + "\ncases:\n" + cases
}

const flawed = `
  - name: pages
    language: go
    repository: app
    fix: abc123
    scope: [web]
    flaws:
      - name: query
        cwe: [CWE-89]
        at: ["web/page.go:2-3"]
      - name: path
        cwe: [CWE-22, CWE-23]
        at: ["web/page.go:5"]
    safe:
      - says: It is bound.
        cwe: [CWE-89]
        at: ["web/page.go:7-8"]
`

func parsed(t *testing.T, text string) *Set {
	t.Helper()
	s, err := Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAFileOfCasesIsRefusedWholeAndSaysWhatIsWrong(t *testing.T) {
	for _, each := range []struct{ name, text, want string }{
		{"nothing", "", "holds no cases"},
		{"a kind nobody knows", set("mine", flawed), `kind is "mine"`},
		{"hidden public answers", "hidden: true\n" + set("public", flawed), "only an organization's own answers can be hidden"},
		{"a key nobody knows", set("own", strings.Replace(flawed, "scope:", "scopes:", 1)), "scopes is no key here"},
		{"no scope", set("own", strings.Replace(flawed, "scope: [web]", "scope: []", 1)), "pages: it has no scope"},
		{"no fix", set("own", strings.Replace(flawed, "fix: abc123", "fix: ''", 1)), "pages: it names no fix"},
		{"two of one name", set("own", flawed+flawed), "pages: another case has its name"},
		{"a flaw with no weakness", set("own", strings.Replace(flawed, "cwe: [CWE-89]", "cwe: []", 1)), "each flaw needs a name and its cwe"},
		{"a place with no line", set("own", strings.Replace(flawed, "page.go:5", "page.go", 1)), `"web/page.go" is no place`},
		{"lines the wrong way round", set("own", strings.Replace(flawed, "2-3", "3-2", 1)), `"web/page.go:3-2" is no place`},
		{"a way out of the code", set("own", strings.Replace(flawed, "[web]", "[../web]", 1)), `"../web" is no path`},
		{"flaws where nothing is wrong", set("own", flawed+"    clean: true\n"), "its answer is one of three things"},
		{"flaws at the fix", set("own", flawed+"    state: fixed\n"), "so its flaws are gone"},
		{"a fix of a folder", set("own", strings.Replace(flawed, "repository:", "folder:", 1)), "a folder has no history"},
	} {
		if _, err := Parse([]byte(each.text)); err == nil || !strings.Contains(err.Error(), each.want) {
			t.Errorf("%s: %v, want %q", each.name, err, each.want)
		}
	}
}

func lines(n int) string { return strings.Repeat("code\n", n) }

func TestAnAnswerThatIsNotInTheCodeIsRefused(t *testing.T) {
	c := parsed(t, set("own", flawed)).Cases[0]
	for name, files := range map[string]map[string]string{
		"has no file web/page.go": {"web/other.go": lines(9)},
		"has 7 lines":             {"web/page.go": lines(7)},
	} {
		if _, err := c.Answers(files); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%v, want %q", err, name)
		}
	}
	c.Scope = []string{"api"}
	if _, err := c.Answers(map[string]string{"web/page.go": lines(9)}); err == nil || !strings.Contains(err.Error(), "outside the scope") {
		t.Errorf("an answer outside the scope: %v", err)
	}
}

func on(first, last int, weaknesses ...int) Finding {
	return Finding{weaknesses, []Place{{"web/page.go", first, last}}}
}

func TestAFindingCountsByItsPlaceAndItsWeakness(t *testing.T) {
	c := parsed(t, set("own", flawed)).Cases[0]
	a, err := c.Answers(map[string]string{"web/page.go": lines(9)})
	if err != nil {
		t.Fatal(err)
	}
	through := Finding{[]int{89}, []Place{{"db/run.go", 40, 40}, {"web/page.go", 3, 3}}}
	for _, each := range []struct {
		name  string
		found []Finding
		want  string // found, near, wrong, and not judged
	}{
		{"nothing", nil, "[false false] [false false] [false] 0"},
		{"both, one by another of its names", []Finding{on(3, 3, 89), on(4, 6, 23)}, "[true true] [false false] [false] 0"},
		{"a path that passes through it", []Finding{through}, "[true false] [false false] [false] 0"},
		{"the right lines by another name", []Finding{on(2, 2, 79)}, "[false false] [true false] [false] 0"},
		{"the right lines by both", []Finding{on(2, 2, 79), on(2, 2, 89)}, "[true false] [false false] [false] 0"},
		{"a place that is right", []Finding{on(8, 8, 89)}, "[false false] [false false] [true] 0"},
		{"something else there", []Finding{on(8, 8, 79)}, "[false false] [false false] [false] 1"},
		{"something nobody listed", []Finding{on(9, 9, 89)}, "[false false] [false false] [false] 1"},
		{"something other than security", []Finding{on(3, 3)}, "[false false] [false false] [false] 0"},
		{"somewhere nobody asked about", []Finding{{[]int{89}, []Place{{"db/run.go", 1, 1}}}}, "[false false] [false false] [false] 0"},
	} {
		v := c.Judge(a, each.found)
		if got := fmt.Sprint(v.Found, v.Near, v.Wrong, v.Unjudged); got != each.want {
			t.Errorf("%s: %s, want %s", each.name, got, each.want)
		}
	}
}

func TestAnyFindingIsWrongWhereNothingIs(t *testing.T) {
	c := parsed(t, set("made-up", "  - {name: notes, language: go, folder: notes, scope: [web], clean: true}")).Cases[0]
	a, err := c.Answers(nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := c.Judge(a, []Finding{on(1, 1, 79), on(5, 5, 89)}); fmt.Sprint(v.Wrong, v.Unjudged) != "[true] 0" {
		t.Errorf("%+v", v)
	}
	if v := c.Judge(a, nil); v.Wrong[0] {
		t.Errorf("%+v", v)
	}
}

func TestTwoCheckersTogetherAreScoredOnWhatBothRead(t *testing.T) {
	s := parsed(t, set("own", flawed+strings.Replace(flawed, "pages", "more", 1)))
	hidden := parsed(t, "hidden: true\n"+strings.Replace(set("own", flawed), "one", "two", 1))
	graded := func(s *Set, c Case, scanner, reviewer Reading) Graded {
		a, err := c.Answers(map[string]string{"web/page.go": lines(9)})
		if err != nil {
			t.Fatal(err)
		}
		return Graded{s, c, a, map[string]Reading{"scanner": scanner, "reviewer": reviewer}}
	}
	first, second := Reading{Findings: []Finding{on(3, 3, 89)}}, Reading{Findings: []Finding{on(5, 5, 22), on(7, 7, 89)}}
	cases := []Graded{
		graded(s, s.Cases[0], first, second),
		graded(s, s.Cases[1], first, Reading{Failed: "no money"}),
		graded(hidden, hidden.Cases[0], first, Reading{}),
	}
	for _, each := range []struct {
		checkers []string
		want     string
	}{
		{[]string{"scanner"}, "cases 3, found 3 of 6, wrong 0 of 3, hidden 1 of 2, missed [pages/path more/path], unread []"},
		{[]string{"reviewer"}, "cases 2, found 1 of 4, wrong 1 of 2, hidden 0 of 2, missed [pages/query], unread [more: no money]"},
		{[]string{"scanner", "reviewer"}, "cases 2, found 3 of 4, wrong 1 of 2, hidden 1 of 2, missed [], unread [more: no money]"},
	} {
		s := Score(cases, each.checkers...)
		got := fmt.Sprintf("cases %d, found %d of %d, wrong %d of %d, hidden %d of %d, missed %v, unread %v",
			s.Cases, s.Found, s.Flaws, s.Wrong, s.Safe, s.HiddenFound, s.HiddenFlaws, s.Missed, s.Unread)
		if got != each.want {
			t.Errorf("%v:\n%s, want\n%s", each.checkers, got, each.want)
		}
	}
}

func TestMarksInTheCodeAreItsAnswers(t *testing.T) {
	c := parsed(t, set("public", `
  - name: shop
    language: typescript
    folder: shop
    scope: [routes]
    tidy: '\s*//\s*mark.*$'
    marks:
      line: '// mark ((?:\w+ ?)+)$'
      near: 1
      names: { query: [CWE-89], same: [] }
`)).Cases[0]
	code := "a\nb\nrun(q) // mark query same\nc\nd"
	a, err := c.Answers(map[string]string{"routes/a.ts": code, "lib/b.ts": "x // mark query"})
	if want := "[{query  [89] [{routes/a.ts 2 4}]}]"; err != nil || fmt.Sprint(a.Flaws) != want {
		t.Errorf("%v %v, want %s", a.Flaws, err, want)
	}
	if got := c.Clear(code); got != "a\nb\nrun(q)\nc\nd" {
		t.Errorf("cleared, it is %q", got)
	}
	for text, want := range map[string]string{"x // mark other": "does not say what weakness", "x": "carries no mark"} {
		if _, err := c.Answers(map[string]string{"routes/a.ts": text}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}

func TestMethodsNamedRightAndWrongAreAnswers(t *testing.T) {
	c := parsed(t, set("public", `
  - name: suite
    language: csharp
    folder: suite
    scope: [cases]
    marks:
      method: '^\s*(?:public|private)\b[^;=]*?\b(\w+)\s*\('
      flaw-in: '_bad\.cs:|:Bad'
      safe-in: ':Good'
      test: '([^/]*_\d\d)[^/]*\.cs$'
      cwe: [CWE-89]
`)).Cases[0]
	a, err := c.Answers(map[string]string{
		"cases/Query_01.cs":     "class Query_01 {\n  public void Bad() {\n    run(q);\n  }\n  private void GoodBound() {\n  }\n}",
		"cases/Query_02_bad.cs": "class Query_02_bad {\n  public void Run() {\n  }",
		"cases/Main.cs":         "public void Bad() {",
	})
	got := fmt.Sprint(a.Flaws, a.Safe)
	if want := "[{Query_01  [89] [{cases/Query_01.cs 2 4}]} {Query_02  [89] [{cases/Query_02_bad.cs 2 3}]}] [{Query_01  [89] [{cases/Query_01.cs 5 7}]}]"; err != nil || got != want {
		t.Errorf("%s %v, want\n%s", got, err, want)
	}
}

// cases makes some cases of a language, some read at the fix.
func cases(s *Set, language string, before, fixed int) *Set {
	for i := range before + fixed {
		c := Case{Name: fmt.Sprintf("%s-%d", language, i), Language: language, State: Before}
		if i >= before {
			c.State = Fixed
		}
		s.Cases = append(s.Cases, c)
	}
	return s
}

func TestHalfOfYourOwnAnswersMustBeHidden(t *testing.T) {
	open, hidden := cases(&Set{Kind: Own}, "go", 3, 0), cases(&Set{Kind: Own, Hidden: true}, "go", 2, 0)
	public := cases(&Set{Kind: Public}, "go", 9, 0)
	if err := HalfHidden([]*Set{open, hidden, public}); err != nil {
		t.Error(err)
	}
	cases(open, "typescript", 2, 0)
	if err := HalfHidden([]*Set{open, hidden}); err == nil || !strings.Contains(err.Error(), "typescript has 2 open cases of your own and 0 hidden ones") {
		t.Error(err)
	}
}

func TestACostlyCheckerIsAskedOfSomeOfEachSort(t *testing.T) {
	sets := []*Set{
		cases(&Set{Name: "public", Kind: Public}, "go", 2, 0),
		cases(&Set{Name: "named", Kind: Public, ScannerOnly: "it says the answer"}, "csharp", 2, 0),
		cases(cases(&Set{Name: "open", Kind: Own}, "go", 3, 1), "typescript", 1, 0),
		cases(&Set{Name: "hidden", Kind: Own, Hidden: true}, "go", 2, 0),
	}
	for n, want := range map[int]string{
		0:  "[]",
		4:  "[hidden/go-0 open/go-0 open/go-3 open/typescript-0]",
		99: "[hidden/go-0 hidden/go-1 open/go-0 open/go-1 open/go-2 open/go-3 open/typescript-0 public/go-0 public/go-1]",
	} {
		if got := fmt.Sprint(slices.Sorted(maps.Keys(Pick(n, sets)))); got != want {
			t.Errorf("%d: %s, want %s", n, got, want)
		}
	}
}
