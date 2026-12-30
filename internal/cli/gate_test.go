package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

// gate runs the gate and answers what it says and what it writes, a line for
// each finding: its level, what became of it, its law, and its file.
func gate(t *testing.T, r *gittest.Repo, code int, args ...string) (out string, found []string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "found.sarif")
	got, out, stderr := run(append([]string{"gate", "--repo", r.Dir, "--sarif", file}, args...)...)
	if got != code || len(out) > answerLimit {
		t.Fatalf("caliper gate %v = %d, want %d, %d bytes\n%s%s", args, got, code, len(out), out, stderr)
	}
	for _, f := range findings(t, file) {
		found = append(found, f.String())
	}
	slices.Sort(found)
	return out, found
}

// finding is one result in a SARIF file.
type finding struct {
	RuleID        string
	RuleIndex     int
	Level         string
	BaselineState string
	Prints        map[string]string `json:"partialFingerprints"`
	Locations     []struct {
		PhysicalLocation struct{ ArtifactLocation struct{ URI string } }
	}
}

// String is its level, what became of it, its law, and its file.
func (f finding) String() string {
	return strings.Join([]string{f.Level, f.BaselineState, f.RuleID, f.Locations[0].PhysicalLocation.ArtifactLocation.URI}, " ")
}

func (f finding) print() string { return strings.Join(slices.Collect(maps.Values(f.Prints)), "") }

func findings(t *testing.T, file string) []finding {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var log struct {
		Version string
		Runs    []struct {
			Tool struct {
				Driver struct{ Rules []struct{ ID string } }
			}
			Results []finding
		}
	}
	if err := json.Unmarshal(text, &log); err != nil || log.Version != "2.1.0" || len(log.Runs) != 1 {
		t.Fatalf("the findings do not read as SARIF: %v\n%s", err, text)
	}
	prints := map[string]bool{}
	for _, f := range log.Runs[0].Results {
		if id := log.Runs[0].Tool.Driver.Rules[f.RuleIndex].ID; id != f.RuleID {
			t.Errorf("a finding of %s leads to the rule %s", f.RuleID, id)
		}
		print := f.BaselineState + f.print()
		if prints[print] || len(f.Prints) != 1 {
			t.Errorf("two findings share the fingerprint %q", print)
		}
		prints[print] = true
	}
	return log.Runs[0].Results
}

func finds(t *testing.T, got []string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the gate finds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// landed is acme with its laws landed: two breaks are on the branch, main,
// and work goes on beside it.
func landed(t *testing.T, text string) *gittest.Repo {
	r, _, _ := acme(t)
	r.Write(laws.Path, text)
	r.Commit("laws")
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	r.Git("switch", "-q", "-c", "work")
	return r
}

const (
	oldFar = "note unchanged one-user store/store.go"
	oldUp  = "note unchanged top-down store/store.go"
)

func TestTheGateStopsANewBreakWhateverTheCount(t *testing.T) {
	t.Parallel()
	r := landed(t, acmeLaws)
	r.Write("web/web.go", goFile("web", module+"store", "fmt"))
	out, found := gate(t, r, exitOK)
	says(t, out, "It may land: it breaks none of 3 laws anew.\n", "Old breaks: 2 left, which caliper laws shows, and 0 ended.\n")
	finds(t, found, oldFar, oldUp)

	// One old break is mended and one is made, so the count stands.
	r.Write("store/store.go", goFile("store", module+"web"))
	r.Write("store/new one.go", goFile("store", "example.com/far"))
	out, found = gate(t, r, exitStopped)
	says(t, out, "STOP: it breaks 1 of 3 laws: one-user.\n", "one-user: 1 new break, 0 there already\n",
		"  fix: Ask the web for it."+ruling+"\n  break: store/new one.go -> example.com/far\n")
	finds(t, found, "error new one-user store/new%20one.go", "note absent one-user store/store.go", oldUp)

	// A commit after the one that broke it hides nothing, and nor does a merge.
	r.Commit("break")
	r.Write("web/web.go", goFile("web", module+"store"))
	r.Commit("something else")
	gate(t, r, exitStopped)
	r.Git("switch", "-q", "main")
	r.Write("docs/more.me", "one\n")
	r.Commit("another landing")
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	r.Git("merge", "-q", "--no-ff", "-m", "land", "work")
	gate(t, r, exitStopped)

	// Once it has landed, the pipeline judges it against the commit before.
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	gate(t, r, exitStopped)
	gate(t, r, exitOK, "--onto", "HEAD", "--at", "HEAD~1")
}

func TestARenamedFileKeepsItsBreaksAtTheGate(t *testing.T) {
	t.Parallel()
	r := landed(t, acmeLaws)
	r.Move("store/store.go", "store/shelf.go")
	r.Commit("rename")
	_, found := gate(t, r, exitOK)
	finds(t, found, "note unchanged one-user store/shelf.go", "note unchanged top-down store/shelf.go")
	r.Move("store/shelf.go", "app/shelf.go")
	r.Write("app/shelf.go", strings.Replace(goFile("app", module+"web", "example.com/far"), "store", "app", 1))
	_, found = gate(t, r, exitStopped)
	if !slices.Contains(found, "error new apart app/shelf.go") {
		t.Errorf("a break in a new place passes: %v", found)
	}
}

func TestACeilingOnlyGoesDown(t *testing.T) {
	t.Parallel()
	ceiling := func(n string) string {
		return strings.Replace(acmeLaws, "  used-only-by: web\n", "  used-only-by: web\n  ceiling: "+n+"\n", 1)
	}
	// The ceiling is above the count, and the count holds.
	r := landed(t, ceiling("9"))
	r.Write("store/new.go", goFile("store", "example.com/far"))
	gate(t, r, exitStopped)

	// Breaks that got onto main past the gate are over the ceiling, until a
	// change ends them. Raising the ceiling does not help the change that does.
	r = landed(t, ceiling("1"))
	r.Write("store/new.go", goFile("store", "example.com/far"))
	r.Commit("past the gate")
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	r.Write("docs/read.me", "one\n")
	over := func() {
		t.Helper()
		out, found := gate(t, r, exitStopped)
		says(t, out, "STOP: more breaks than the ceiling allows: one-user.\n", "one-user: 2 breaks, and it may have 1\n")
		finds(t, found, oldFar, oldUp, "note unchanged one-user store/new.go", "error unchanged one-user laws/caliper.yaml")
	}
	over()
	r.Write(laws.Path, ceiling("9"))
	over()
	r.Write(laws.Path, acmeLaws)
	over()
	r.Write(laws.Path, ceiling("1"))
	r.Write("store/new.go", goFile("store"))
	gate(t, r, exitOK)

	_, out, _ := run("laws", "--repo", r.Dir)
	says(t, out, "one-user: broken, 1 break, ceiling 1\n")
	r.Write(laws.Path, ceiling("-1"))
	if code, _, stderr := run("gate", "--repo", r.Dir); code != exitFailed || !strings.Contains(stderr, "has a ceiling under 0") {
		t.Errorf("a ceiling of -1 answers %d %q", code, stderr)
	}
}

// What a change may do to the laws, and still be judged by the ones it met.
func TestAChangeCannotEditTheLawItBreaks(t *testing.T) {
	t.Parallel()
	r := landed(t, acmeLaws)
	loose := strings.Replace(acmeLaws, "used-only-by: web", "used-only-by: [web, app]", 1)
	loose = loose[:strings.Index(loose, "- name: apart")]
	r.Write(laws.Path, loose)
	out, _ := gate(t, r, exitOK)
	says(t, out, "Note: the change edits the laws in laws/caliper.yaml")

	r.Write("app/app.go", goFile("app", module+"store", module+"web", "example.com/far"))
	out, found := gate(t, r, exitStopped)
	says(t, out, "STOP: it breaks a law and edits that law too: one-user, apart.\n",
		"apart: 1 new break of the law as it stood\n", "land it alone first.\n")
	finds(t, found, oldFar, oldUp, "error new one-user app/app.go", "error new apart app/app.go")

	r.Git("rm", "-q", "-f", laws.Path)
	out, found = gate(t, r, exitStopped)
	says(t, out, "the change takes laws/caliper.yaml away")
	finds(t, found, "error new one-user app/app.go", "error new apart app/app.go")

	// A folder moves with the name the laws give it, and a new package joins a
	// part: neither is a break of the law it met.
	r.Git("reset", "-q", "--hard")
	r.Move("web/web.go", "pages/web.go")
	r.Move("web/second.go", "pages/second.go")
	r.Write("go.mod", "module example.com/acme\n")
	r.Write("app/app.go", goFile("app", module+"store", module+"pages"))
	r.Write("store/store.go", goFile("store", "example.com/far"))
	r.Write("forms/forms.go", goFile("forms", "example.com/far"))
	r.Write(laws.Path, strings.Replace(acmeLaws, "web: ./web", "web: [./pages, ./forms]", 1))
	_, found = gate(t, r, exitOK)
	finds(t, found, oldFar)
}

func TestTheGateSaysWhatItCannotJudge(t *testing.T) {
	t.Parallel()
	r, first, _ := acme(t)
	fails := func(want string, args ...string) {
		t.Helper()
		if code, _, stderr := run(append([]string{"gate", "--repo", r.Dir}, args...)...); code != exitFailed || !strings.Contains(stderr, want) {
			t.Errorf("caliper gate %v = %d %q, want %q", args, code, stderr, want)
		}
	}
	fails("name the branch the change lands on with onto")
	fails(`"nowhere" names no commit`, "--onto", "nowhere")
	fails("holds no commit before", "--onto", first, "--at", first)
	out, found := gate(t, r, exitOK, "--onto", "HEAD^")
	says(t, out, "no laws to break")
	finds(t, found)
	r.Git("switch", "-q", "--orphan", "other")
	r.Write("a", "x")
	r.Commit("another start")
	fails("shares no commit with main", "--onto", "main")
}

// Caliper's own repository stops a change that breaks one of its laws, and
// lets the code through as it stands.
func TestTheGateGuardsCaliper(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Copy("../..")
	r.Commit("as it stands")
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	r.Write("internal/graph/more.go", "package graph\n\nimport _ \"os\"\n")
	out, _ := gate(t, r, exitStopped)
	says(t, out, "engines-work-on-the-map: 1 new break, 0 there already\n", "  break: internal/graph/more.go -> os\n")
	r.Write("internal/graph/more.go", "package graph\n\nimport _ \"sort\"\n")
	gate(t, r, exitOK)
}

// The budget is the design's: the whole check of a tree that lands takes
// under five seconds, with nothing cached.
func TestTheGateIsFastOnALargeTree(t *testing.T) {
	const files, lines, budget = 3000, 100, 5 * time.Second
	r := gittest.New(t)
	r.Write("go.mod", "module example.com/acme\n")
	r.Write("package.json", `{"name": "acme"}`)
	body := strings.Repeat("// a line of code, about as long as most of them are\n", lines)
	for i := range files / 2 {
		in, next := i/10, (i/10+1)%(files/20)
		uses := []string{"fmt", "strings", fmt.Sprintf("%sp%d", module, next)}
		if next == 0 {
			uses = uses[:2]
		}
		r.Write(fmt.Sprintf("p%d/f%d.go", in, i), goFile(fmt.Sprint("p", in), uses...)+body)
		r.Write(fmt.Sprintf("web/s%d/f%d.ts", in, i), fmt.Sprintf("import {a} from '../s%d/f%d'\nimport b from 'react'\n", next, next*10)+body)
	}
	r.Write(laws.Path, `
parts: {low: ./p1, high: ./p2, web: ./web/..., go: [./p1, ./p2, ./p3], react: react}
laws:
- {name: apart, says: A., from: {decision: B}, fix: C., part: low, never-uses: react}
- {name: order, says: A., from: {decision: B}, fix: C., layers: [low, high]}
- {name: round, says: A., from: {decision: B}, fix: C., no-cycles: go}
- {name: pages, says: A., from: {decision: B}, fix: C., part: react, used-only-by: web}
`)
	r.Commit("start")
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	r.Write("p2/more.go", goFile("p2", module+"p1"))
	r.Commit("a change")
	start := time.Now()
	out, _ := gate(t, r, exitStopped)
	took := time.Since(start)
	says(t, out, "breaks 2 of 4 laws: order, round.\n")
	t.Logf("%d files, %d lines: %v", files, files*lines, took)
	if took >= budget {
		t.Errorf("the gate took %v on %d files, over its budget of %v", took, files, budget)
	}
}
