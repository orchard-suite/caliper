package laws

import (
	"strings"
	"testing"
)

const parts = `
parts:
  store: ./store
  web: [./web/..., ./app]
  driver: github.com/lib/pq
laws:
`

const good = `
- name: one-store
  says: Only the store may use the database driver.
  from: { decision: ADR-12 }
  part: driver
  used-only-by: store
  fix: Call the store.
`

// without is the good law with one of its lines gone, or another in its place.
func without(key, instead string) string {
	var lines []string
	for line := range strings.Lines(good) {
		if strings.HasPrefix(strings.TrimLeft(line, "- "), key+":") {
			if instead == "" {
				continue
			}
			line = line[:2] + instead + "\n"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "")
}

func TestALawSaysWhatItNeedsTo(t *testing.T) {
	f, err := Parse([]byte(parts + good))
	if err != nil {
		t.Fatal(err)
	}
	l := f.Laws[0]
	if l.Name != "one-store" || l.Says != "Only the store may use the database driver." || l.Fix != "Call the store." ||
		l.Origin != Decision || l.Source != "ADR-12" || l.Rule != UsedOnlyBy || l.Parts[0] != "driver" || l.Others[0] != "store" {
		t.Errorf("the law reads as %+v", l)
	}
	for _, origin := range []Origin{Escape, Correction} {
		f, err := Parse([]byte(parts + without("from", "from: { "+string(origin)+": 41 }")))
		if err != nil || f.Laws[0].Origin != origin || f.Laws[0].Source != "41" {
			t.Errorf("a law from the %s reads as %+v, %v", origin, f, err)
		}
	}
}

// Who rules on the laws is said once, for all of them.
func TestALawNamesWhoRulesOnIt(t *testing.T) {
	for owner, want := range map[string]string{"": anOwner, "owner: the platform team\n": "the platform team"} {
		f, err := Parse([]byte(owner + parts + good))
		if err != nil || f.Laws[0].Owner != want {
			t.Errorf("with %q the law is %+v's, %v; want %q", owner, f, err, want)
		}
	}
}

func TestAWrongLawIsRefused(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"no source", parts + without("from", ""), `the law "one-store" has no source`},
		{"an empty source", parts + without("from", "from: { decision: ' ' }"), "has no source"},
		{"a source of no kind", parts + without("from", "from: { habit: 'we always did' }"), "habit is no key here"},
		{"two sources", parts + without("from", "from: { decision: a, escape: b }"), "names two sources"},
		{"no meaning", parts + without("says", ""), "does not say what it means"},
		{"a meaning of two lines", parts + without("says", `says: "one\ntwo"`), "more than one line in says"},
		{"a long fix", parts + without("fix", "fix: "+strings.Repeat("a", lineLimit+1)), "more than 300 characters in fix"},
		{"no fix", parts + without("fix", ""), "does not say how to fix a break"},
		{"no rule", parts + without("used-only-by", ""), "holds its parts to nothing"},
		{"two rules", parts + without("used-only-by", "used-only-by: store\n  never-uses: web"), "has never-uses and used-only-by"},
		{"no part", parts + without("part", ""), "does not say which part"},
		{"a part no one named", parts + without("used-only-by", "used-only-by: stoer"), `names "stoer", which is not under parts`},
		{"a part on both sides", parts + without("used-only-by", "used-only-by: [store, driver]"), `names "driver" twice`},
		{"a part beside layers", parts + without("used-only-by", "layers: [web, store]"), "gives part, and layers names its parts itself"},
		{"one layer", parts + strings.Replace(without("used-only-by", "layers: [[web, store]]"), "  part: driver\n", "", 1), "has one layer"},
		{"a part beside a checker", parts + without("used-only-by", "nothing-new-from: lint"), "gives part, and nothing-new-from holds the whole repository"},
		{"a checker with no name", held("[lint, '']"), "names a checker with no name"},
		{"a checker of two lines", held(`"a\nb"`), "more than one line in the name of a checker"},
		{"a checker twice", held("[lint, lint]"), `names "lint" twice`},
		{"no checker", held("[]"), "holds its parts to nothing"},
		{"Caliper's own findings", held("Caliper"), "no law may hold what Caliper itself or its reviewer finds"},
		{"its reviewer's", held("caliper-reviewer"), "no law may hold what Caliper itself or its reviewer finds"},
		{"no name", parts + strings.Replace(good, "- name: one-store\n ", "-", 1), "law 1 needs a name"},
		{"one name twice", parts + good + good, "has the name of another law"},
		{"an unknown key", parts + good + "  score: 7\n", "score is no key here"},
		{"an owner of two lines", `owner: "one\ntwo"` + parts + good, "more than one line in owner"},
		{"no law", "parts: { store: ./store }", "it holds no law"},
		{"nothing", "", "it holds no law"},
		{"two documents", parts + good + "---\nlaws: []\n", "more than one YAML document"},
		{"a part of nothing", "parts: { store: [] }\nlaws:" + good, `the part "store" names no code`},
		{"a star", "parts: { store: ./store/* }\nlaws:" + good, "has a star"},
		{"a path that is not plain", "parts: { store: ./store/ }\nlaws:" + good, "write ./store"},
		{"a path from outside", "parts: { store: ../store }\nlaws:" + good, "start it with ./"},
		{"a path out of the root", "parts: { store: ./../store }\nlaws:" + good, "is outside the repository"},
		{"bare dots", "parts: { store: ... }\nlaws:" + good, "names no code"},
		{"half a unit", "parts: { store: 'unit:go' }\nlaws:" + good, "names no toolchain"},
	} {
		if f, err := Parse([]byte(c.text)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("a law file with %s answers %v, %v; want %q", c.name, f, err, c.want)
		}
	}
}

func TestAllThatIsWrongIsSaidAtOnce(t *testing.T) {
	_, err := Parse([]byte(parts + without("from", "") + strings.Replace(without("fix", ""), "one-store", "two", 1)))
	if err == nil || !strings.Contains(err.Error(), `"one-store" has no source`) || !strings.Contains(err.Error(), `"two" does not say how to fix`) {
		t.Errorf("two wrong laws answer %v", err)
	}
}

// held is a file whose one law is about checkers. It needs no parts.
func held(checkers string) string {
	return "laws:\n- {name: held, says: A., from: {decision: B}, fix: C., nothing-new-from: " + checkers + "}\n"
}

func TestALawNamesTheCheckersItHolds(t *testing.T) {
	// A name that only starts with the same letters is another tool's.
	f, err := Parse([]byte(held("[Scan OSS, caliperish, leaks]")))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.Checkers(), ","); got != "Scan OSS,caliperish,leaks" {
		t.Errorf("the law holds %s", got)
	}
	if left := f.Structure().Laws; len(left) != 0 {
		t.Errorf("a law of findings is one of structure: %+v", left)
	}
}
