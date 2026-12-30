package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

// onPurpose is what this build finds another way than a release did, by that
// release's version: a line as the test prints it. A change that means to
// judge another way says so here, and its own release makes the entry idle.
var onPurpose = map[string][]string{
	// The gate holds a change to its plan.
	"0.0.20": {"now: error new caliper/plan web/web.go caliper/plan\t./web"},
}

// released builds the last release from its own commit, the one that wrote
// VERSION last. It needs this repository's history and no network.
func released(t *testing.T) (program, version string) {
	t.Helper()
	text, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	tell := func(dir, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Env = dir, append(git.Env(), "CGO_ENABLED=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if tell("../..", "git", "rev-parse", "--is-shallow-repository") == "true" {
		t.Fatal("this clone is too shallow to hold the last release: run git fetch --unshallow")
	}
	commit := tell("../..", "git", "log", "-1", "--format=%H", "--", "VERSION")
	dir := t.TempDir()
	code := filepath.Join(dir, "code.tar")
	tell("../..", "git", "archive", "--format=tar", "-o", code, commit, "go.mod", "go.sum", "cmd", "internal")
	tell(dir, "tar", "-xf", "code.tar")
	program = filepath.Join(dir, "caliper-released")
	tell(dir, "go", "build", "-trimpath", "-o", program, "./cmd/caliper")
	return program, strings.TrimSpace(string(text))
}

// The last release and this build judge the same change and agree, so no
// release changes what lands without saying so.
func TestTheLastReleaseJudgesAChangeTheSame(t *testing.T) {
	t.Parallel()
	program, version := released(t)
	// Every kind of rule, with breaks that are old, new, moved, and ended.
	text := strings.Replace(acmeLaws, "  far: example.com/far\n", "  far: example.com/far\n  pages: ./pages/...\n  react: react\n  std: 'unit:go-std:...'\n", 1) + `
- {name: round, says: No package uses itself., from: {decision: ADR-9}, fix: Cut it., no-cycles: [app, web, store]}
- {name: plain, says: The app needs little., from: {decision: ADR-10}, fix: Ask., part: app, uses-only: [web, store, std]}
- {name: drawn, says: Pages alone draw., from: {decision: ADR-11}, fix: Move it., part: react, used-only-by: pages}
- {name: capped, says: The store is quiet., from: {decision: ADR-12}, fix: Hush., part: store, never-uses: std, ceiling: 1}
`
	r, _, _ := acme(t)
	r.Write(laws.Path, text)
	r.Write("package.json", `{"name": "acme"}`)
	r.Write("lib/draw.ts", "import 'react'\n")
	r.Write("store/loud.go", goFile("store", "fmt", "os"))
	r.Commit("laws")
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")

	agree := func(what string, want int) {
		t.Helper()
		now, then := filepath.Join(t.TempDir(), "now"), filepath.Join(t.TempDir(), "then")
		code, _, stderr := run("gate", "--repo", r.Dir, "--sarif", now)
		if code != want {
			t.Fatalf("%s: this build answers %d, want %d: %s", what, code, want, stderr)
		}
		out, err := exec.Command(program, "gate", "--repo", r.Dir, "--sarif", then).CombinedOutput()
		was := 0
		if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
			was = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if was != exitOK && was != exitStopped {
			t.Fatalf("%s: %s answers %d: %s", what, version, was, out)
		}
		lines := func(file string) (all []string) {
			for _, f := range findings(t, file) {
				all = append(all, f.String()+" "+f.print())
			}
			return all
		}
		is, had := lines(now), lines(then)
		if len(is) == 0 {
			t.Errorf("%s: nothing is found, so the two agree on nothing", what)
		}
		var differ []string
		for _, line := range is {
			if !slices.Contains(had, line) {
				differ = append(differ, "now: "+line)
			}
		}
		for _, line := range had {
			if !slices.Contains(is, line) {
				differ = append(differ, "then: "+line)
			}
		}
		meant := onPurpose[version]
		differ = slices.DeleteFunc(differ, func(line string) bool { return slices.Contains(meant, line) })
		if len(differ) > 0 || was != code && len(meant) == 0 {
			t.Errorf("%s: this build exits %d and release %s exits %d, and they differ on\n%s\nIf that is meant, say so in onPurpose.",
				what, code, version, was, strings.Join(differ, "\n"))
		}
	}
	agree("over a ceiling", exitStopped)
	r.Write("store/loud.go", goFile("store", "fmt"))
	r.Move("lib/draw.ts", "lib/paint.ts")
	agree("a rename and a fix", exitOK)
	r.Write("app/app.go", goFile("app", module+"web", "example.com/far", "example.com/other"))
	r.Write("app/app_test.go", goFile("app", "example.com/far"))
	r.Write("lib/more.ts", "import 'react'\n")
	r.Write("web/web.go", goFile("web", module+"store", module+"app"))
	agree("a break of every rule", exitStopped)
	r.Write(laws.Path, strings.Replace(text, "never-uses: far", "never-uses: web", 1))
	agree("a law edited by the change it judges", exitStopped)

	r.Git("reset", "-q", "--hard")
	r.Git("clean", "-q", "-f", "-d")
	owner := gittest.Key(t)
	r.Trust(owner)
	signPlan(t, r, owner, plan(t, r, "--part", "./app", "--part", "./store"))
	r.Write("store/loud.go", goFile("store", "fmt"))
	r.Write("web/web.go", goFile("web", module+"store", "fmt"))
	agree("a change past its plan", exitStopped)
}
