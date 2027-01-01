package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

const reviewScript = "../../skills/security-review/review.sh"

// openSystem is a small system: two doors, one of which joins what it is given into
// a query, a package nothing uses, and a key written in the code.
func openSystem(t *testing.T) *gittest.Repo {
	t.Helper()
	r := gittest.New(t)
	r.Write("go.mod", "module example.com/acme\n")
	r.Write("main.go", `package main

import "example.com/acme/store"

func main() {
	handle("/orders", func(city string) { store.Search(city) })
	handle("/order", func(id string) { store.Order(id) })
}

func handle(path string, do func(string)) {}
`)
	r.Write("store/store.go", `package store

const key = "hunter2-hunter2"

func Search(city string) { query("SELECT * FROM orders WHERE city = '" + city + "'") }

func Order(id string) {
	query("SELECT * FROM orders WHERE id = ?", id)
}

func query(text string, args ...string) {}
`)
	r.Write("idle/idle.go", "package idle\n\nfunc Idle() {}\n")
	r.Commit("start")
	return r
}

func stepOf(file string, line int, code string) map[string]any {
	return map[string]any{"file": file, "line": line, "code": code, "does": "the value goes on"}
}

func claimOf(says string, weakness int, file string, line int, path ...map[string]any) map[string]any {
	return map[string]any{"cwe": []int{weakness}, "says": says, "gains": "A stranger reads every order.",
		"at": map[string]any{"file": file, "first_line": line, "last_line": line}, "path": path}
}

var (
	ordersDoor = stepOf("main.go", 6, `handle("/orders", func(city string) { store.Search(city) })`)
	orderDoor  = stepOf("main.go", 7, `handle("/order", func(id string) { store.Order(id) })`)
	joins      = stepOf("store/store.go", 5, `query("SELECT * FROM orders WHERE city = '" + city + "'")`)
	binds      = stepOf("store/store.go", 8, `query("SELECT * FROM orders WHERE id = ?", id)`)
)

// spoken writes the transcript of a conversation that opened some files and gave
// an answer.
func spoken(t *testing.T, dir string, answer map[string]any, opened ...string) string {
	t.Helper()
	lines := []any{map[string]any{"type": "system", "subtype": "init", "model": "a-model"}}
	for i, file := range opened {
		id := fmt.Sprint("call", i)
		lines = append(lines,
			map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Read", "input": map[string]any{"file_path": filepath.Join(dir, file)}}}}},
			map[string]any{"type": "user", "message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": "text"}}}})
	}
	lines = append(lines, map[string]any{"type": "result", "subtype": "success", "total_cost_usd": 0.1, "structured_output": answer})
	var b strings.Builder
	for _, l := range lines {
		text, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(append(text, '\n'))
	}
	file := filepath.Join(t.TempDir(), "said.jsonl")
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func found(claims ...map[string]any) map[string]any {
	if claims == nil {
		claims = []map[string]any{}
	}
	return map[string]any{"entries": []any{ordersDoor, orderDoor}, "findings": claims}
}

func ruled(verdicts ...map[string]any) map[string]any { return map[string]any{"verdicts": verdicts} }

func verdict(id, word, why string, guard map[string]any) map[string]any {
	v := map[string]any{"id": id, "verdict": word, "why": why}
	if guard != nil {
		v["guard"] = guard
	}
	return v
}

func shown(t *testing.T, r *gittest.Repo, args ...string) string {
	t.Helper()
	code, out, stderr := run(append([]string{"review", "--repo", r.Dir}, args...)...)
	if code != exitOK {
		t.Fatalf("caliper review %v = %d %s", args, code, stderr)
	}
	return out
}

func lacks(t *testing.T, text string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(text, u) {
			t.Errorf("it says %q:\n%s", u, text)
		}
	}
}

// reviewedSystem is that system with its one flaw found.
func reviewedSystem(t *testing.T) *gittest.Repo {
	t.Helper()
	r := openSystem(t)
	first := spoken(t, r.Dir, found(claimOf("The city is joined into the query.", 89, "store/store.go", 5, ordersDoor, joins)), "main.go", "store/store.go")
	shown(t, r, "--claims", first, "--verdicts", spoken(t, r.Dir, ruled(verdict("F1", "stands", "Nothing stops it.", nil))))
	return r
}

func TestAClaimTheCodeDoesNotBearOutReachesNobody(t *testing.T) {
	t.Parallel()
	r := openSystem(t)
	late := stepOf("store/store.go", 9, joins["code"].(string)) // four lines off
	first := spoken(t, r.Dir, found(
		claimOf("The city is joined into the query.", 89, "store/store.go", 5, ordersDoor, late),
		claimOf("WRONG no path.", 89, "store/store.go", 5),
		claimOf("WRONG made up code.", 89, "store/store.go", 5, ordersDoor, stepOf("store/store.go", 5, "exec(city)")),
		claimOf("WRONG made up file.", 89, "store/store.go", 5, ordersDoor, stepOf("store/gone.go", 5, "query(city)")),
		claimOf("WRONG no entry point.", 89, "store/store.go", 5, joins),
		claimOf("WRONG far from its path.", 89, "idle/idle.go", 3, ordersDoor, joins),
		claimOf("WRONG no such lines.", 89, "store/store.go", 900, ordersDoor, joins),
		claimOf("WRONG no weakness.", 0, "store/store.go", 5, ordersDoor, joins),
	), "main.go", "store/store.go")
	questions := filepath.Join(t.TempDir(), "ask.json")
	if got := shown(t, r, "--claims", first, "--ask", questions); strings.TrimSpace(got) != "1" {
		t.Errorf("it asks of %s claims, want 1", got)
	}
	asked, err := os.ReadFile(questions)
	if err != nil {
		t.Fatal(err)
	}
	says(t, string(asked), `"F1"`, `"line": 5`, "city = '")
	lacks(t, string(asked), "WRONG")
	lacks(t, shown(t, r), "joined into the query") // asking keeps nothing

	out := shown(t, r, "--claims", first, "--verdicts", spoken(t, r.Dir, ruled(verdict("F1", "stands", "Nothing stops it.", nil))))
	says(t, out, "1 found, 0 unsure, and 0 proved wrong. Requests enter at 2 places it read.", "left out 7 claims",
		"path: main.go:6 > store/store.go:5", "It stops no change.")
	lacks(t, out, "WRONG")
}

func TestTheSecondPassSettlesAClaimOnlyWithProof(t *testing.T) {
	t.Parallel()
	r := openSystem(t)
	one := func(says string) map[string]any {
		return claimOf(says, 89, "store/store.go", 8, orderDoor, binds)
	}
	first := spoken(t, r.Dir, found(one("Stands."), one("Has a guard."), one("Has no guard."), one("Has a made up guard."), one("Is open."), one("Is left out.")), "main.go", "store/store.go")
	out := shown(t, r, "--claims", first, "--verdicts", spoken(t, r.Dir, ruled(
		verdict("F1", "stands", "Followed to its end.", nil),
		verdict("F2", "wrong", "The value is bound.", binds),
		verdict("F3", "wrong", "It seems fine.", nil),
		verdict("F4", "wrong", "It is checked.", stepOf("main.go", 7, "if !allowed(id) {")),
		verdict("F5", "unsure", "Who may reach the door is set elsewhere.", nil),
	)))
	says(t, out, "1 found, 4 unsure, and 1 proved wrong", "unsure: Who may reach the door is set elsewhere.", "unsure: no second pass settled it",
		"named no guard: It seems fine.", "the guard it names is not in the code", "guard: store/store.go:8 The value is bound.")

	// With no second pass, nothing is found and nothing is clear.
	says(t, shown(t, openSystem(t), "--claims", first2(t)), "0 found, 1 unsure")
}

func first2(t *testing.T) string {
	t.Helper()
	return spoken(t, ".", found(claimOf("The city is joined.", 89, "store/store.go", 5, ordersDoor, joins)), "main.go")
}

func TestAPartNobodyReadSaysSo(t *testing.T) {
	t.Parallel()
	r := openSystem(t)
	out := shown(t, r)
	says(t, out, "It has read nothing here, so what it would find is not known.", "example.com/acme/store  not read")
	if got := shown(t, r, "--due"); got != ".\n" {
		t.Errorf("with no review, %q is due, want all", got)
	}
	r = reviewedSystem(t)
	says(t, shown(t, r), "example.com/acme/store  read 1 of 1 file, last at "+r.Git("rev-parse", "HEAD")[:12], "example.com/acme/idle  not read",
		"main.go:6  the value goes on")
}

func TestAChangeToWhereRequestsEnterMakesAReviewDue(t *testing.T) {
	t.Parallel()
	r := reviewedSystem(t)
	if got := shown(t, r, "--due"); got != "" {
		t.Errorf("with no change, %q is due", got)
	}
	r.Write("README.md", "# Acme\n")
	r.Commit("words")
	if got := shown(t, r, "--due"); got != "" {
		t.Errorf("after a change to no code, %q is due", got)
	}
	code, out, _ := run("check", "--repo", r.Dir)
	if code != exitOK {
		t.Fatal(out)
	}
	lacks(t, out, "a security review is due")

	r.Write("store/store.go", "package store\n\nfunc Search(city string) { find(city) }\n\nfunc Order(id string) {}\n\nfunc find(city string) {}\n")
	r.Write("web/hook.go", "package web\n\nfunc Hook() {}\n")
	r.Commit("search another way, and a new door")
	if got := shown(t, r, "--due"); got != "main.go\nstore/store.go\nweb/hook.go\n" {
		t.Errorf("due is %q", got)
	}
	_, out, _ = run("check", "--repo", r.Dir)
	says(t, out, "a security review is due", "main.go", "web/hook.go")
	// The flaw may be mended. Nobody looked, so it is neither found nor gone.
	says(t, shown(t, r), "0 found, 1 unsure", "the code on its path changed since it was read", "1 changed since")

	first := spoken(t, r.Dir, found(), "main.go", "store/store.go", "web/hook.go")
	says(t, shown(t, r, "--claims", first), "0 found, 0 unsure", "1 fixed, 1 with no scanner rule to stop its return", "rule: none yet")
	if got := shown(t, r, "--due"); got != "" {
		t.Errorf("after the review, %q is due", got)
	}
}

func TestAFindingStandsUntilItIsProvedWrong(t *testing.T) {
	t.Parallel()
	r := reviewedSystem(t)
	// It follows its code to another line.
	text, err := os.ReadFile(filepath.Join(r.Dir, "store", "store.go"))
	if err != nil {
		t.Fatal(err)
	}
	r.Write("store/store.go", strings.Replace(string(text), "package store\n", "// Package store keeps orders.\n//\n// It is small.\npackage store\n", 1))
	r.Commit("say what it is")
	says(t, shown(t, r), "1 found", "store/store.go:8", "main.go:6 > store/store.go:8")
	// A review that reads the file and misses the flaw does not end it.
	out := shown(t, r, "--claims", spoken(t, r.Dir, found(), "main.go", "store/store.go"))
	says(t, out, "0 found, 1 unsure", "no second pass settled it")
}

func TestAReviewNamesWhereASecretSitsAndNotWhatItIs(t *testing.T) {
	t.Parallel()
	r := openSystem(t)
	first := spoken(t, r.Dir, found(claimOf("The key hunter2-hunter2 is in the code.", 798, "store/store.go", 3,
		ordersDoor, stepOf("store/store.go", 3, `const key = "hunter2-hunter2"`))), "main.go", "store/store.go")
	file := filepath.Join(t.TempDir(), "out", "review.sarif")
	out := shown(t, r, "--claims", first, "--sarif", file, "--verdicts",
		spoken(t, r.Dir, ruled(verdict("F1", "stands", "hunter2-hunter2 is the live key.", nil))))
	says(t, out, "CWE-798 store/store.go:3  The key (a value left out) is in the code.")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	says(t, string(text), `"caliper-reviewer"`, `"CWE-798"`, `"codeFlows"`)
	lacks(t, out+string(text), "hunter2")
}

func TestAReviewThatWasCutOffKeepsNothing(t *testing.T) {
	t.Parallel()
	r := openSystem(t)
	for name, text := range map[string]string{
		"no answer":        `{"type": "result", "subtype": "error_max_budget_usd", "total_cost_usd": 1}`,
		"nothing":          "",
		"opened no file":   `{"type": "result", "structured_output": {"entries": [], "findings": []}}`,
		"is no transcript": "hello",
	} {
		file := filepath.Join(t.TempDir(), "said.jsonl")
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if code, out, _ := run("review", "--repo", r.Dir, "--claims", file); code != exitFailed {
			t.Errorf("%s: %d %s", name, code, out)
		}
	}
	says(t, shown(t, r), "It has read nothing here")
	r.Write("main.go", "package main\n")
	if code, _, stderr := run("review", "--repo", r.Dir, "--claims", first2(t)); code != exitFailed || !strings.Contains(stderr, "holds edits") {
		t.Errorf("over edits it says %d %q", code, stderr)
	}
	for _, args := range [][]string{{"--ask", "x"}, {"--verdicts", "x"}, {"--due", "--sarif", "x"}, {"--claims", "x", "--ask", "y", "--verdicts", "z"}} {
		if code, _, _ := run(append([]string{"review", "--repo", r.Dir}, args...)...); code != exitUsage {
			t.Errorf("%v = %d, want a refusal", args, code)
		}
	}
}

// What the reviewer finds can stop no change: no law may name it, and the gate
// passes with its findings in hand.
func TestTheReviewerStopsNoChange(t *testing.T) {
	t.Parallel()
	r, _ := scanned(t, heldLaws)
	scan(r, at("eval", "web/cart.js", 3), at("eval", "web/cart.js", 9))
	r.Write("out/review.sarif", sarifOf(ran("caliper-reviewer", at("CWE-89", "web/pay.js", 1))))
	gate(t, r, exitOK)
	if code, _, stderr := run("laws", "--repo", r.Dir); code != exitOK {
		t.Fatal(stderr)
	}
	r.Write(laws.Path, strings.Replace(heldLaws, "[Scan OSS, leaks]", "[caliper-reviewer]", 1))
	if code, out, stderr := run("laws", "--repo", r.Dir); code == exitOK {
		t.Errorf("a law holds the reviewer: %s%s", out, stderr)
	}
}

func TestALandingKeepsWhatTheReviewerFoundAndRead(t *testing.T) {
	t.Parallel()
	r, key := reviewedSystem(t), gittest.Key(t)
	r.Trust(key)
	keepNote(t, r, key)
	// Another clone has the note and not the record.
	if err := os.RemoveAll(filepath.Join(r.Dir, ".git", "caliper")); err != nil {
		t.Fatal(err)
	}
	known := []string{"1 found and 0 unsure", "found  CWE-89 store/store.go, 1 time", "example.com/acme/store  read 1 of 1 file", "example.com/acme/idle  not read"}
	says(t, shown(t, r), known...)
	if got := shown(t, r, "--due"); got != "" {
		t.Errorf("there, %q is due", got)
	}
	// A landing that brings a scanner's findings keeps the reviewer's.
	give(r, findingsVar, "out")
	r.Write(".gitignore", "out/\n")
	r.Commit("scan")
	scan(r, at("eval", "main.go", 3))
	keepNote(t, r, key)
	says(t, shown(t, r), append(known, "By rules, all of it was looked at by: Scan OSS, leaks.")...)
}

func TestABrokenReviewStopsNoLanding(t *testing.T) {
	t.Parallel()
	r := reviewedSystem(t)
	record := filepath.Join(r.Dir, ".git", "caliper", "review.sarif")
	if err := os.WriteFile(record, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"keep", "check", "gate", "review"} {
		args := []string{verb, "--repo", r.Dir}
		if verb == "gate" {
			args = append(args, "--onto", "HEAD")
		}
		if code, _, stderr := run(args...); code == exitFailed && strings.Contains(stderr, "review") {
			t.Errorf("%s: %s", verb, stderr)
		}
	}
}

// The script is run whole, with a made-up model that leaves what a real one
// would.
func TestTheScriptRunsBothPassesInTheirOwnConversations(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the made-up model is for a Unix shell")
	}
	r := openSystem(t)
	dir := t.TempDir()
	caliper := filepath.Join(dir, "caliper")
	if out, err := exec.Command("go", "build", "-o", caliper, "../../cmd/caliper").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	first := spoken(t, "TREE", found(claimOf("The city is joined.", 89, "store/store.go", 5, ordersDoor, joins)), "main.go", "store/store.go", "idle/idle.go")
	second := spoken(t, "TREE", ruled(verdict("F1", "stands", "Nothing stops it.", nil)))
	model := filepath.Join(dir, "claude")
	if err := os.WriteFile(model, []byte(fmt.Sprintf(`#!/bin/sh
n=$(ls %[1]s/prompt.* 2>/dev/null | wc -l | tr -d ' ')
cat > %[1]s/prompt.$n
echo "$*" > %[1]s/args.$n
ls -a > %[1]s/seen.$n
case "$*" in *'"verdicts"'*) from=%[3]s ;; *) from=%[2]s ;; esac
sed "s|TREE|$PWD|g" $from
`, dir, first, second)), 0o755); err != nil {
		t.Fatal(err)
	}
	start := func(args ...string) (string, error) {
		cmd := exec.Command("bash", append([]string{reviewScript, "--repo", r.Dir}, args...)...)
		for _, e := range os.Environ() { // a landing runs this test in a git hook
			if !strings.HasPrefix(e, "GIT_") {
				cmd.Env = append(cmd.Env, e)
			}
		}
		cmd.Env = append(cmd.Env, "CALIPER="+caliper, "CLAUDE="+model)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	asked := func() int {
		prompts, _ := filepath.Glob(filepath.Join(dir, "prompt.*"))
		return len(prompts)
	}
	for _, args := range [][]string{nil, {"--dollars", "0"}, {"--dollars", "x"}, {"--dollars", "1", "--due", "--scope", "web"}, {"--dollars", "1", "--at", "nowhere"}, {"--what"}} {
		if out, err := start(args...); err == nil || asked() != 0 {
			t.Errorf("%v: %v, and the model was asked %d times\n%s", args, err, asked(), out)
		}
	}

	r.Write("secrets.env", "KEY=hunter2\n") // git holds no such file, so no model sees it
	sarif := filepath.Join(dir, "left", "review.sarif")
	out, err := start("--dollars", "2", "--sarif", sarif)
	if err != nil {
		t.Fatal(err, out)
	}
	says(t, out, "1 found, 0 unsure", "the edits that are not committed are not read", "cost $0.20 of its $2")
	if asked() != 2 {
		t.Fatalf("the models held %d conversations, want 2", asked())
	}
	read := func(name string) string {
		text, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	says(t, read("prompt.0"), "Find where requests enter", "All of it.", "example.com/acme/store")
	says(t, read("args.0"), "--tools Read,Grep,Glob", "--permission-mode dontAsk", "--safe-mode", "--no-session-persistence", "--max-budget-usd 1.30")
	says(t, read("prompt.1"), "prove each claim wrong", `"F1"`)
	says(t, read("args.1"), "--no-session-persistence", "--max-budget-usd 1.90")
	lacks(t, read("seen.0"), "secrets.env")
	says(t, read(filepath.Join("left", "review.sarif")), "caliper-reviewer")

	// Nothing changed, so a schedule spends nothing.
	out, err = start("--dollars", "2", "--due")
	if err != nil || asked() != 2 {
		t.Errorf("with nothing due: %v, asked %d times\n%s", err, asked(), out)
	}
	says(t, out, "nothing was asked of a model")
	r.Write("store/more.go", "package store\n\nfunc More() {}\n")
	r.Git("add", "store/more.go")
	r.Git("commit", "-q", "-m", "more")
	if out, err = start("--dollars", "2", "--due"); err != nil || asked() != 4 {
		t.Errorf("after a change: %v, asked %d times\n%s", err, asked(), out)
	}
	says(t, read("prompt.2"), "changed since they were reviewed", "main.go\nstore/more.go")
	if trees := r.Git("worktree", "list"); strings.Count(strings.TrimSpace(trees), "\n") != 0 {
		t.Errorf("it left a worktree: %s", trees)
	}
}
