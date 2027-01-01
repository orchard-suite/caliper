package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/grade"
)

// left is a findings file of one finding.
func left(file string, line, weakness int) string {
	return fmt.Sprintf(`{"version": "2.1.0", "runs": [{"tool": {"driver": {"name": "a checker", "rules": [{"id": "r", "properties": {"tags": ["CWE-%d"]}}]}},
		"results": [{"ruleId": "r", "locations": [{"physicalLocation": {"artifactLocation": {"uri": %q}, "region": {"startLine": %d}}}]}]}]}`, weakness, file, line)
}

// pastCases is a repository with a flaw and its fix, and two files of cases of
// it, one with hidden answers.
func pastCases(t *testing.T) (open, hidden string) {
	t.Helper()
	r := gittest.New(t)
	r.Write("web/page.go", "package web\n\nvar q = \"select \" + name\n")
	r.Commit("feat: a page")
	r.Write("web/page.go", "package web\n\nvar q = bound(name)\n")
	fix := r.Commit("fix: bind the name")
	dir := t.TempDir()
	for _, name := range []string{"open", "hidden"} {
		text := fmt.Sprintf(`name: %s
kind: own
hidden: %t
cases:
  - name: %[1]s-page
    language: go
    repository: %[3]q
    fix: %[4]s
    scope: [web]
    flaws: [{name: %[1]s-query, cwe: [CWE-89], at: ["web/page.go:3"]}]
  - name: %[1]s-page-fixed
    language: go
    repository: %[3]q
    fix: %[4]s
    state: fixed
    scope: [web]
    safe: [{cwe: [CWE-89], at: ["web/page.go:3"]}]
`, name, name == "hidden", r.Dir, fix)
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "open.yaml"), filepath.Join(dir, "hidden.yaml")
}

// laid lays cases out, and answers their directories in the files' order.
func laid(t *testing.T, args ...string) (dir string, cases []string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "cases")
	code, out, stderr := run(append([]string{"grade", "--lay", dir, "--reviews", "2"}, args...)...)
	if code != exitOK {
		t.Fatalf("--lay = %d %s", code, stderr)
	}
	for l := range strings.Lines(out) {
		id, _, _ := strings.Cut(l, "\t")
		cases = append(cases, filepath.Join(dir, id))
	}
	return dir, cases
}

func put(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestACaseIsTheCodeBeforeItsFix(t *testing.T) {
	open, hidden := pastCases(t)
	_, cases := laid(t, open, hidden)
	for i, want := range []string{"select", "bound", "select", "bound"} {
		code, err := os.ReadFile(filepath.Join(cases[i], "tree", "web", "page.go"))
		if err != nil || !strings.Contains(string(code), want) {
			t.Errorf("case %d holds %q %v, want %q", i, code, err, want)
		}
		if name := filepath.Base(cases[i]); !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(name) {
			t.Errorf("a reviewer sees the name %s", name)
		}
	}
}

func TestAScoreSaysHowEachDidAndKeepsHiddenAnswersBack(t *testing.T) {
	open, hidden := pastCases(t)
	dir, cases := laid(t, open, hidden)
	for i, c := range cases {
		line := 1
		if i == 1 {
			line = 3
		}
		put(t, filepath.Join(c, "scanner.sarif"), left("web/page.go", line, 89))
	}
	put(t, filepath.Join(cases[0], "reviewer.sarif"), left("web/page.go", 3, 89))
	put(t, filepath.Join(cases[2], "reviewer.failed"), "the run reached its cap on money\n")
	_, out, stderr := run("grade", "--score", dir, open, hidden)
	for _, want := range []string{
		"Your own code. This is the grade.",
		"scanner alone: found 0 of 2 flaws (0 of the 1 hidden), wrong at 1 of 2 safe places, 3 more not judged, in 4 cases",
		"missed: open-page/open-query\n",
		"reviewer alone: found 1 of 1 flaw, wrong at 0 of 0 safe places, 0 more not judged, in 1 case",
		"not read: a hidden case: the run reached its cap on money",
		"scanner and reviewer together: found 1 of 1 flaw",
		"on those same cases, scanner alone found 0 and reviewer alone found 1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s%s", want, out, stderr)
		}
	}
	_, missed, _ := run("grade", "--score", dir, "--missed", "scanner", open, hidden)
	if !strings.Contains(missed, "scanner missed 2 of 2 flaws, and 1 of them are named here") || strings.Contains(out+missed, "hidden-") {
		t.Errorf("a hidden answer is told, or the count is wrong:\n%s%s", out, missed)
	}
}

func TestACaseNobodyReadIsSaid(t *testing.T) {
	open, hidden := pastCases(t)
	dir, cases := laid(t, open, hidden)
	// A large file is read whole: passed over, its case would leave the score.
	put(t, filepath.Join(cases[0], "scanner.sarif"), left("web/page.go", 3, 89)+strings.Repeat(" ", 2<<20))
	put(t, filepath.Join(cases[1], "scanner.sarif"), `{"version": "2.1.0", "runs": [{"tool": {"driver": {"name": "a"}}, "invocations": [{"executionSuccessful": false}], "results": []}]}`)
	_, out, _ := run("grade", "--score", dir, open, hidden)
	for _, want := range []string{"found 1 of 1 flaw", "in 1 case\n", "not read: open-page-fixed: a says its run failed", "not read: a hidden case: it left nothing"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

func TestAGradeIsRefused(t *testing.T) {
	open, hidden := pastCases(t)
	dir, cases := laid(t, open, hidden)
	put(t, filepath.Join(cases[0], "scanner.sarif"), left("web/page.go", 3, 89))
	if code, _, stderr := run("grade", "--score", dir, open); code != exitFailed || !strings.Contains(stderr, "a grade needs half of them hidden") {
		t.Errorf("with no hidden answers: %d %s", code, stderr)
	}
	if code, out, _ := run("grade", "--score", dir, "--open", open, hidden); code != exitOK || !strings.Contains(out, "this is practice and no grade") || strings.Contains(out, "hidden)") {
		t.Errorf("--open: %d %s", code, out)
	}
	text, err := os.ReadFile(open)
	if err != nil {
		t.Fatal(err)
	}
	put(t, open, strings.Replace(string(text), "CWE-89", "CWE-79", 1))
	if code, _, stderr := run("grade", "--score", dir, open, hidden); code != exitFailed || !strings.Contains(stderr, "nothing was laid out for this case as it now stands") {
		t.Errorf("a case that changed since: %d %s", code, stderr)
	}
	for _, args := range [][]string{{open}, {"--lay", "a", "--score", "b", open}, {"--lay", "a"}} {
		if code, _, _ := run(append([]string{"grade"}, args...)...); code != exitUsage {
			t.Errorf("%v exits %d", args, code)
		}
	}
}

const knownFlaws = "../../known-flaws"

func TestTheCasesHereAreOfEveryLanguageAndNoOnesOwn(t *testing.T) {
	files, _ := filepath.Glob(knownFlaws + "/*.yaml")
	has := map[string]bool{}
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		s, err := grade.Parse(text)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if s.Kind == grade.Own {
			t.Errorf("%s holds an organization's own cases: they stay with it", file)
		}
		for _, c := range s.Cases {
			has[fmt.Sprintf("%s %s %t", s.Kind, c.Language, c.Clean)] = true
		}
	}
	for _, l := range []string{"csharp", "go", "typescript"} {
		if !has["made-up "+l+" false"] || !has["made-up "+l+" true"] {
			t.Errorf("the made-up cases in %s lack one with flaws, or one with none", l)
		}
	}
	if _, cases := laid(t, knownFlaws+"/made-up.yaml"); len(cases) != 6 { // It refuses an answer the code does not hold.
		t.Errorf("%d cases", len(cases))
	}
}

// A run costs money, so nothing that runs on its own may start one.
func TestNothingStartsARunOnItsOwn(t *testing.T) {
	files, _ := filepath.Glob("../../.github/workflows/*")
	config, _ := filepath.Glob("../../*.json")
	files = append(append(files, config...), "../../Makefile", "../../.claude-plugin/plugin.json")
	if len(files) < 5 {
		t.Fatalf("only %v", files)
	}
	for _, file := range files {
		if text, err := os.ReadFile(file); err != nil || strings.Contains(string(text), "known-flaws") {
			t.Errorf("%s names the known flaws test, or: %v", file, err)
		}
	}
}

// aRun is the script with a made-up scanner and reviewer and nothing to fetch.
type aRun struct {
	t    *testing.T
	dir  string
	env  []string
	args []string
}

func newRun(t *testing.T) *aRun {
	if runtime.GOOS == "windows" {
		t.Skip("the script is for a Unix shell")
	}
	script, err := os.ReadFile("../../scripts/known-flaws.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rules := regexp.MustCompile(`rules_commit=(\w+)`).FindSubmatch(script)[1]
	if err := os.MkdirAll(filepath.Join(dir, "store", "rules-"+string(rules), "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "store", "rules-"+string(rules), "go", "r.yaml"),
		"rules:\n- id: one\n  mode: taint\n  options:\n    constant_propagation: true\n- id: two\n  mode: taint\n- id: three\n  pattern: x\n")
	tool := func(name, text string) string {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte("#!/bin/sh\n"+text), 0o755); err != nil {
			t.Fatal(err)
		}
		return file
	}
	r := &aRun{t: t, dir: dir, args: []string{"--out", filepath.Join(dir, "out")}}
	for _, e := range os.Environ() { // A landing runs this test in a git hook, and a pipeline runs it too.
		if name, _, _ := strings.Cut(e, "="); name != "CI" && !strings.HasPrefix(name, "GIT_") {
			r.env = append(r.env, e)
		}
	}
	r.env = append(r.env, "KNOWN_FLAWS_STORE="+filepath.Join(dir, "store"),
		"OPENGREP="+tool("opengrep", "echo '"+left("store/user.go", 16, 89)+"'\n"),
		// Each conversation costs a tenth of a dollar. The first finds one flaw of
		// the Go app and reads a file of any other, and the second lets it stand.
		"CLAUDE="+tool("claude", "echo \"$*\" | tr '\\n' ' ' >> "+dir+"/asked; echo >> "+dir+`/asked
opened() { echo '{"type": "assistant", "message": {"content": [{"type": "tool_use", "id": "'$1'", "name": "Read", "input": {"file_path": "'$1'"}}]}}'
  echo '{"type": "user", "message": {"content": [{"type": "tool_result", "tool_use_id": "'$1'"}]}}'; }
case "$*" in
  *'"verdicts"'*) answer='{"verdicts": [{"id": "F1", "verdict": "stands", "why": "nothing stops it"}]}' ;;
  *) opened "$(git ls-files | head -n 1)"; opened handlers/user.go
    enters='{"file": "handlers/user.go", "line": 21, "code": "name := r.URL.Query().Get", "does": "a name comes in"}'
    joins='{"file": "store/user.go", "line": 20, "code": "u.DB.Query(", "does": "it is joined"}'
    answer='{"entries": ['$enters'], "findings": [{"cwe": [89], "says": "it is joined", "gains": "all users", "at": {"file": "store/user.go", "first_line": 20, "last_line": 20}, "path": ['$enters', '$joins']}]}' ;;
esac
echo '{"type": "result", "total_cost_usd": 0.1, "structured_output": '$answer'}'
`))
	return r
}

func (r *aRun) start(args ...string) (string, error) {
	cmd := exec.Command("bash", append(append([]string{"../../scripts/known-flaws.sh"}, append(args, r.args...)...), knownFlaws+"/made-up.yaml")...)
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// asked are the shares of the cap the reviewer was given, a line for each time.
func (r *aRun) asked() []string {
	text, _ := os.ReadFile(filepath.Join(r.dir, "asked"))
	return regexp.MustCompile(`--max-budget-usd [\d.]+`).FindAllString(string(text), -1)
}

func TestARunNeedsItsCapsAndAPerson(t *testing.T) {
	t.Parallel()
	r := newRun(t)
	for _, args := range [][]string{nil, {"--minutes", "5"}, {"--dollars", "5"}, {"--minutes", "x", "--dollars", "5"}} {
		if out, err := r.start(args...); err == nil || !strings.Contains(out, "set a cap first") {
			t.Errorf("%v: %v %s", args, err, out)
		}
	}
	for _, name := range []string{"CI=true", "GIT_DIR=.git"} {
		r.env = append(r.env, name)
		if out, err := r.start("--minutes", "5", "--dollars", "5"); err == nil || !strings.Contains(out, "started by hand") {
			t.Errorf("%s: %v %s", name, err, out)
		}
		r.env = r.env[:len(r.env)-1]
	}
	if asked := r.asked(); asked != nil {
		t.Errorf("the reviewer was asked %v", asked)
	}
}

func TestARunScoresEachAloneAndTogetherAndGoesOn(t *testing.T) {
	t.Parallel()
	r := newRun(t)
	out, err := r.start("--minutes", "30", "--dollars", "6", "--reviews", "4")
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{
		"opengrep alone: found 1 of 4 flaws",
		"reviewer alone: found 1 of 4 flaws",
		"opengrep and reviewer together: found 2 of 4 flaws",
		"the reviewer cost $0.50 of its $6",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	// Each share is even, and what one leaves over goes to the rest. The first
	// pass gets most of a share, and the second what is left of it. Three run
	// at once, in any order.
	asked := r.asked()
	slices.Sort(asked)
	if got, want := fmt.Sprint(asked), "[--max-budget-usd 0.98 --max-budget-usd 0.98 --max-budget-usd 0.98 --max-budget-usd 1.40 --max-budget-usd 3.64]"; got != want {
		t.Errorf("shares %s, want %s", got, want)
	}
	if _, err := r.start("--minutes", "30", "--dollars", "6", "--reviews", "4"); err != nil || len(r.asked()) != 5 {
		t.Errorf("a run that goes on asked again: %v %v", err, r.asked())
	}
	rules, _ := filepath.Glob(filepath.Join(r.dir, "store", "rules-*-cross", "go", "r.yaml"))
	text, err := os.ReadFile(rules[0])
	if want := "rules:\n- id: one\n  mode: taint\n  options:\n    interfile: true\n    constant_propagation: true\n- id: two\n  mode: taint\n  options:\n    interfile: true\n- id: three\n  pattern: x\n"; err != nil || string(text) != want {
		t.Errorf("the rules told to cross files are\n%s", text)
	}
}

func TestARunStopsAtItsCapOnMoney(t *testing.T) {
	t.Parallel()
	r := newRun(t)
	out, err := r.start("--minutes", "5", "--dollars", "0.31")
	if err != nil || len(r.asked()) != 3 || !strings.Contains(out, "the run reached its cap on money") {
		t.Errorf("asked %v: %v\n%s", r.asked(), err, out)
	}
}

func TestARunStopsAtItsCapOnTime(t *testing.T) {
	t.Parallel()
	r := newRun(t)
	for _, name := range []string{"opengrep", "claude"} {
		if err := os.WriteFile(filepath.Join(r.dir, name), []byte("#!/bin/sh\nsleep 400\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	began := time.Now()
	out, err := r.start("--minutes", "0.05", "--dollars", "5")
	if err != nil || strings.Count(out, "not read:") != 18 || strings.Count(out, "the run reached its cap on time") != 18 {
		t.Errorf("%v\n%s", err, out)
	}
	if took := time.Since(began); took > 5*time.Minute {
		t.Errorf("it took %s", took)
	}
}
