package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/orchard-suite/caliper/internal/gittest"
)

// flawFinder stands in for Opengrep: each rule file it is handed finds each
// line that holds FLAW. It names a rule as Opengrep does, by its folder, and it
// is told to look away like Opengrep, so the scan must tell it not to.
const flawFinder = `#!/usr/bin/env python3
import json, os, sys
a = sys.argv[1:]
if a == ["--version"]:
    print("9.9.9"); sys.exit()
assert {"--disable-nosem", "--x-ignore-semgrepignore-files", "--no-git-ignore"} <= set(a), a
rules = a[a.index("--config") + 1]
found, slow = [], []
for base, _, names in os.walk(rules):
    for n in names:
        rule = ".".join([os.path.basename(rules)] + [p for p in os.path.relpath(base, rules).split("/") if p != "."] + [n[:-5]])
        assert "across" not in base or "--enable-interfile" in a
        for t in a[a.index("--") + 1:]:
            for top, _, files in os.walk(t) if os.path.isdir(t) else [(os.path.dirname(t), 0, [os.path.basename(t)])]:
                for f in files:
                    at = os.path.join(top, f)
                    for i, line in enumerate(open(at), 1):
                        if "SLOW" in line: slow.append({"type": "Timeout", "level": "warn", "path": at})
                        if "FLAW" in line:
                            found.append({"check_id": rule, "path": at, "start": {"line": i, "offset": i}, "end": {"offset": i + 1},
                                "extra": {"message": "a flaw", "metadata": {"category": "style" if "style" in n else "security"}}})
print(json.dumps({"results": found, "errors": slow}))
`

// aScan runs the script on a repository with that stand-in, settings of an
// organization, and open rules that are there already.
func aScan(t *testing.T, r *gittest.Repo) func(args ...string) (string, error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the image runs it on Linux")
	}
	dir := t.TempDir()
	put := func(name, text string, mode os.FileMode) {
		at := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	put("opengrep", flawFinder, 0o755)
	put("config/config.json", `{"open": {"from": "`+dir+`/nowhere", "commit": "pin", "folders": {"go": ["go"]}},
		"languages": {"go": ["*.go"], "shell": ["*.sh"]}, "skip": ["tests"], "seconds_a_rule": 1, "largest_file": 1000000,
		"off": {"open.go.noisy": "a false alarm"}}`, 0o644)
	put("config/rules/ours.yaml", "", 0o644)
	for _, name := range []string{"sql", "noisy", "style"} {
		put("cache/open-pin/go/"+name+".yaml", "", 0o644)
	}
	return func(args ...string) (string, error) {
		script, err := filepath.Abs("../../skills/security-review/scan.py")
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("python3", append([]string{script}, args...)...)
		cmd.Dir = r.Dir
		for _, e := range os.Environ() { // a landing runs this test in a git hook
			if !strings.HasPrefix(e, "GIT_") {
				cmd.Env = append(cmd.Env, e)
			}
		}
		cmd.Env = append(cmd.Env, "SCAN_CONFIG="+filepath.Join(dir, "config"), "SCAN_CACHE="+filepath.Join(dir, "cache"), "OPENGREP="+filepath.Join(dir, "opengrep"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
}

func TestTheScanLeavesWhatTheRulesFindAtACommit(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("go.mod", "module example.com/acme\n")
	r.Write("main.go", "package main\n\n// FLAW nosemgrep\n")
	r.Write("slow.go", "package main\n\n// SLOW\n")
	r.Write(".semgrepignore", "main.go\n")
	r.Write("bin/tool", "#!/usr/bin/env bash\n# FLAW\n") // its name says no language
	r.Write("tests/main.go", "package tests // FLAW\n")
	r.Write("laws/scan/across/flow.yaml", "")
	r.Commit("start")
	r.Write("edit.go", "package main // FLAW\n") // no commit holds it
	scan, out := aScan(t, r), filepath.Join(t.TempDir(), "out")
	said, err := scan("findings", out)
	if err != nil {
		t.Fatal(said)
	}
	says(t, said, "5 found in", "ran out of time on slow.go")
	text, err := os.ReadFile(filepath.Join(out, "opengrep.sarif"))
	if err != nil {
		t.Fatal(err)
	}
	says(t, string(text), `"name": "Opengrep"`, `"open.go.sql"`, `"house.ours"`, `"own-across.across.flow"`, `"uri": "bin/tool"`, `"uri": "main.go"`)
	lacks(t, string(text), "noisy", "style", "tests/main.go", "edit.go", "tool.sh")
	// A second scan answers the same from what was kept.
	if again, err := scan("findings", out); err != nil || !strings.Contains(again, "5 found in") {
		t.Errorf("again it says %v %s", err, again)
	}
	// What it leaves is what the push counts.
	r.Git("remote", "add", "origin", "https://github.com/acme/shop.git")
	t.Run("push", func(t *testing.T) {
		cmd := exec.Command("go", "run", "../../cmd/caliper", "push", "--print", "--repo", r.Dir)
		cmd.Env = append(os.Environ(), "CALIPER_FINDINGS="+out)
		pushed, err := cmd.Output()
		if err != nil || !strings.Contains(string(pushed), `"findings_total_read": 5`) {
			t.Errorf("%v %s", err, pushed)
		}
	})
}

func TestAScanThatCannotBeWholeFails(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("main.go", "package main\n")
	r.Commit("start")
	scan := aScan(t, r)
	if out, err := scan("findings"); err == nil {
		t.Errorf("it scans to nowhere: %s", out)
	}
	t.Run("no rules", func(t *testing.T) {
		cmd := exec.Command("python3", "../../skills/security-review/scan.py", "rules")
		cmd.Env = append(os.Environ(), "SCAN_CACHE="+t.TempDir(), "GIT_ALLOW_PROTOCOL=none")
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "the open rules are not in") {
			t.Errorf("%v %s", err, out)
		}
	})
}

// What is pinned in two places is one version, and the image carries the
// program its release built.
func TestTheImageHoldsWhatItsReleaseDid(t *testing.T) {
	read := func(name string) string {
		text, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	pin := func(text, pattern string) string {
		m := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("nothing is pinned by %s", pattern)
		}
		return m[1]
	}
	docker, graded := read("Dockerfile"), read("scripts/known-flaws.sh")
	if image, test := pin(docker, `OPENGREP_VERSION=(\S+)`), pin(graded, `scanner_version=(\S+)`); image != test {
		t.Errorf("the image scans with Opengrep %s, and the known flaws test scores %s", image, test)
	}
	if scan, test := pin(read("skills/security-review/scan.json"), `"commit": "(\w+)"`), pin(graded, `rules_commit=(\w+)`); scan != test {
		t.Errorf("the scan reads the open rules at %s, and the known flaws test at %s", scan, test)
	}
	var build struct {
		Jobs map[string]struct {
			Needs string
			Steps []struct{ With map[string]string }
		}
	}
	if err := yaml.Unmarshal([]byte(read(".github/workflows/build.yml")), &build); err != nil {
		t.Fatal(err)
	}
	image := build.Jobs["image"]
	if image.Needs != "cli" || len(image.Steps) != 1 || !strings.Contains(image.Steps[0].With["build-args"], "RELEASE=${{ inputs.tag }}") {
		t.Errorf("the image does not wait for the program it carries: %+v", image)
	}
	says(t, read(".github/workflows/released.yml"), "ghcr.io/orchard-suite/caliper:{version}\n")
}
