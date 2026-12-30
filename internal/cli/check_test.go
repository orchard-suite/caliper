package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

// ruling is what a fix says of a law the task cannot live with, where the
// law file names nobody.
const ruling = " If your task cannot be done within this law, leave the law as it is: stop, and ask the repository's owner, who rules on it."

func check(t *testing.T, r *gittest.Repo, args ...string) string {
	t.Helper()
	code, out, stderr := run(append([]string{"check", "--repo", r.Dir}, args...)...)
	if code != exitOK || len(out) > answerLimit {
		t.Fatalf("caliper check %v = %d, %d bytes, %q", args, code, len(out), stderr)
	}
	return out
}

func TestCheckSaysWhatAnImportWouldBreak(t *testing.T) {
	t.Parallel()
	r, first, _ := acme(t)
	says(t, check(t, r, "app", "--uses", "example.com/far"), "no laws to break")
	r.Write(laws.Path, acmeLaws)
	before := r.Git("status", "--porcelain")

	says(t, check(t, r, "app/app.go", "--uses", "example.com/far"),
		"app/app.go uses example.com/far (go).\nIt would break 2 of 3 laws: one-user, apart.\nIt would make no cycle.\n",
		"one-user: 1 new break\n  Only the web may use the far package.\n  from the decision ADR-7\n  fix: Ask the web for it."+ruling+"\n  break: app/app.go -> example.com/far\n",
		"apart: 1 new break\n", "  fix: Leave it out."+ruling+"\n")
	says(t, check(t, r, "web", "--uses", "example.com/far"), "It would break none of 3 laws")
	says(t, check(t, r, "store/store.go", "--uses", "example.com/far"),
		"breaks 1 law already", "the code has that import already", "one-user: 0 new breaks, 1 there already\n")

	// A cycle that is there grows by the part that joins it.
	says(t, check(t, r, "web/web.go", "--uses", "app"),
		"It would make or grow 1 cycle.", "top-down: 1 new break\n", "a cycle would grow to 3: ", "joined by example.com/acme/app\n")
	// A move ends what the old import broke.
	says(t, check(t, r, "store/store.go", "--uses", "strings", "--instead-of", "web"),
		"uses strings (go-std) instead of example.com/acme/web.", "break none of 3 laws",
		"nothing here holds or uses what it would import yet", "top-down: 1 break would end\n", "a cycle would end: 2: ")

	// What nobody has written yet, a test, and a law that cannot be judged.
	says(t, check(t, r, "store/new.go", "--uses", "example.com/far"), "nobody has written that file yet", "one-user: 1 new break\n")
	says(t, check(t, r, "app/new_test.go", "--uses", "example.com/far"), "A test breaks no law", "break none of 3 laws")
	r.Write(laws.Path, strings.Replace(acmeLaws, "app: ./app", "app: ./gone", 1))
	says(t, check(t, r, "app", "--uses", "example.com/far"), "Note: not judged in full, and caliper laws says why: top-down, apart.\n")
	r.Write(laws.Path, acmeLaws)
	if after := r.Git("status", "--porcelain"); after != before {
		t.Errorf("a check on paper left %q", after)
	}
	if out := check(t, r, "--at", first, "web", "--uses", "app"); !strings.Contains(out, "new cycle of 2: ") {
		t.Errorf("at the first commit there is no new cycle:\n%s", out)
	}

	for _, c := range []struct {
		args []string
		code int
		says string
	}{
		{[]string{"app"}, exitUsage, "with uses"},
		{[]string{"--uses", "fmt"}, exitUsage, "name the part"},
		{[]string{"app", "--uses", "fmt", "--since", "HEAD"}, exitUsage, "since is of a change already made"},
		{[]string{"nowhere", "--uses", "fmt"}, exitFailed, "named by its whole path"},
		{[]string{"app", "--uses", "."}, exitFailed, "holds many parts"},
		{[]string{"app", "--uses", "app"}, exitFailed, "uses itself with no import"},
		{[]string{"fmt", "--uses", "app"}, exitFailed, "does not hold fmt"},
		{[]string{"web", "--uses", "fmt", "--instead-of", "app"}, exitFailed, "no link to move"},
		{[]string{"app", "--uses", "web", "--instead-of", "web"}, exitFailed, "the same part"},
	} {
		if code, _, stderr := run(append([]string{"check", "--repo", r.Dir}, c.args...)...); code != c.code || !strings.Contains(stderr, c.says) {
			t.Errorf("caliper check %v = %d %q, want %d and %q", c.args, code, stderr, c.code, c.says)
		}
	}
}

// An agent asks before it writes, and gets what the command says.
func TestAnAgentChecksAnImport(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	r.Write(laws.Path, acmeLaws)
	got, ok := callTool(t, agent(t), "caliper_check", map[string]any{"repo": r.Dir, "part": "app", "uses": "example.com/far", "instead-of": ""})
	if want := check(t, r, "app", "--uses", "example.com/far"); !ok || got != want {
		t.Errorf("caliper_check says\n%s\nand its command\n%s", got, want)
	}
}

func TestLawsNamesALawThatCannotFail(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	r.Write(laws.Path, strings.Replace(acmeLaws, "parts:\n", "parts:\n  all: ./...\n", 1)+`
- name: loose
  says: Anyone may use the far package.
  from: { decision: ADR-8 }
  part: far
  used-only-by: all
  fix: None.
`)
	_, out, _ := run("laws", "--repo", r.Dir)
	says(t, out, "1 cannot fail.", "loose: cannot fail\n", "  note: it did not notice caliper-on-paper/a-file-nobody-has -> example.com/far, tried on paper\n")
}

// A change already made is asked of with no import to name: the edits of a
// working tree, a commit, or everything since one.
func TestCheckSaysWhatAChangeBroke(t *testing.T) {
	t.Parallel()
	r, first, second := acme(t)
	says(t, check(t, r), "The change from "+first[:12]+" to "+second[:12]+".\n", "no laws to break", "It makes or grows 1 cycle.\n", "new cycle of 2: ")
	r.Write(laws.Path, acmeLaws)
	third := r.Commit("laws")

	// The laws came after the code, so what breaks them is no fault of the change.
	says(t, check(t, r), "The change from "+second[:12], "It breaks none of 3 laws anew.\nIt makes no cycle.\n",
		"Note: 2 breaks were there before it", "Note: the change edits the laws")

	// Edits that break a law beside an old break, with nothing committed.
	r.Write("app/app.go", goFile("app", module+"store", module+"web", "example.com/far"))
	r.Write("app/new.go", goFile("app", "example.com/far"))
	r.Write("app/new_test.go", goFile("app", "example.com/far"))
	edits := check(t, r)
	says(t, edits, "The change from "+third[:12]+" to ", "(the working tree, with edits not committed)",
		"It breaks 2 of 3 laws: one-user, apart.\n", "Note: 2 breaks were there before it",
		"one-user: 2 new breaks, 1 there already\n  Only the web may use the far package.\n  from the decision ADR-7\n  fix: Ask the web for it."+ruling+"\n"+
			"  break: app/app.go -> example.com/far\n  break: app/new.go -> example.com/far\napart: 2 new breaks\n")
	for _, not := range []string{"store/store.go", "new_test.go", "edits the laws", "top-down"} {
		if strings.Contains(edits, not) {
			t.Errorf("the answer names %s, which the change did not break:\n%s", not, edits)
		}
	}
	got, ok := callTool(t, agent(t), "caliper_check", map[string]any{"repo": r.Dir, "part": "", "uses": "", "since": ""})
	if !ok || got != edits {
		t.Errorf("caliper_check says\n%s\nand its command\n%s", got, edits)
	}

	// Committed, it is the same change, and a later one does not make it again.
	r.Commit("break")
	says(t, check(t, r), "It breaks 2 of 3 laws")
	r.Write("web/web.go", goFile("web", module+"store", "fmt"))
	says(t, check(t, r), "It breaks none of 3 laws anew.", "Note: 6 breaks were there before it")
	says(t, check(t, r, "--since", third), "It breaks 2 of 3 laws")

	// A fix beside a new break hides neither.
	r.Write("store/store.go", goFile("store"))
	r.Write("app/third.go", goFile("app", "example.com/far"))
	says(t, check(t, r), "one-user: 1 new break, 2 there already\n", "  break: app/third.go -> ", "one-user: 1 break ended\n", "top-down: 1 break ended\n", "a cycle ended: 2: ")

	code, _, stderr := run("check", "--repo", r.Dir, "--at", first)
	if code != exitFailed || !strings.Contains(stderr, "with since") {
		t.Errorf("a first commit answers %d %q", code, stderr)
	}
}

// Every new break is named, however many, and each page reads on.
func TestCheckNamesEveryNewBreak(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	r.Write(laws.Path, acmeLaws)
	r.Commit("laws")
	const many = 90
	for i := range many {
		r.Write(fmt.Sprintf("app/a%02d.go", i), goFile("app", "example.com/far"))
	}
	s := agent(t)
	named, args := map[string]bool{}, json.RawMessage(fmt.Sprintf(`{"repo":%q}`, r.Dir))
	for calls := 1; args != nil; calls++ {
		out, ok := callTool(t, s, "caliper_check", args)
		if !ok || len(out) > answerLimit || calls > 10 {
			t.Fatalf("call %d answers %d bytes: %s", calls, len(out), out)
		}
		args = nil
		for line := range strings.Lines(out) {
			if strings.HasPrefix(line, "  break: ") {
				named[line] = true
			}
			if next, found := strings.CutPrefix(line, "more: caliper_check "); found {
				args = json.RawMessage(next)
			}
		}
	}
	if len(named) != many {
		t.Errorf("%d breaks are named, of %d", len(named), many)
	}
}

func TestCheckJudgesAChangeToTheLawsThemselves(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	r.Write(laws.Path, "laws: nonsense\n")
	r.Commit("a law file nobody can read")
	r.Write(laws.Path, acmeLaws)
	says(t, check(t, r), "It breaks none of 3 laws anew.", "the change edits the laws")
	r.Commit("laws")
	r.Write(laws.Path, "# the same laws\n"+acmeLaws)
	if out := check(t, r); strings.Contains(out, "edits the laws") {
		t.Errorf("a comment is no change of the laws:\n%s", out)
	}
	r.Git("rm", "-q", "-f", laws.Path)
	says(t, check(t, r), "no laws to break", "Note: the change takes laws/caliper.yaml away")
}
