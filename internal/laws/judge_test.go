package laws

import (
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

// world makes a map of a Go module, whose files stand for their package, and
// an npm package, whose files are used by name. Each use is "from > to".
func world(t *testing.T, uses ...string) *facts.Map {
	t.Helper()
	m := facts.New()
	add := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	add(m.AddPart(facts.Part{ID: facts.Repository()}))
	units := map[string]facts.ID{}
	unit := func(toolchain, name string, files ...string) {
		id := facts.Unit(toolchain, name)
		units[name] = id
		if len(files) == 0 {
			add(m.AddPart(facts.Part{ID: id}))
			return
		}
		add(m.AddPart(facts.Part{ID: id, In: facts.Repository()}))
		for _, f := range files {
			add(m.AddPart(facts.Part{ID: facts.File(f), In: id}))
		}
	}
	unit("go", "acme/web", "web/web.go")
	unit("go", "acme/web/form", "web/form/form.go")
	unit("go", "acme/mail", "mail/mail.go")
	unit("go", "acme/store", "store/store.go", "store/more.go", "store/store_test.go")
	unit("npm", "@acme/ui", "ui/page/a.ts", "ui/kit/b.ts", "ui/kit/c.ts")
	unit("go", "github.com/lib/pq")
	unit("go-std", "net/http")
	unit("go", "far/user")
	add(m.AddMeasure(facts.Measure{Part: facts.File("store/store_test.go"), Kind: facts.KindTest, Value: 1, Reader: "go"}))
	id := func(name string) facts.ID {
		if u, held := units[name]; held {
			return u
		}
		return facts.File(name)
	}
	for _, use := range uses {
		from, to, _ := strings.Cut(use, " > ")
		add(m.AddLink(facts.Link{From: id(from), To: id(to), Kind: facts.Imports,
			Sources: []facts.Source{{Provenance: facts.Declared, Reader: "go"}}}))
	}
	add(m.Check())
	return m
}

// judged answers how a map stands against one rule, over the parts given.
func judged(t *testing.T, m *facts.Map, parts, rule string) (breaks, doubts []string) {
	t.Helper()
	f, err := Parse([]byte("parts: {" + parts + "}\nlaws:\n- {name: a-law, says: A., from: {decision: B}, fix: C., " + rule + "}\n"))
	if err != nil {
		t.Fatal(err)
	}
	r := f.Judge(m)[0]
	for _, b := range r.Breaks {
		breaks = append(breaks, b.Link.From.Path()+" > "+b.Link.To.Path())
	}
	for _, d := range r.Doubts {
		doubts = append(doubts, d.String())
	}
	return breaks, doubts
}

func TestEachRuleFindsItsBreaksAndNoOther(t *testing.T) {
	uses := []string{
		"web/web.go > acme/store", "web/web.go > acme/web/form", "web/web.go > net/http",
		"mail/mail.go > acme/store", "mail/mail.go > github.com/lib/pq",
		"store/store.go > github.com/lib/pq", "store/more.go > acme/mail",
		"store/store_test.go > acme/web", "far/user > acme/store",
		"ui/page/a.ts > ui/kit/b.ts", "ui/kit/b.ts > ui/kit/c.ts", "ui/kit/c.ts > ui/page/a.ts",
	}
	const names = `web: ./web/..., front: ./web, mail: ./mail, store: ./store, driver: github.com/lib/pq, ` +
		`std: "unit:go-std:...", kit: ./ui/kit, page: ./ui/page, a: ./ui/page/a.ts, ui: "@acme/ui", all: ./..., own: acme/...`
	for _, c := range []struct {
		name, rule string
		want       []string
	}{
		{"a third-party package has one user", "part: driver, used-only-by: store", []string{"mail/mail.go > github.com/lib/pq"}},
		{"a package has the users named", "part: driver, used-only-by: [store, mail]", nil},
		{"tests and other repositories break nothing", "part: store, used-only-by: [web, mail]", nil},
		{"a part may not use another", "part: web, never-uses: store", []string{"web/web.go > acme/store"}},
		{"it may use all but that", "part: web, never-uses: [mail, driver]", nil},
		{"code in both names may use itself", "part: all, never-uses: web", nil},
		{"a part uses only what is named", "part: web, uses-only: store", []string{"web/web.go > net/http"}},
		{"the standard library is named too", "part: web, uses-only: [store, std]", nil},
		{"a directory with no ending is its own files", "part: front, uses-only: [store, std]", []string{"web/web.go > acme/web/form"}},
		{"several names are one part", "part: [mail, store], uses-only: driver", nil},
		{"layers in order", "layers: [web, mail, store]", []string{"store/more.go > acme/mail"}},
		{"one layer may use itself", "layers: [web, [mail, store], driver]", nil},
		{"layers may be skipped", "layers: [mail, web, store, driver]", []string{"store/more.go > acme/mail"}},
		{"no cycles between packages", "no-cycles: own", []string{"mail/mail.go > acme/store", "store/more.go > acme/mail"}},
		{"no cycles in one package of many folders", "no-cycles: ui", []string{"ui/kit/c.ts > ui/page/a.ts", "ui/page/a.ts > ui/kit/b.ts"}},
		{"a cycle through a part not named is another's", "no-cycles: [web, store]", nil},
		{"files used by name", "part: page, used-only-by: web", []string{"ui/kit/c.ts > ui/page/a.ts"}},
		{"one file by name", "part: kit, never-uses: a", []string{"ui/kit/c.ts > ui/page/a.ts"}},
	} {
		if breaks, doubts := judged(t, world(t, uses...), names, c.rule); !slices.Equal(breaks, c.want) || doubts != nil {
			t.Errorf("%s (%s):\n breaks %q\n want   %q\n doubts %q", c.name, c.rule, breaks, c.want, doubts)
		}
	}
}

// A cycle that shrinks holds no break the bigger one lacked, so ending half a
// cycle is never a new break.
func TestACycleThatShrinksHasNoNewBreak(t *testing.T) {
	small := []string{"web/web.go > acme/store", "store/store.go > acme/web"}
	was, _ := judged(t, world(t, append(small, "store/store.go > acme/mail", "mail/mail.go > acme/web")...), "all: ./...", "no-cycles: all")
	now, _ := judged(t, world(t, small...), "all: ./...", "no-cycles: all")
	if len(was) != 4 || len(now) != 2 {
		t.Fatalf("the cycles hold %q, then %q", was, now)
	}
	for _, b := range now {
		if !slices.Contains(was, b) {
			t.Errorf("%q is new", b)
		}
	}
}

func TestANameThatLeadsToNoCodeIsSaid(t *testing.T) {
	m := world(t)
	for _, c := range []struct {
		parts, rule, want string
	}{
		{"a: ./old, b: ./store", "part: a, never-uses: b", "a is ./old: " + string(Gone)},
		{"a: ./store, b: example.com/left-pad", "part: a, never-uses: b", "b is example.com/left-pad: " + string(Unused)},
		{"a: ./store, b: example.com/left-pad", "part: a, uses-only: b", ""},
		{"a: ./web, b: store", "part: a, never-uses: b", "b is store: " + string(PathAsPackage)},
		{"a: ./web, b: ./store/more.go", "part: a, never-uses: b", "b is ./store/more.go: " + string(InsidePackage)},
		{"a: ./store/more.go, b: ./web", "part: a, never-uses: b", ""},
		{"a: ./web/..., b: ./web/form", "layers: [a, b]", "b is ./web/form: " + string(TwoLayers)},
		{"a: ./store, b: acme/store", "layers: [a, b]", "b is acme/store: " + string(TwoLayers)},
	} {
		if _, doubts := judged(t, m, c.parts, c.rule); strings.Join(doubts, "; ") != c.want {
			t.Errorf("{%s} %s doubts %q, want %q", c.parts, c.rule, doubts, c.want)
		}
	}
	if (Result{Doubts: []Doubt{{Why: Unused}}}).Blind() || !(Result{Doubts: []Doubt{{Why: Gone}}}).Blind() {
		t.Error("a package nobody uses blinds a law, or a path that is gone does not")
	}
}
