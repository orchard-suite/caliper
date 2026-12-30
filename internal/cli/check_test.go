package cli

import (
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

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
		"app/app.go uses example.com/far (go).\nIt would break 2 of 3 laws.\nIt would make no cycle.\n",
		"one-user: 1 new break\n  Only the web may use the far package.\n  from the decision ADR-7\n  fix: Ask the web for it.\n  break: app/app.go -> example.com/far\n",
		"apart: 1 new break\n", "  fix: Leave it out.\n")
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
