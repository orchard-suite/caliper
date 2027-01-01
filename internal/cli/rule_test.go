package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

const fixedQuery = `package store

const key = "hunter2-hunter2"

func Search(city string) { query("SELECT * FROM orders WHERE city = ?", city) }

func Order(id string) {
	query("SELECT * FROM orders WHERE id = ?", id)
}

func query(text string, args ...string) {}
`

var findingName = regexp.MustCompile(`name: (CWE-\d+-[0-9a-f]{12})\n`)

// fixedSystem is the reviewed system with its one flaw fixed in the last
// commit, and the name of the finding.
func fixedSystem(t *testing.T) (*gittest.Repo, string) {
	t.Helper()
	r := reviewedSystem(t)
	name := findingName.FindStringSubmatch(shown(t, r))
	if name == nil {
		t.Fatal("the review names no finding")
	}
	r.Write("store/store.go", fixedQuery)
	r.Commit("bind the city")
	return r, name[1]
}

// leavings writes what a scanner left of a tree outside the repository.
func leavings(t *testing.T, text string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "left.sarif")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func proves(r *gittest.Repo, finding, before, fix string, more ...string) (int, string, string) {
	return run(append([]string{"rule", "--repo", r.Dir, "--finding", finding, "--before-findings", before, "--fix-findings", fix,
		filepath.Join(r.Dir, "rules", "query.yaml")}, more...)...)
}

func TestARuleIsProvedOnTheFlawItCameFrom(t *testing.T) {
	t.Parallel()
	r, name := fixedSystem(t)
	r.Write("rules/query.yaml", "rules: [] # "+name+"\n")
	red, green := leavings(t, sarifOf(ran("Scan OSS", at("joined", "store/store.go", 5)))), leavings(t, sarifOf(ran("Scan OSS")))
	says(t, shown(t, r), "0 found, 1 unsure", "rule: none yet")

	code, out, stderr := proves(r, name, red, green)
	if code != exitOK {
		t.Fatalf("caliper rule = %d %s", code, stderr)
	}
	says(t, out, "rules/query.yaml is proved for "+name, "at store/store.go:5", "No law here holds what Scan OSS finds", "nothing-new-from: [Scan OSS]")
	r.Write(laws.Path, heldLaws)
	_, out, _ = proves(r, name, red, green)
	says(t, out, "A law here holds what Scan OSS finds")

	// The rule shows beside its finding, before and after someone reads the
	// code again.
	says(t, shown(t, r), "rule: rules/query.yaml")
	r.Commit("a rule and a law")
	first := spoken(t, r.Dir, found(), "main.go", "store/store.go")
	out = shown(t, r, "--claims", first)
	says(t, out, "1 fixed.\n", "fixed (1)", "name: "+name, "rule: rules/query.yaml")
	// The fix is taken back: the flaw is no longer fixed.
	text := strings.Replace(fixedQuery, `city = ?", city)`, `city = '" + city + "'")`, 1)
	r.Write("store/store.go", text)
	says(t, shown(t, r), "0 found, 1 unsure", "the code it was found in is back", "name: "+name)
	r.Write("store/store.go", fixedQuery)
	r.Write("rules/query.yaml", "rules: []\n")
	says(t, shown(t, r), "1 fixed, 1 with no scanner rule", "rule: none yet")
}

func TestARuleThatProvesNothingIsRefused(t *testing.T) {
	t.Parallel()
	r, name := fixedSystem(t)
	r.Write("rules/query.yaml", "rules: [] # "+name+"\n")
	flaw := at("joined", "store/store.go", 5)
	quiet := strings.TrimSuffix(at("joined", "store/store.go", 5), "}") + `, "suppressions": [{"kind": "inSource"}]}`
	doubt := func(says string) string {
		return fmt.Sprintf(`{"tool": {"driver": {"name": "Scan OSS"}}, "results": [], "invocations": [{"executionSuccessful": true, "toolExecutionNotifications": [{"message": {"text": %q}}]}]}`, says)
	}
	none := sarifOf(ran("Scan OSS"))
	for what, c := range map[string]struct{ before, fix, want string }{
		"misses the flaw":    {none, none, "before the fix it finds nothing, and the flaw is at store/store.go:5"},
		"finds another line": {sarifOf(ran("Scan OSS", at("joined", "store/store.go", 8))), none, "before the fix it finds store/store.go:8, and not the flaw"},
		"finds the fix":      {sarifOf(ran("Scan OSS", flaw)), sarifOf(ran("Scan OSS", flaw)), "on the fix it still finds store/store.go:5"},
		"finds other code":   {sarifOf(ran("Scan OSS", flaw)), sarifOf(ran("Scan OSS", at("joined", "idle/idle.go", 3))), "on the fix it still finds idle/idle.go:3"},
		"is kept quiet":      {sarifOf(ran("Scan OSS", flaw)), sarifOf(ran("Scan OSS", quiet)), "which fixes nothing"},
		"is not read there":  {sarifOf(ran("Scan OSS", flaw)), sarifOf(doubt("Syntax error at line store/store.go:5")), "could not read all of the code"},
		"is given up":        {sarifOf(ran("Scan OSS", flaw)), sarifOf(doubt("it took too long")), "gave up in 1 places"},
		"ran another tool":   {sarifOf(ran("Scan OSS", flaw)), sarifOf(ran("leaks")), "proved with one scanner"},
		"did not run":        {sarifOf(ran("Scan OSS", flaw)), sarifOf(), "0 scanners list"},
	} {
		code, out, stderr := proves(r, name, leavings(t, c.before), leavings(t, c.fix))
		if code != exitFailed || out != "" || !strings.Contains(stderr, c.want) {
			t.Errorf("a rule that %s: %d %s%s", what, code, out, stderr)
		}
	}
	red, green := leavings(t, sarifOf(ran("Scan OSS", flaw))), leavings(t, none)
	refused := func(what, want string, more ...string) {
		t.Helper()
		if code, out, stderr := proves(r, name, red, green, more...); code == exitOK || !strings.Contains(stderr, want) {
			t.Errorf("%s: %d %s%s", what, code, out, stderr)
		}
	}
	// A doubt about other code that was there before says nothing of the fix.
	same := sarifOf(strings.Replace(doubt("Syntax error at line idle/idle.go:1"), `"results": []`, `"results": [`+flaw+`]`, 1))
	if code, _, stderr := proves(r, name, leavings(t, same), leavings(t, sarifOf(doubt("Syntax error at line idle/idle.go:1")))); code != exitOK {
		t.Errorf("a doubt about other code: %s", stderr)
	}
	refused("the wrong fix", "is not the commit before its fix", "--before", "HEAD")
	refused("a place that is not there", "is no place in the code", "--place", "store/store.go:900")
	r.Write("rules/query.yaml", "rules: []\n")
	refused("a rule that names nothing", "does not name the finding it came from")
	r.Write(".gitignore", "rules/\n")
	refused("a rule git ignores", "git ignores it")
	if code, _, stderr := proves(r, "CWE-89-000000000000", red, green, "--shared"); code == exitOK || !strings.Contains(stderr, "no finding named") {
		t.Errorf("a finding nobody made: %d %s", code, stderr)
	}
	lacks(t, shown(t, r), "rule: rules")

	// A flaw someone else found goes by any name, and needs no review.
	r.Write("rules/query.yaml", "rules: [] # incident 52\n")
	if err := os.RemoveAll(filepath.Join(r.Dir, ".git", "caliper")); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := proves(r, "incident 52", red, green, "--place", "store/store.go:4-6", "--shared"); code != exitOK {
		t.Errorf("a flaw the reviewer did not find: %s", stderr)
	}
}

// A flaw may be fixed by a guard in front of it, with its own lines as they
// were. A guard that was there all along fixed nothing.
func TestAFlawAGuardFixedIsToldFromOneThatWasNone(t *testing.T) {
	t.Parallel()
	r := reviewedSystem(t)
	again := func(guard map[string]any) string {
		first := spoken(t, r.Dir, found(claimOf("The city is joined.", 89, "store/store.go", 5, ordersDoor, joins)), "main.go", "store/store.go")
		return shown(t, r, "--claims", first, "--verdicts", spoken(t, r.Dir, ruled(verdict("F1", "wrong", "It is stopped.", guard))))
	}
	name := findingName.FindStringSubmatch(shown(t, r))[1]
	text, err := os.ReadFile(filepath.Join(r.Dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	r.Write("main.go", string(text)+"\nfunc allowed(city string) bool { return len(city) < 3 }\n")
	r.Commit("ask first")
	out := again(stepOf("main.go", 13, "func allowed(city string) bool {"))
	says(t, out, "0 found, 0 unsure, and 0 proved wrong", "1 fixed, 1 with no scanner rule", "name: "+name)
	r.Write("main.go", string(text))
	r.Commit("ask no more")
	says(t, shown(t, r), "0 found, 1 unsure", "the code it was found in is back")

	r = reviewedSystem(t)
	r.Write("README.md", "# Acme\n")
	r.Commit("words")
	says(t, again(stepOf("main.go", 11, "func handle(path string, do func(string)) {}")), "1 proved wrong")
}

// The script is run whole, with a made-up scanner that flags a joined query.
func TestTheScriptProvesARuleOnBothCommits(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the made-up scanner is for a Unix shell")
	}
	r, name := fixedSystem(t)
	dir := t.TempDir()
	caliper := filepath.Join(dir, "caliper")
	if out, err := exec.Command("go", "build", "-o", caliper, "../../cmd/caliper").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	scanner := filepath.Join(dir, "opengrep")
	if err := os.WriteFile(scanner, []byte(`#!/bin/sh
what=$(sed -n 's/^find: //p' "$RULE")
[ -n "$what" ] || { echo "the rule says nothing to find" >&2; exit 2; }
printf '{"version": "2.1.0", "runs": [{"tool": {"driver": {"name": "Opengrep"}}, "results": ['
between=
[ -f .semgrepignore ] || grep -rnF "$what" store | while IFS=: read -r file line _; do
  printf '%s{"ruleId": "joined", "locations": [{"physicalLocation": {"artifactLocation": {"uri": "%s"}, "region": {"startLine": %s}}}]}' "$between" "$file" "$line"
  between=,
done
echo ']}]}'
`), 0o755); err != nil {
		t.Fatal(err)
	}
	start := func(args ...string) (string, error) {
		cmd := exec.Command("bash", append([]string{"../../skills/security-review/rule.sh", "--repo", r.Dir}, args...)...)
		for _, e := range os.Environ() { // a landing runs this test in a git hook
			if !strings.HasPrefix(e, "GIT_") {
				cmd.Env = append(cmd.Env, e)
			}
		}
		cmd.Env = append(cmd.Env, "CALIPER="+caliper, "OPENGREP="+scanner)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	rule := filepath.Join(r.Dir, "rules", "query.yaml")
	try := func(text, want string, works bool, more ...string) {
		t.Helper()
		r.Write("rules/query.yaml", text)
		out, err := start(append([]string{"--finding", name, rule}, more...)...)
		if (err == nil) != works || !strings.Contains(out, want) {
			t.Errorf("it says %v, and not %q\n%s", err, want, out)
		}
	}
	good := "# " + name + "\nfind: + city +\n"
	try(good, "is proved for "+name, true)
	try("# "+name+"\nfind: func Search\n", "on the fix it still finds store/store.go:5", false)
	try("# "+name+"\nfind: nowhere\n", "before the fix it finds nothing", false)
	try("# "+name+"\n", "the rule says nothing to find", false)
	try(good, "is proved for", true, "--scan", `"$OPENGREP" --other`)
	for _, args := range [][]string{nil, {"--finding", name}, {rule}, {"--finding", name, rule, "two"}, {"--finding", name, "--what", rule}, {"--finding", name, "nowhere.yaml"}, {"--finding", name, "--fix", "nowhere", rule}} {
		if out, err := start(args...); err == nil {
			t.Errorf("%v is taken\n%s", args, out)
		}
	}
	// A later commit that has the scanner pass the code over fixes nothing.
	r.Write(".semgrepignore", "store/\n")
	r.Commit("look away")
	try(good, "before the fix it finds nothing", false, "--before", "HEAD~2")
	if trees := r.Git("worktree", "list"); strings.Count(strings.TrimSpace(trees), "\n") != 0 {
		t.Errorf("it left a worktree: %s", trees)
	}
}
