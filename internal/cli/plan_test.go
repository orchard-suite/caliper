package cli

import (
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
)

// plan has caliper write a plan down, and answers its text.
func plan(t *testing.T, r *gittest.Repo, args ...string) string {
	t.Helper()
	code, out, stderr := run(append([]string{"plan", "--repo", r.Dir, "--for", "ACMEW-7"}, args...)...)
	if code != exitOK || !strings.Contains(stderr, "ssh-keygen -Y sign -n "+read.PlanSigner) {
		t.Fatalf("caliper plan %v = %d %s", args, code, stderr)
	}
	return out
}

// signPlan commits a plan as its signer would, and nothing else.
func signPlan(t *testing.T, r *gittest.Repo, key, text string) {
	t.Helper()
	r.Git("commit", "-q", "--allow-empty", "-m", "chore: plan", "-m", text+gittest.Sign(t, key, read.PlanSigner, text), "-m", "Work: ACMEW-7")
}

// A plan names its parts, a change that grows past it stops, and the agent
// asks again with just the parts it added.
func TestAChangePastItsPlanStopsAndAsksAgain(t *testing.T) {
	t.Parallel()
	r := landed(t, acmeLaws)
	owner := gittest.Key(t)
	r.Trust(owner)
	r.Write("web/web.go", goFile("web", module+"store", "fmt"))
	out, _ := gate(t, r, exitOK)
	says(t, out, "Note: it has no plan")
	r.Git("stash", "-q")

	first := plan(t, r, "--part", "./web", "--part", "./forms")
	says(t, first, "for: ACMEW-7\n", "part: ./web\npart: ./forms\n")
	signPlan(t, r, owner, first)
	r.Git("stash", "pop", "-q")
	r.Write("forms/forms.go", goFile("forms"))
	out, found := gate(t, r, exitOK)
	says(t, out, "It keeps to its plan, which names all 2 parts it touches.\nIt may land")
	finds(t, found, oldFar, oldUp)

	// It grows: an edit, a file that leaves a part, and one in no package.
	r.Write("app/app.go", goFile("app", module+"web", "fmt"))
	r.Move("store/store.go", "web/store.go")
	r.Write("web/store.go", goFile("web"))
	r.Write("read.me", "one\n")
	r.Commit("more")
	out, found = gate(t, r, exitStopped)
	says(t, out, "STOP: it touches 3 parts its plan does not name: ., ./app, ./store.\n",
		"the plan for ACMEW-7: 3 of the 5 parts the change touches are not in it\n",
		"  ask with: caliper plan --for ACMEW-7 --repo ", "  past the plan: ./app, by app/app.go\n")
	if strings.Contains(out, "It may land") {
		t.Errorf("a change that is stopped may land:\n%s", out)
	}
	finds(t, found, "error new caliper/plan app/app.go", "error new caliper/plan store/store.go", "error new caliper/plan read.me",
		"note absent one-user store/store.go", "note absent top-down store/store.go")

	again := plan(t, r)
	says(t, again, "part: .\npart: ./app\npart: ./store\n")
	if strings.Contains(again, "./web") {
		t.Errorf("it asks again for a part it has:\n%s", again)
	}
	signPlan(t, r, owner, again)
	gate(t, r, exitOK)
	if code, _, stderr := run("plan", "--repo", r.Dir, "--for", "ACMEW-7"); code != exitFailed || !strings.Contains(stderr, "nothing to ask") {
		t.Errorf("with nothing past the plan it answers %d %q", code, stderr)
	}

	// The agreement outlives a rebase, a merge, and the landing itself.
	r.Git("switch", "-q", "main")
	r.Write("docs/more.me", "one\n")
	r.Commit("another landing")
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	r.Git("rebase", "-q", "--empty=keep", "main", "work")
	out, _ = gate(t, r, exitOK)
	says(t, out, "It keeps to its plan")
	r.Git("switch", "-q", "main")
	r.Git("merge", "-q", "--no-ff", "-m", "land", "work")
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	out, _ = gate(t, r, exitOK)
	says(t, out, "It keeps to its plan")

	// It is for one change: another that carries it has agreement to nothing.
	r.Git("switch", "-q", "-c", "next")
	signPlan(t, r, owner, again)
	r.Write("app/app.go", goFile("app", module+"web"))
	out, _ = gate(t, r, exitStopped)
	says(t, out, "STOP: it touches 1 part its plan does not name: ./app.\n", "Note: 1 plan was used by a change that landed")
}

// A change cannot write the plan it is held to.
func TestTheGateTrustsOnlyAPlanASignerAgreedTo(t *testing.T) {
	t.Parallel()
	r := landed(t, acmeLaws)
	owner, stranger := gittest.Key(t), gittest.Key(t)
	text := plan(t, r, "--part", "./app")
	start := r.Git("rev-parse", "HEAD")
	fails := func(what, want string) {
		t.Helper()
		if code, _, stderr := run("gate", "--repo", r.Dir); code != exitFailed || !strings.Contains(stderr, want) {
			t.Errorf("%s: %d %q, want %q", what, code, stderr, want)
		}
		r.Git("reset", "-q", "--hard", start)
	}
	carry := func(body string) { r.Git("commit", "-q", "--allow-empty", "-m", "chore: plan", "-m", body) }
	// This machine may trust keys of its own, so the clone says it trusts none.
	r.Git("config", "gpg.ssh.allowedSignersFile", "")
	signPlan(t, r, owner, text)
	fails("no list of signers", "nothing says whose signature to trust")
	r.Trust(owner)
	carry(text)
	fails("no signature", "nobody signed it")
	signPlan(t, r, stranger, text)
	fails("a stranger's", "no allowed signer signed it")
	signed := text + gittest.Sign(t, owner, read.PlanSigner, text)
	carry(strings.Replace(signed, "./app", "./...", 1))
	fails("a wider one", "no allowed signer signed it")
	carry(text + gittest.Sign(t, owner, "file", text))
	fails("a signature of something else", "no allowed signer signed it")
	signPlan(t, r, owner, strings.Replace(text, "part: ", "parts: ", 1))
	fails("a text nobody can read", "not written as caliper plan writes it")
	signPlan(t, r, owner, strings.Replace(text, "v1", "v9", 1))
	fails("a later form", "does not know its form")
	// One bad plan is not passed over for a good one beside it.
	r.Git("commit", "-q", "--allow-empty", "-m", "squashed", "-m", signed, "-m", text)
	fails("a good one and a bad one", "nobody signed it")

	r.Git("commit", "-q", "--allow-empty", "-m", "squashed", "-m", signed, "-m", signed)
	r.Write("app/app.go", goFile("app", module+"web", "fmt"))
	gate(t, r, exitOK)

	// With no laws, a plan still holds. In a shallow clone nothing says
	// whether it was used.
	r.Git("reset", "-q", "--hard", start)
	r.Git("rm", "-q", laws.Path)
	r.Commit("no laws")
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	signPlan(t, r, owner, text)
	r.Write("web/web.go", goFile("web"))
	out, _ := gate(t, r, exitStopped)
	says(t, out, "does not name: ./web.\n")
	r.Write(".git/shallow", r.Git("rev-parse", "HEAD~2")+"\n")
	if code, _, stderr := run("gate", "--repo", r.Dir); code != exitFailed || !strings.Contains(stderr, "too shallow") {
		t.Errorf("a shallow clone: %d %q", code, stderr)
	}
}

func TestPlanRefusesWhatNobodyCouldHoldAChangeTo(t *testing.T) {
	t.Parallel()
	r := landed(t, acmeLaws)
	for _, c := range []struct {
		code int
		want string
		args []string
	}{
		{exitUsage, "--for", []string{"--part", "./app"}},
		{exitUsage, "one plain line", []string{"--for", "a\nb", "--part", "./app"}},
		{exitUsage, "a path starts with ./", []string{"--for", "x", "--part", "app"}},
		{exitUsage, "has a star", []string{"--for", "x", "--part", "./app/*"}},
		{exitUsage, "nothing here uses or holds it", []string{"--for", "x", "--part", "example.com/none"}},
		{exitFailed, "nothing to ask", []string{"--for", "x", "--onto", "HEAD"}},
		{exitOK, "./new holds no file yet", []string{"--for", "x", "--part", "./new"}},
	} {
		if c.want == "nothing to ask" {
			r.Git("commit", "-q", "--allow-empty", "-m", "nothing")
		}
		if code, _, stderr := run(append([]string{"plan", "--repo", r.Dir}, c.args...)...); code != c.code || !strings.Contains(stderr, c.want) {
			t.Errorf("caliper plan %q = %d %q, want %d %q", c.args, code, stderr, c.code, c.want)
		}
	}
	// With no plan yet, it writes down what the change touches so far.
	r.Write("app/app.go", goFile("app"))
	says(t, plan(t, r), "part: ./app\n")
}
