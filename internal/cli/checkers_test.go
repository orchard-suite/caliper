package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
)

// mixed is a made-up repository of many languages, with no checker.
func mixed(t *testing.T) *gittest.Repo {
	t.Helper()
	r := gittest.New(t)
	r.Write(".gitignore", "out/\n")
	r.Write("go.mod", "module example.com/acme\n")
	r.Write("store/store.go", goFile("store"))
	r.Write("store/open.go", goFile("store"))
	for _, file := range []string{"web/cart.ts", "tools/a.py", "fast/a.rs", "site/a.cs", "infra/main.tf"} {
		r.Write(file, "\n")
	}
	r.Commit("start")
	return r
}

const firstRunLine = "No linter or scanner has reported here. Free ones that fit: golangci-lint, "

func TestAFirstRunNamesCheckersUntilOneReports(t *testing.T) {
	t.Setenv(findingsVar, "")
	r := mixed(t)
	s := agent(t)
	ask := func(shows bool, verb string, args ...string) {
		t.Helper()
		code, out, stderr := run(append([]string{verb, "--repo", r.Dir}, args...)...)
		if code != exitOK || strings.Contains(out, firstRunLine) != shows {
			t.Errorf("caliper %s %v = %d %q, and the line shows is not %t:\n%s", verb, args, code, stderr, shows, out)
		}
		if !shows {
			return
		}
		if !strings.Contains(out, "To add them: caliper checkers --repo "+quote(r.Dir)+"\n") {
			t.Errorf("caliper %s names no call to add them:\n%s", verb, out)
		}
		if got, ok := callTool(t, s, toolName(verb), map[string]any{"repo": r.Dir}); !ok || got != out {
			t.Errorf("the tool says\n%s\nand its command\n%s", got, out)
		}
	}
	for _, verb := range []string{"hot", "shape"} {
		ask(true, verb)
		ask(false, verb, "--from", "2")
		ask(false, verb, "--at", "HEAD")
	}
	ask(false, "shape", "--since", "HEAD")

	// Where checkers are brought, the file is not read, so a fault in it stops nothing.
	r.Write("out/lint.sarif", "cut off")
	t.Setenv(findingsVar, "out")
	ask(false, "hot")
	ask(false, "shape")
	if code, _, stderr := run("checkers", "--repo", r.Dir); code != exitFailed || !strings.Contains(stderr, "the findings reader") {
		t.Errorf("caliper checkers on a broken file = %d %q", code, stderr)
	}

	r.Write("out/lint.sarif", `{"version": "2.1.0", "runs": [{"tool": {"driver": {"name": "golangci-lint"}}, "results": []}]}`)
	_, note, _ := run("keep", "--repo", r.Dir)
	r.Git("notes", "--ref", "refs/notes/caliper", "add", "-m", note, "HEAD")
	t.Setenv(findingsVar, "")
	r.Write("store/more.go", goFile("store"))
	ask(false, "hot")
	ask(false, "shape")
	_, out, _ := run("checkers", "--repo", r.Dir)
	says(t, out, "Reported here: golangci-lint.\n", "\ngolangci-lint: unchecked errors, suspicious code, and unused code (has reported)\n")
}

// A kept note that does not read never stops an answer that did not need it.
func TestABrokenNoteCostsOnlyTheHint(t *testing.T) {
	r := mixed(t)
	r.Git("notes", "--ref", "refs/notes/caliper", "add", "-m", "cut off", "HEAD")
	t.Setenv(findingsVar, "")
	records := t.TempDir()
	record := `{"version": 1, "root": "github/acme/infra", "environment": "prod", "links": []}`
	if err := os.WriteFile(filepath.Join(records, "links.json"), []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(plansVar, records)
	for _, verb := range []string{"hot", "shape"} {
		code, out, stderr := run(verb, "--repo", r.Dir)
		if code != exitOK || strings.Contains(out, firstRunLine) {
			t.Errorf("caliper %s = %d %q\n%s", verb, code, stderr, out)
		}
	}
}

func TestCheckersSaysHowToAddEach(t *testing.T) {
	t.Parallel()
	r := mixed(t)
	args := []string{"checkers", "--repo", r.Dir}
	var all string
	for args != nil {
		code, out, stderr := run(args...)
		if code != exitOK || len(out) > answerLimit {
			t.Fatalf("caliper %v = %d, %d bytes, %q", args, code, len(out), stderr)
		}
		all += out
		args = nil
		if _, more, found := strings.Cut(out, "\nmore: caliper "); found {
			args = strings.Fields(more)
		}
	}
	says(t, all, "Free checkers that fit ", ": 12. Each writes SARIF", "No linter or scanner has reported here.\n", fetchKept, findingsVar+"=out ", "nothing-new-from", "Caliper ships no rule",
		"\ngolangci-lint: unchecked errors, suspicious code, and unused code\n  fits: Go\n  run: golangci-lint run ", "\n  fits: any repository\n")
	titles := regexp.MustCompile(`(?m)^(\S.*): .*\n  fits: `).FindAllStringSubmatch(all, -1)
	if len(titles) != 12 {
		t.Errorf("the pages name %d checkers:\n%s", len(titles), all)
	}
	if _, out, _ := run("checkers", "--repo", r.Dir, "--from", "12"); strings.Count(out, "\n  fits: ") != 1 || !strings.Contains(out, "\ngitleaks: ") {
		t.Errorf("from the last checker, caliper checkers says:\n%s", out)
	}
	if code, _, stderr := run("checkers", "--repo", r.Dir, "--from", "13"); code != exitUsage || !strings.Contains(stderr, "--from 13") {
		t.Errorf("a checker past the last = %d %q", code, stderr)
	}
}
