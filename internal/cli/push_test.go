package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

// sentLaw is a law as a push sends it.
type sentLaw struct {
	Key       string
	Title     string
	Fields    map[string]any
	Relations map[string]string
}

// pushed is what one push says.
type pushed struct {
	path       string
	fields     map[string]any // of the repository
	observedAt string
	scope      string
	laws       []sentLaw
	committed  bool
}

// take reads one request of a push.
func (p *pushed) take(t *testing.T, path string, body []byte) {
	t.Helper()
	var b struct {
		Mode, Scope, ObservedAt string
		Fields                  map[string]any
		Entities                []sentLaw
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &b); err != nil {
			t.Fatal(err)
		}
	}
	switch {
	case strings.Contains(path, "/entities/sw_repository/"):
		p.path, p.fields, p.observedAt = path, b.Fields, b.ObservedAt
		if b.Mode != "enrich" {
			t.Errorf("the repository is written in the mode %q", b.Mode)
		}
	case strings.HasSuffix(path, "/runs"):
		p.scope = b.Scope
		if b.Mode != "snapshot" {
			t.Errorf("the laws go in a run of the mode %q", b.Mode)
		}
	case strings.HasSuffix(path, "/entities"):
		p.laws = append(p.laws, b.Entities...)
		if b.ObservedAt != p.observedAt {
			t.Errorf("the laws are as of %s, and the repository as of %s", b.ObservedAt, p.observedAt)
		}
	case strings.HasSuffix(path, "/commit"):
		p.committed = true
	}
}

// law answers one law's fields, and nil when the push lacks it.
func (p *pushed) law(name string) map[string]any {
	for _, l := range p.laws {
		if l.Title == name {
			return l.Fields
		}
	}
	return nil
}

// printed answers what a push would send, and the text it printed.
func printed(t *testing.T, r *gittest.Repo) (*pushed, string) {
	t.Helper()
	code, out, stderr := run("push", "--print", "--repo", r.Dir)
	if code != exitOK || stderr != "" {
		t.Fatalf("caliper push --print = %d %q", code, stderr)
	}
	var all struct {
		Requests []struct {
			Path string
			Body json.RawMessage
		}
	}
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		t.Fatal(err)
	}
	p := &pushed{}
	for _, one := range all.Requests {
		p.take(t, one.Path, one.Body)
	}
	return p, out
}

const shopLaws = `
parts:
  app: ./app
  web: ./web
  store: ./store
  far: example.com/far
  gone: ./gone
laws:
- name: one-user
  says: Only the web may use the far package.
  from: { decision: ADR-7 }
  part: far
  used-only-by: web
  ceiling: 2
  fix: Ask the web for it.
- name: top-down
  says: The app uses the web, and the web uses the store.
  from: { escape: incident 41 }
  layers: [app, web, store]
  fix: Pass it down.
- name: apart
  says: What is gone never uses the far package.
  from: { correction: "a review" }
  part: gone
  never-uses: far
  fix: Leave it out.
`

// shop is a repository whose numbers are worked out by hand.
//
// Its first commit touches 7 modules (the root, laws/, docs/, notes/, and
// three packages), and five more touch 2 each: docs/ and notes/. So the spread
// is the sixth root of 7 x 2^5. Two files of app and one of store use the far
// package, which only web may: 3 breaks. The plan and the list change together
// in 6 of 6 commits, and nothing links them: 1 hidden tie.
func shop(t *testing.T) *gittest.Repo {
	t.Helper()
	r := gittest.New(t)
	r.Git("remote", "add", "origin", "git@github.com:Acme/Shop.git")
	r.Write("go.mod", "module example.com/acme\n")
	r.Write("app/app.go", goFile("app", module+"web", module+"store", "example.com/far"))
	r.Write("app/more.go", goFile("app", "example.com/far"))
	r.Write("web/web.go", goFile("web", module+"store", "example.com/far"))
	r.Write("store/store.go", goFile("store", "example.com/far"))
	r.Write(laws.Path, shopLaws)
	for i := range 6 {
		r.Write("docs/plan.txt", fmt.Sprint("plan ", i))
		r.Write("notes/list.txt", fmt.Sprint("list ", i))
		t.Setenv("GIT_COMMITTER_DATE", fmt.Sprintf("2026-01-0%dT10:00:00+02:00", i+1))
		r.Commit(fmt.Sprint("change ", i))
	}
	return r
}

func TestPushSendsTheNumbersWorkedOutByHand(t *testing.T) {
	r := shop(t)
	head := r.Git("rev-parse", "HEAD")
	r.Write("app/edit.go", goFile("app", "example.com/far")) // No edit has landed.
	p, _ := printed(t, r)
	if want := "/v1/ingest/entities/sw_repository/github%2Facme%2Fshop"; p.path != want || p.scope != "github/acme/shop" || !p.committed {
		t.Errorf("it writes %s, want %s, in the scope %s, committed: %v", p.path, want, p.scope, p.committed)
	}
	if p.observedAt != "2026-01-06T08:00:00Z" || p.fields["structure_commit"] != head {
		t.Errorf("it is of %v as of %s", p.fields["structure_commit"], p.observedAt)
	}
	spread, _ := p.fields["structure_change_spread_read"].(float64)
	if math.Abs(spread-math.Pow(7*32, 1.0/6)) > 1e-9 {
		t.Errorf("the change spread is %v", spread)
	}
	for field, want := range map[string]any{"structure_old_breaks_read": 3.0, "structure_hidden_ties_read": 1.0, "findings_total_read": nil, "findings_by_kind": nil, "findings_checkers": nil} {
		if got, held := p.fields[field]; !held || got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	for field, want := range map[string]string{
		"structure_change_spread_evidence": "the newest 6 changes. 0 stayed in one module. The widest touched 7 modules",
		"structure_change_spread_cut":      "- `docs/` and `notes/`: 6 changes",
		"structure_old_breaks_evidence":    "3 breaks, of 1 of 3 laws. Not judged in full, so there may be more: `apart`.\n\n- `one-user`: 3 breaks, 2 of them in `example.com/acme/app`",
		"structure_old_breaks_cut":         "Cut 1 link: `example.com/acme/store` uses `example.com/far`. That ends 1 break of `one-user`.",
		"structure_hidden_ties_evidence":   "1 pair of files often change together with no link between them.\n\n- `docs/plan.txt` and `notes/list.txt`: together in 6 of 6 changes",
		"structure_hidden_ties_cut":        "in 6 of 6 changes: `docs/plan.txt` and `notes/list.txt`",
	} {
		says(t, fmt.Sprint(p.fields[field]), want)
	}

	want := `{"breaks":3,"commit":"` + head + `","fix":"Ask the web for it.","limit":2,"over":true,` +
		`"parts":[{"breaks":2,"grain":"package","part":"example.com/acme/app"},{"breaks":1,"grain":"package","part":"example.com/acme/store"}],` +
		`"result":"broken","says":"Only the web may use the far package.","source":"ADR-7"}`
	if got, _ := json.Marshal(p.law("one-user")); string(got) != want {
		t.Errorf("one-user is sent as\n%s\nwant\n%s", got, want)
	}
	if l := p.laws[0]; l.Key != "github/acme/shop/one-user" || l.Relations["repository"] != "github/acme/shop" {
		t.Errorf("one-user goes by %s, of %v", l.Key, l.Relations)
	}
	for name, result := range map[string]string{"top-down": "holds", "apart": "unjudged"} {
		if l := p.law(name); l["result"] != result || l["limit"] != nil || l["over"] != false || len(l["parts"].([]any)) != 0 {
			t.Errorf("%s is sent as %v, want %s", name, l, result)
		}
	}
}

func TestACycleIsTheFirstThingToCut(t *testing.T) {
	r, _, _ := acme(t)
	r.Git("remote", "add", "origin", "https://github.com/acme/shop")
	p, _ := printed(t, r)
	says(t, fmt.Sprint(p.fields["structure_change_spread_cut"]), "Cut 1 link, and no module uses itself through others (1 cycle now).",
		"- `example.com/acme/store` uses `example.com/acme/web`: 1 link")
}

func TestWhatIsNotKnownIsNeverSentAsNone(t *testing.T) {
	r := gittest.New(t)
	r.Git("remote", "add", "origin", "https://gitlab.com/acme/shop")
	r.Commit("nothing yet")
	p, _ := printed(t, r)
	for _, field := range []string{"structure_change_spread", "structure_old_breaks", "structure_hidden_ties", "findings_total"} {
		if got, held := p.fields[field+"_read"]; !held || got != nil {
			t.Errorf("%s = %v, and it is sent: %v", field, got, held)
		}
	}
	if len(p.laws) != 0 || !p.committed {
		t.Errorf("with no law file, %d laws are sent, and the run is ended: %v", len(p.laws), p.committed)
	}

	// A checker that found nothing is known.
	r.Write(".gitignore", "out/\n")
	r.Commit("ignore")
	r.Write("out/lint.sarif", `{"version": "2.1.0", "runs": [{"tool": {"driver": {"name": "lint"}}, "results": []}]}`)
	t.Setenv(findingsVar, "out")
	p, _ = printed(t, r)
	if kinds, is := p.fields["findings_by_kind"].([]any); p.fields["findings_total_read"] != 0.0 || !is || len(kinds) != 0 {
		t.Errorf("findings = %v, by kind %v", p.fields["findings_total_read"], p.fields["findings_by_kind"])
	}
	if ran := fmt.Sprint(p.fields["findings_checkers"]); ran != "[lint]" {
		t.Errorf("the checkers that ran are sent as %s, want [lint]", ran)
	}
}

// What leaves is numbers, laws, and the names of packages that break one. Only
// the evidence and the cut name a file, and each a handful.
func TestTheMapStaysHere(t *testing.T) {
	r := gittest.New(t)
	r.Git("remote", "add", "origin", "https://github.com/acme/shop")
	r.Write("go.mod", "module example.com/acme\n")
	r.Write(laws.Path, shopLaws)
	const packages = 24
	for i := range packages {
		name := fmt.Sprintf("p%02d", i)
		next := fmt.Sprintf("%sp%02d", module, (i+1)%packages)
		r.Write(name+"/source.go", goFile(name, "example.com/far", next)+"func Secret() {}\n")
	}
	for i := range 6 {
		for n := range 12 {
			r.Write(fmt.Sprintf("notes%02d/list.txt", n), fmt.Sprint(i))
		}
		r.Commit(fmt.Sprint("change ", i))
	}
	p, out := printed(t, r)
	if ties := p.fields["structure_hidden_ties_read"]; ties != 66.0 { // 12 files, each with each
		t.Errorf("hidden ties = %v, want 66", ties)
	}
	for field, text := range p.fields {
		if !strings.HasSuffix(field, "_evidence") && !strings.HasSuffix(field, "_cut") {
			continue
		}
		if text == nil {
			continue
		}
		if rows := strings.Count(text.(string), "\n- "); rows > 5 || len(text.(string)) > 2000 {
			t.Errorf("%s lists %d rows in %d bytes:\n%s", field, rows, len(text.(string)), text)
		}
		quoted, _ := json.Marshal(text)
		quoted = []byte(strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(quoted)))
		if !strings.Contains(out, string(quoted)) {
			t.Fatalf("%s is not in what was printed", field)
		}
		out = strings.Replace(out, string(quoted), "", 1)
	}
	for _, file := range strings.Split(r.Git("ls-files"), "\n") {
		if strings.Contains(out, file) {
			t.Errorf("%s is sent", file)
		}
	}
	for _, word := range []string{"Secret", `"links"`, `"from"`, "imports"} {
		if strings.Contains(out, word) {
			t.Errorf("%s is sent", word)
		}
	}
	if l := p.law("one-user"); len(l["parts"].([]any)) != packages {
		t.Errorf("one-user names %d parts, want %d", len(l["parts"].([]any)), packages)
	}
	if got := slices.Sorted(maps.Keys(p.law("one-user"))); !slices.Equal(got, []string{"breaks", "commit", "fix", "limit", "over", "parts", "result", "says", "source"}) {
		t.Errorf("a law is sent with %v", got)
	}
}

// fakeHub is a hub that takes every push. busy is how many calls it turns away
// first.
func fakeHub(t *testing.T, busy int) *[]*pushed {
	t.Helper()
	var all []*pushed
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if busy > 0 {
			busy--
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		path := r.URL.EscapedPath()
		if strings.HasSuffix(path, "/blueprints") {
			all = append(all, &pushed{})
		}
		var body json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		all[len(all)-1].take(t, path, body)
		fmt.Fprint(w, `{"id": "run-1", "counts": {"unchanged": 2, "missing": 1}}`)
	}))
	t.Cleanup(server.Close)
	t.Setenv(hubVar, server.URL)
	t.Setenv(tokenVar, "a-made-up-token")
	return &all
}

func send(t *testing.T, r *gittest.Repo) string {
	t.Helper()
	code, out, stderr := run("push", "--repo", r.Dir)
	if code != exitOK || stderr != "" || strings.Contains(out, "a-made-up-token") {
		t.Fatalf("caliper push = %d %q %q", code, out, stderr)
	}
	return out
}

func TestPushSendsEachLandingAndALateOneAsOfItsOwnTime(t *testing.T) {
	all := fakeHub(t, 2)
	r := shop(t)
	first := r.Git("rev-parse", "HEAD")
	says(t, send(t, r), "Sent the numbers of github/acme/shop at "+first[:12], "as of 2026-01-06T08:00:00Z.",
		"Change spread: 2.5. Old breaks: 3. Hidden ties: 1. Findings: not known.", "3 laws: 0 new to the hub, 0 changed, 2 as before, and 1 gone.")

	// A law that is taken away is not in the next snapshot, and with no law
	// left the snapshot is sent with none.
	cut := strings.Index(shopLaws, "- name: apart")
	r.Write(laws.Path, shopLaws[:cut])
	t.Setenv("GIT_COMMITTER_DATE", "2026-02-01T00:00:00Z")
	r.Commit("one law less")
	send(t, r)
	r.Git("rm", "-q", laws.Path)
	t.Setenv("GIT_COMMITTER_DATE", "2026-03-01T00:00:00Z")
	r.Commit("no law")
	send(t, r)
	r.Git("checkout", "-q", first)
	send(t, r)

	var laws []int
	var times []string
	for _, p := range *all {
		laws, times = append(laws, len(p.laws)), append(times, p.observedAt)
		if !p.committed {
			t.Error("a run is left open")
		}
	}
	if !slices.Equal(laws, []int{3, 2, 0, 3}) || (*all)[1].law("apart") != nil {
		t.Errorf("the snapshots hold %v laws", laws)
	}
	if want := []string{"2026-01-06T08:00:00Z", "2026-02-01T00:00:00Z", "2026-03-01T00:00:00Z", "2026-01-06T08:00:00Z"}; !slices.Equal(times, want) {
		t.Errorf("the pushes are as of %v, want %v", times, want)
	}
}

func TestPushRefusesWhatItCannotSend(t *testing.T) {
	r := shop(t)
	refuses := func(code int, want string, args ...string) {
		t.Helper()
		got, out, stderr := run(append([]string{"push"}, args...)...)
		if got != code || out != "" || !strings.Contains(stderr, want) {
			t.Errorf("caliper push %v = %d %q %q, want %d and %q", args, got, out, stderr, code, want)
		}
	}
	t.Setenv(hubVar, "")
	t.Setenv(tokenVar, "")
	refuses(exitFailed, hubVar+" is not set", "--repo", r.Dir)
	t.Setenv(hubVar, "https://orrery-ingest.example.com")
	refuses(exitFailed, tokenVar+" is not set", "--repo", r.Dir)
	refuses(exitUsage, "--at has no meaning here", "--repo", r.Dir, "--at", "HEAD")
	refuses(exitUsage, "one word too many", "now")

	shallow := t.TempDir()
	r.Git("clone", "-q", "--depth", "1", "file://"+r.Dir, shallow)
	refuses(exitFailed, "history is cut off", "--repo", shallow, "--print")
	r.Git("remote", "set-url", "origin", "/srv/shop.git")
	refuses(exitFailed, "no forge the catalog reads", "--repo", r.Dir, "--print")
	r.Git("remote", "set-url", "origin", "https://github.com/acme/shop")
	r.Write(laws.Path, "laws: [")
	r.Commit("a law file that does not read")
	refuses(exitFailed, laws.Path+" is refused", "--repo", r.Dir, "--print")
}
