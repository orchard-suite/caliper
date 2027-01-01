package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

// after answers what an agent hears once a tool was used, as its runtime
// asks: with an input on standard input.
func after(t *testing.T, input map[string]any) string {
	return afterIn(t, nil, input)
}

func afterIn(t *testing.T, env func(string) string, input map[string]any) string {
	t.Helper()
	sent, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runHook(&call{ctx: t.Context(), verb: "hook", stdin: bytes.NewReader(sent), stdout: &stdout, stderr: &stderr, env: env})
	if code != exitOK || stderr.Len() > 0 {
		t.Fatalf("caliper hook = %d %q", code, stderr.String())
	}
	if stdout.Len() == 0 {
		return ""
	}
	var h heard
	if err := json.Unmarshal(stdout.Bytes(), &h); err != nil || h.Output.Event != input["hook_event_name"] || h.Output.Text == "" {
		t.Fatalf("the runtime cannot read %q: %v", stdout.String(), err)
	}
	return h.Output.Text
}

func edited(r *gittest.Repo, file string) map[string]any {
	return map[string]any{"hook_event_name": "PostToolUse", "session_id": "one", "cwd": "/",
		"tool_name": "Edit", "tool_input": map[string]any{"file_path": filepath.Join(r.Dir, filepath.FromSlash(file))}}
}

func shelled(r *gittest.Repo, event string) map[string]any {
	return map[string]any{"hook_event_name": event, "session_id": "one", "cwd": r.Dir,
		"tool_name": "Bash", "tool_input": map[string]any{"command": "a command"}}
}

func TestAnEditThatBreaksALawIsAnsweredWithItsFix(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	bad, good := goFile("app", module+"web", "example.com/far"), goFile("app", module+"web")
	r.Write("app/app.go", bad)
	if got := after(t, edited(r, "app/app.go")); got != "" {
		t.Errorf("a repository with no laws hears %q", got)
	}
	r.Write("app/app.go", good)
	r.Write(laws.Path, "owner: the platform team\n"+acmeLaws)
	r.Commit("laws")
	quiet := func(input map[string]any, why string) {
		t.Helper()
		if got := after(t, input); got != "" {
			t.Errorf("%s, and the agent hears\n%s", why, got)
		}
	}
	quiet(edited(r, "app/app.go"), "nothing is edited")

	r.Write("app/app.go", bad)
	got := after(t, edited(r, "app/app.go"))
	const ruling = " If your task cannot be done within this law, leave the law as it is: stop, and ask the platform team, who rules on it.\n"
	says(t, got+"\n", "Your edits break 2 laws of this repository's structure: one-user, apart. Mend it before you go on.\n",
		"  from the decision ADR-7\n  fix: Ask the web for it."+ruling+"  break: app/app.go -> example.com/far\n",
		"  fix: Leave it out."+ruling)
	if strings.Contains(got, "store/store.go") {
		t.Errorf("it names a break that was there before the edits:\n%s", got)
	}

	// Each break is told once to each agent, however the next edit is made.
	quiet(shelled(r, "PostToolUse"), "nothing changed since")
	r.Write("notes.txt", "a note\n")
	quiet(edited(r, "notes.txt"), "the same breaks stand")
	other := edited(r, "notes.txt")
	other["agent_id"] = "a helper"
	says(t, after(t, other), "one-user, apart")

	// A command that failed may have edited too, and only the new break is told.
	r.Write("app/new.go", goFile("app", "example.com/far"))
	got = after(t, shelled(r, "PostToolUseFailure"))
	says(t, got, "app/new.go -> example.com/far")
	if strings.Contains(got, "app/app.go") {
		t.Errorf("it tells of a break again:\n%s", got)
	}

	// One that is mended and made again is a new one.
	r.Write("app/app.go", good)
	quiet(edited(r, "app/app.go"), "a break is mended")
	r.Write("app/app.go", bad)
	says(t, after(t, edited(r, "app/app.go")), "app/app.go -> example.com/far")
}

func TestALawFileNobodyCanReadIsToldOnce(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	r.Write(laws.Path, "laws: nonsense\n")
	says(t, after(t, edited(r, laws.Path)), "laws/caliper.yaml is refused", "No law is checked until it can be read.")
	r.Write("app/new.go", goFile("app", "fmt"))
	if got := after(t, edited(r, "app/new.go")); got != "" {
		t.Errorf("it is told again: %s", got)
	}
}

// Many breaks fit one answer, whose last line is the call that lists them.
func TestManyBreaksOfOneEditLeadToTheTool(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	r.Write(laws.Path, acmeLaws)
	r.Commit("laws")
	for i := range 90 {
		r.Write(fmt.Sprintf("app/a%02d.go", i), goFile("app", "example.com/far"))
	}
	got := after(t, shelled(r, "PostToolUse"))
	_, args, found := strings.Cut(got, "\nmore: caliper_check ")
	if !found || len(got) > answerLimit {
		t.Fatalf("%d bytes, with no call to read on:\n%s", len(got), got)
	}
	text, ok := callTool(t, agent(t), "caliper_check", json.RawMessage(args))
	if !ok {
		t.Fatal(text)
	}
	says(t, text, "one-user: 90 new breaks")
}

func TestAHookThatCannotAnswerSaysWhyToTheRuntimeAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args  []string
		input string
		code  int
	}{{nil, "no JSON", exitFailed}, {[]string{"now"}, "{}", exitUsage}} {
		var stdout, stderr bytes.Buffer
		code := runHook(&call{ctx: t.Context(), args: c.args, stdin: strings.NewReader(c.input), stdout: &stdout, stderr: &stderr})
		if code != c.code || stdout.Len() > 0 || stderr.Len() == 0 {
			t.Errorf("caliper hook %v = %d, %q, %q", c.args, code, stdout.String(), stderr.String())
		}
	}
}

// The hook has one second for an edit. The best of a few is what the program
// takes; the rest is what else the machine was doing.
func TestTheHookAnswersInUnderASecond(t *testing.T) {
	r := gittest.New(t)
	r.Write("go.mod", "module example.com/acme\n")
	const packages, files = 60, 10
	for p := range packages {
		var uses []string
		for u := p + 1; u < min(p+6, packages); u++ {
			uses = append(uses, fmt.Sprintf("%sp%02d", module, u))
		}
		for f := range files {
			r.Write(fmt.Sprintf("p%02d/f%d.go", p, f), goFile(fmt.Sprintf("p%02d", p), uses...)+strings.Repeat("\n// A line of the file.", 200))
		}
	}
	r.Write(laws.Path, `
parts: { all: ./..., far: example.com/far }
laws:
- { name: near, says: Nothing uses the far package., from: { decision: ADR-1 }, part: all, never-uses: far, fix: Leave it out. }
- { name: around, says: No package uses itself., from: { decision: ADR-2 }, no-cycles: all, fix: Cut one. }
`)
	r.Commit("start")
	best := time.Hour
	for i := range 5 {
		file := fmt.Sprintf("p%02d/f0.go", i)
		r.Write(file, goFile(fmt.Sprintf("p%02d", i), "example.com/far"))
		start := time.Now()
		says(t, after(t, edited(r, file)), file+" -> example.com/far")
		best = min(best, time.Since(start))
	}
	t.Logf("the best of 5 edits took %v", best)
	if best >= time.Second {
		t.Errorf("an edit was answered in %v at best, and may take a second", best)
	}
}
