package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/laws"
)

const acmeLaws = `
parts:
  app: ./app
  web: ./web
  store: ./store
  far: example.com/far
laws:
- name: one-user
  says: Only the web may use the far package.
  from: { decision: ADR-7 }
  part: far
  used-only-by: web
  fix: Ask the web for it.
- name: top-down
  says: The app uses the web, and the web uses the store.
  from: { escape: incident 41 }
  layers: [app, web, store]
  fix: Pass it down.
- name: apart
  says: The app never uses the far package.
  from: { correction: "a review, 3 May" }
  part: app
  never-uses: far
  fix: Leave it out.
`

func TestLawsShowsHowTheCodeStands(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	ask := func(args ...string) string {
		t.Helper()
		code, out, stderr := run(append([]string{"laws", "--repo", r.Dir}, args...)...)
		if code != exitOK || len(out) > answerLimit {
			t.Fatalf("caliper laws %v = %d, %d bytes, %q", args, code, len(out), stderr)
		}
		return out
	}
	says(t, ask(), "No laws at", "it holds no laws/caliper.yaml")

	r.Write(laws.Path, acmeLaws)
	says(t, ask(), "3 laws in laws/caliper.yaml", "1 kept, 2 broken.",
		"one-user: broken, 1 break\n  Only the web may use the far package.\n  from the decision ADR-7\n  fix: Ask the web for it.\n"+
			"  break: store/store.go -> example.com/far\n",
		"top-down: broken, 1 break\n", "  from the escape incident 41\n", "  break: store/store.go -> example.com/acme/web\n",
		"apart: kept\n", "  from the correction a review, 3 May\n")

	r.Write(laws.Path, strings.Replace(acmeLaws, "app: ./app", "app: ./gone", 1))
	says(t, ask(), "2 broken, 1 not judged in full.", "apart: not judged in full\n", "  note: app is ./gone: no file is there\n")

	// A long answer is cut, and names the call that reads on.
	many := acmeLaws
	for i := range 40 {
		many += strings.Replace(acmeLaws[strings.Index(acmeLaws, "- name: apart"):], "apart", fmt.Sprint("apart-", i), 1)
	}
	r.Write(laws.Path, many)
	says(t, ask(), "\nmore: caliper laws ")
	says(t, ask("--from", "60"), "Leave it out.")
}

// One law with many breaks hides no other, and all of its own are a call away.
func TestALawWithManyBreaksHidesNoOther(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	r.Write(laws.Path, acmeLaws)
	for i := range 8 {
		r.Write(fmt.Sprintf("store/s%d.go", i), goFile("store", "example.com/far"))
	}
	r.Commit("more")
	_, out, _ := run("laws", "--repo", r.Dir)
	says(t, out, "one-user: broken, 9 breaks\n", "  and 4 more: caliper laws --at ", " -- one-user\n", "apart: kept\n")
	code, out, _ := run("laws", "--repo", r.Dir, "one-user")
	if code != exitOK || strings.Count(out, "  break: ") != 9 || strings.Contains(out, "apart: ") {
		t.Errorf("one law answers %d:\n%s", code, out)
	}
	if code, _, stderr := run("laws", "--repo", r.Dir, "two-users"); code != exitUsage || !strings.Contains(stderr, `no law is named "two-users"`) {
		t.Errorf("a law that is not there answers %d %q", code, stderr)
	}
}

func TestALawFileIsRefusedWhole(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	r.Write(laws.Path, strings.Replace(acmeLaws, "  from: { decision: ADR-7 }\n", "", 1))
	code, out, stderr := run("laws", "--repo", r.Dir)
	if code != exitFailed || out != "" || !strings.Contains(stderr, `the law "one-user" has no source`) {
		t.Errorf("a law with no source = %d, stdout %q, stderr %q", code, out, stderr)
	}
}
