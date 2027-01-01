package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

// heldLaws hold what two checkers find, and nothing of the structure.
const heldLaws = `
laws:
- name: nothing-new
  says: A change adds nothing the scanners would flag.
  from: { escape: incident 52 }
  nothing-new-from: [Scan OSS, leaks]
  fix: Mend it where it is.
`

// at is a result of a rule in a file, on a line. Its words quote what no
// answer may.
func at(rule, file string, line int) string {
	return fmt.Sprintf(`{"ruleId": %q, "message": {"text": "hunter2"}, "locations": [{"physicalLocation": {"artifactLocation": {"uri": %q}, "region": {"startLine": %d}}}]}`, rule, file, line)
}

func ran(checker string, results ...string) string {
	return fmt.Sprintf(`{"tool": {"driver": {"name": %q}}, "results": [%s]}`, checker, strings.Join(results, ","))
}

func sarifOf(runs ...string) string {
	return `{"version": "2.1.0", "runs": [` + strings.Join(runs, ",") + `]}`
}

// scan leaves what Scan OSS found in the working tree. The other checker ran
// and found nothing.
func scan(r *gittest.Repo, results ...string) {
	r.Write("out/all.sarif", sarifOf(ran("Scan OSS", results...), ran("leaks")))
}

// keepNote keeps the findings with the landing at HEAD, signed.
func keepNote(t *testing.T, r *gittest.Repo, key string) {
	t.Helper()
	code, text, stderr := run("keep", "--repo", r.Dir)
	if code != exitOK || text == "" {
		t.Fatalf("caliper keep = %d %q %q", code, text, stderr)
	}
	// git may end a note's text with one more line, so the text is given whole.
	file := filepath.Join(t.TempDir(), "note")
	if err := os.WriteFile(file, []byte(text+gittest.Sign(t, key, "refs/notes/caliper", text)), 0o644); err != nil {
		t.Fatal(err)
	}
	r.Git("notes", "--ref", "refs/notes/caliper", "add", "-f", "-F", file, "HEAD")
}

var body = strings.Repeat("const shop = open()\n", 20)

// scanned is a repository whose laws, and two old findings in one file, have
// landed and were kept. Work goes on beside it.
func scanned(t *testing.T, text string) (r *gittest.Repo, key string) {
	t.Helper()
	r, key = gittest.New(t), gittest.Key(t)
	give(r, findingsVar, "out")
	r.Trust(key)
	r.Write(".gitignore", "out*/\n")
	r.Write("web/cart.js", body)
	r.Write("web/pay.js", "const pay = 1\n")
	r.Write(laws.Path, text)
	r.Commit("start")
	scan(r, at("eval", "web/cart.js", 3), at("eval", "web/cart.js", 9))
	keepNote(t, r, key)
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	r.Git("switch", "-q", "-c", "work")
	r.Commit("begin")
	return r, key
}

// cannot runs the gate where it cannot judge, and holds it to saying why.
func cannot(t *testing.T, r *gittest.Repo, want ...string) {
	t.Helper()
	code, out, stderr := run("gate", "--repo", r.Dir)
	if code != exitFailed || out != "" {
		t.Errorf("caliper gate = %d, want %d\n%s%s", code, exitFailed, out, stderr)
	}
	says(t, stderr, want...)
}

const oldEval = "note unchanged nothing-new web/cart.js"

func TestTheGateHoldsOldFindingsAndStopsANewOne(t *testing.T) {
	t.Parallel()
	r, _ := scanned(t, heldLaws)
	eval := func(line int) string { return at("eval", "web/cart.js", line) }
	out, found := gate(t, r, exitOK)
	says(t, out, "It may land: it breaks none of 1 law anew.\n", "Old breaks: 2 left, which caliper laws shows, and 0 ended.\n")
	finds(t, found, oldEval, oldEval)

	// Lines shift, and the file is renamed: the same two.
	r.Move("web/cart.js", "web/basket.js")
	r.Write("web/basket.js", "// first\n"+body)
	scan(r, at("eval", "web/basket.js", 4), at("eval", "web/basket.js", 10))
	_, found = gate(t, r, exitOK)
	finds(t, found, "note unchanged nothing-new web/basket.js", "note unchanged nothing-new web/basket.js")
	r.Git("reset", "-q", "--hard")

	// One more of the same rule in the same file is new.
	r.Write("web/cart.js", body+"eval(shop)\n")
	scan(r, eval(3), eval(9), eval(21))
	out, found = gate(t, r, exitStopped)
	says(t, out, "STOP: it breaks 1 of 1 law: nothing-new.\n", "nothing-new: 1 new break, 2 there already\n",
		"  from the escape incident 52\n  fix: Mend it where it is."+ruling+"\n  break: web/cart.js: Scan OSS eval, 1 time more than the 2 there already\n")
	finds(t, found, oldEval, oldEval, "error new nothing-new web/cart.js")
	if strings.Contains(out, "hunter2") || strings.Contains(out, ontoVar) {
		t.Errorf("the answer says too much:\n%s", out)
	}

	// So is another rule's, and one that moved to another file, though the
	// count stands.
	scan(r, eval(3), eval(9), at("weak-hash", "web/cart.js", 21))
	out, _ = gate(t, r, exitStopped)
	says(t, out, "  break: web/cart.js: Scan OSS weak-hash, 1 time\n")
	r.Write("web/pay.js", "eval(1)\n")
	scan(r, eval(3), at("eval", "web/pay.js", 1))
	_, found = gate(t, r, exitStopped)
	finds(t, found, oldEval, "note absent nothing-new web/cart.js", "error new nothing-new web/pay.js")

	// A test is no better a place for a secret, and a file nobody holds is
	// shown where a forge can show it.
	r.Write("web/pay.test.js", "key\n")
	r.Write("out/all.sarif", sarifOf(ran("Scan OSS", eval(3)), ran("leaks", at("key", "web/pay.test.js", 1), at("key", "built/app.js", 1))))
	out, found = gate(t, r, exitStopped)
	says(t, out, "  break: in no file of this commit: leaks key, 1 time\n", "  break: web/pay.test.js: leaks key, 1 time\n")
	finds(t, found, oldEval, "note absent nothing-new web/cart.js", "error new nothing-new laws/caliper.yaml", "error new nothing-new web/pay.test.js")
}

func TestTheLimitOnFindingsOnlyGoesDown(t *testing.T) {
	t.Parallel()
	r, key := scanned(t, heldLaws+"  ceiling: 1\n")
	eval := func(line int) string { return at("eval", "web/cart.js", line) }
	over := func() {
		t.Helper()
		out, _ := gate(t, r, exitStopped)
		says(t, out, "STOP: more breaks than the ceiling allows: nothing-new.\n", "nothing-new: 2 breaks, and it may have 1\n")
	}
	over()
	r.Write(laws.Path, heldLaws+"  ceiling: 9\n")
	over()
	r.Write(laws.Path, heldLaws+"  ceiling: 1\n")
	r.Write("web/cart.js", body+"// mended\n")
	scan(r, eval(3))
	gate(t, r, exitOK)

	// Once the fix lands, one is all there may be.
	r.Commit("mend one")
	keepNote(t, r, key)
	r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
	r.Write("web/cart.js", body+"// again\n")
	scan(r, eval(3), eval(9))
	gate(t, r, exitStopped)
}

// A change may not loosen the law and break it at once, or drop it.
func TestAChangeCannotEditTheLawThatHoldsItsFindings(t *testing.T) {
	t.Parallel()
	r, _ := scanned(t, heldLaws)
	r.Write("web/pay.js", "eval(1)\n")
	scan(r, at("eval", "web/cart.js", 3), at("eval", "web/cart.js", 9), at("eval", "web/pay.js", 1))
	r.Write(laws.Path, heldLaws+"  ceiling: 9\n")
	gate(t, r, exitStopped)
	r.Write(laws.Path, strings.Replace(heldLaws, "[Scan OSS, leaks]", "leaks", 1))
	out, found := gate(t, r, exitStopped)
	says(t, out, "STOP: it breaks a law and edits that law too: nothing-new.\n", "land it alone first.\n")
	finds(t, found, "error new nothing-new web/pay.js")
	r.Git("rm", "-q", "-f", laws.Path)
	gate(t, r, exitStopped)
	// With the law gone the checkers must still run, until that has landed.
	give(r, findingsVar, "")
	cannot(t, r, "a law holds what checkers find")
}

func TestTheGateFailsClosedOnFindingsItLacks(t *testing.T) {
	t.Parallel()
	r, _ := scanned(t, heldLaws)
	give(r, findingsVar, "")
	cannot(t, r, "nothing says what they find in", "name the SARIF they wrote in CALIPER_FINDINGS")
	// HEAD's own note is no better. A landing keeps what it was not brought.
	r.Write("web/pay.js", "eval(1)\n")
	r.Commit("a change")
	cannot(t, r, "nothing says what they find in")
	give(r, findingsVar, "out")
	if code, _, stderr := run("gate", "--repo", r.Dir, "--at", "HEAD^"); code != exitFailed {
		t.Errorf("findings of HEAD judge another commit: %d %q", code, stderr)
	}

	r.Write("out/all.sarif", sarifOf(ran("leaks"), ran("scan oss")))
	cannot(t, r, `what "Scan OSS" finds`, "are those of leaks, scan oss")
	r.Write("out/all.sarif", "cut off")
	cannot(t, r, "it is not SARIF")
	r.Write("out/all.sarif", sarifOf(ran("leaks"), ran("Scan OSS"), `{"tool": {"driver": {"name": "Scan OSS"}}}`))
	cannot(t, r, "Scan OSS lists what it found in one run and not in another")
	scan(r)
	r.Write("web/pay.js", "const pay = 3\n")
	if code, _, stderr := run("gate", "--repo", r.Dir, "--at", "HEAD"); code != exitFailed {
		t.Errorf("findings of edits judge HEAD: %d %q", code, stderr)
	}
	gate(t, r, exitOK)

	// Nothing was kept, so nobody knows what is new.
	r.Git("update-ref", "-d", "refs/notes/caliper")
	cannot(t, r, `what "Scan OSS" finds, and nothing says what it found on`, ontoVar, "caliper keep")
}

func TestTheGateTrustsNoUnsignedFindings(t *testing.T) {
	t.Parallel()
	r, _ := scanned(t, heldLaws)
	r.Trust(gittest.Key(t))
	cannot(t, r, "the map kept in refs/notes/caliper")
}

// A law about a checker lands before anything says what was there: what it
// finds then is old.
func TestTheFirstLookHoldsAllItFinds(t *testing.T) {
	t.Parallel()
	for name, base := range map[string]string{
		"no laws":         "",
		"another checker": strings.Replace(heldLaws, "[Scan OSS, leaks]", "leaks", 1),
		"refused laws":    "laws: none\n",
	} {
		r, key := gittest.New(t), gittest.Key(t)
		give(r, findingsVar, "out")
		r.Trust(key)
		r.Write(".gitignore", "out*/\n")
		r.Write("web/cart.js", body)
		if base != "" {
			r.Write(laws.Path, base)
		}
		r.Commit("start")
		r.Write("out/all.sarif", sarifOf(ran("leaks")))
		keepNote(t, r, key)
		r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
		scan(r, at("eval", "web/cart.js", 3), at("eval", "web/cart.js", 9))
		r.Write(laws.Path, heldLaws)
		out, found := gate(t, r, exitOK)
		says(t, out, "first look at what Scan OSS finds, so all of it is held as old: 2 findings.\n")
		if strings.Contains(out, "what leaks finds") {
			t.Errorf("%s: a checker already known has its first look:\n%s", name, out)
		}
		finds(t, found, oldEval, oldEval)
		r.Write(laws.Path, heldLaws+"  ceiling: 1\n")
		gate(t, r, exitStopped)
	}
}

// A checker that learns something new finds it in old code too. Its run on
// the other tree tells that from what the change made.
func TestTheSameCheckersOnTheOtherTreeSayWhatIsOld(t *testing.T) {
	t.Parallel()
	r, _ := scanned(t, heldLaws)
	r.Write("web/pay.js", "const pay = 2\n")
	old := []string{at("eval", "web/cart.js", 3), at("eval", "web/cart.js", 9), at("learned", "web/cart.js", 1)}
	scan(r, old...)
	out, _ := gate(t, r, exitStopped)
	says(t, out, "  note: the change does not touch web/cart.js.", "name what it wrote in "+ontoVar)

	give(r, ontoVar, "out-main")
	r.Write("out-main/all.sarif", sarifOf(ran("Scan OSS", old...), ran("leaks")))
	gate(t, r, exitOK)
	scan(r, append(old, at("learned", "web/pay.js", 1))...)
	_, found := gate(t, r, exitStopped)
	finds(t, found, oldEval, oldEval, oldEval, "error new nothing-new web/pay.js")
	scan(r, append(old, at("eval", "web/cart.js", 12))...)
	out, _ = gate(t, r, exitStopped)
	says(t, out, "  note: the change does not touch web/cart.js, and the checker found less there")

	// It needs no note, and one of a checker that did not run there is no word.
	r.Git("update-ref", "-d", "refs/notes/caliper")
	scan(r, old...)
	gate(t, r, exitOK)
	r.Write("out-main/all.sarif", sarifOf(ran("Scan OSS", old...)))
	cannot(t, r, `what "leaks" finds, and nothing says what it found on`)
	r.Write("out-main/all.sarif", "cut off")
	cannot(t, r, ontoVar, "it is not SARIF")
}

// Some checkers write whole paths and say no base. Run in a worktree of its
// own, one names files there, and they are the same files.
func TestWholePathsOfTheOtherTreeAreOfItsFiles(t *testing.T) {
	t.Parallel()
	r, _ := scanned(t, heldLaws)
	r.Git("update-ref", "-d", "refs/notes/caliper")
	r.Write("web/pay.js", "const pay = 2\n")
	there := filepath.Join(t.TempDir(), "main")
	r.Git("worktree", "add", "-q", "--detach", there, "origin/main")
	in := func(top, file string) string { return "file://" + filepath.ToSlash(filepath.Join(top, file)) }
	give(r, ontoVar, "out-main")
	r.Write("out-main/all.sarif", sarifOf(ran("Scan OSS", at("eval", in(there, "web/cart.js"), 3)), ran("leaks")))
	scan(r, at("eval", in(r.Dir, "web/cart.js"), 3))
	gate(t, r, exitOK)
	scan(r, at("eval", in(r.Dir, "web/cart.js"), 3), at("eval", in(r.Dir, "web/pay.js"), 1))
	_, found := gate(t, r, exitStopped)
	finds(t, found, oldEval, "error new nothing-new web/pay.js")

	// What sits in no file here is counted, since one may hide another.
	r.Write("out-main/all.sarif", sarifOf(ran("Scan OSS", at("eval", "file:///elsewhere/a.js", 1)), ran("leaks")))
	scan(r, at("eval", "file:///elsewhere/b.js", 1))
	out, _ := gate(t, r, exitOK)
	says(t, out, "Note: 1 finding is in no file of this commit")
}

// One law holds each kind of checker. The text is shaped as tools of that
// kind write it.
func TestOneKindOfLawHoldsEveryKindOfChecker(t *testing.T) {
	t.Parallel()
	for kind, c := range map[string]struct{ checker, file, old, new string }{
		// A flow across files names its steps, and sits where the value lands.
		"data flow": {"Flow OSS", "api/orders.go",
			`{"ruleId": "rules.go.sql-from-request", "message": {"text": "a request reaches a query"}, "fingerprints": {"matchBasedId/v1": "a1_0"}, "properties": {},
			  "locations": [{"physicalLocation": {"artifactLocation": {"uri": "api/orders.go", "uriBaseId": "%SRCROOT%"}, "region": {"startLine": 4, "endLine": 4, "snippet": {"text": "db.Query(q)"}}}}]}`,
			`{"ruleId": "rules.go.sql-from-request", "message": {"text": "a request reaches a query"}, "fingerprints": {"matchBasedId/v1": "a1_1"}, "properties": {},
			  "locations": [{"physicalLocation": {"artifactLocation": {"uri": "api/orders.go", "uriBaseId": "%SRCROOT%"}, "region": {"startLine": 9, "endLine": 9, "snippet": {"text": "db.Query(r)"}}}}],
			  "codeFlows": [{"threadFlows": [{"locations": [{"location": {"physicalLocation": {"artifactLocation": {"uri": "web/form.go"}, "region": {"startLine": 2}}}}]}]}]}`},
		// One lock file holds every package, and the advisory is the rule.
		"a known weakness in a dependency": {"Deps", "package-lock.json",
			`{"ruleId": "CVE-2026-0001", "ruleIndex": 0, "level": "error", "message": {"text": "Package: left-pad\nInstalled Version: 1.0.0"},
			  "locations": [{"physicalLocation": {"artifactLocation": {"uri": "package-lock.json", "uriBaseId": "ROOTPATH"}, "region": {"startLine": 12, "endLine": 15}}, "message": {"text": "package-lock.json: left-pad@1.0.0"}}]}`,
			`{"ruleId": "CVE-2026-0002", "ruleIndex": 1, "level": "error", "message": {"text": "Package: right-pad\nInstalled Version: 2.0.0"},
			  "locations": [{"physicalLocation": {"artifactLocation": {"uri": "package-lock.json", "uriBaseId": "ROOTPATH"}, "region": {"startLine": 20, "endLine": 24}}}]}`},
		"a secret": {"leaks", "config/app.env",
			`{"message": {"text": "generic-api-key has detected secret for file config/app.env."}, "ruleId": "generic-api-key", "partialFingerprints": {"commitSha": "", "author": ""},
			  "locations": [{"physicalLocation": {"artifactLocation": {"uri": "config/app.env"}, "region": {"startLine": 1, "snippet": {"text": "hunter2"}}}}]}`,
			`{"message": {"text": "generic-api-key has detected secret for file config/app.env."}, "ruleId": "generic-api-key", "partialFingerprints": {"commitSha": "", "author": ""},
			  "locations": [{"physicalLocation": {"artifactLocation": {"uri": "config/app.env"}, "region": {"startLine": 2, "snippet": {"text": "hunter3"}}}}]}`},
		"misconfigured infrastructure": {"Infra Check", "infra/main.tf",
			`{"ruleId": "CKV_1", "ruleIndex": 0, "level": "error", "attachments": [], "message": {"text": "Ensure the store is private"},
			  "locations": [{"physicalLocation": {"artifactLocation": {"uri": "infra/main.tf"}, "region": {"startLine": 1, "endLine": 3}}}]}`,
			`{"ruleId": "CKV_2", "ruleIndex": 1, "level": "error", "attachments": [], "message": {"text": "Ensure the store logs"},
			  "locations": [{"physicalLocation": {"artifactLocation": {"uri": "infra/main.tf"}, "region": {"startLine": 1, "endLine": 3}}}]}`},
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			r, key := gittest.New(t), gittest.Key(t)
			give(r, findingsVar, "out")
			r.Trust(key)
			r.Write(".gitignore", "out/\n")
			r.Write(c.file, "one\n")
			r.Write(laws.Path, strings.Replace(heldLaws, "[Scan OSS, leaks]", c.checker, 1))
			r.Commit("start")
			write := func(results ...string) {
				r.Write("out/found.sarif", fmt.Sprintf(`{"version": "2.1.0", "runs": [{"tool": {"driver": {"name": %q, "rules": []}},
					"originalUriBaseIds": {"ROOTPATH": {"uri": "file:///elsewhere/acme/"}}, "results": [%s]}]}`, c.checker, strings.Join(results, ",")))
			}
			write(c.old)
			keepNote(t, r, key)
			r.Git("update-ref", "refs/remotes/origin/main", "HEAD")
			r.Write(c.file, "one\ntwo\n")
			out, found := gate(t, r, exitOK)
			finds(t, found, "note unchanged nothing-new "+c.file)
			write(c.old, c.new)
			out, found = gate(t, r, exitStopped)
			finds(t, found, "note unchanged nothing-new "+c.file, "error new nothing-new "+c.file)
			says(t, out, "  break: "+c.file+": "+c.checker+" ")
			if strings.Contains(out, "hunter") {
				t.Errorf("the gate tells a secret:\n%s", out)
			}
		})
	}
}

// The other doors: each says what it knows, and none reads a file it need not.
func TestWhatTheOtherDoorsSayOfFindings(t *testing.T) {
	t.Parallel()
	r, _ := scanned(t, acmeParts+heldLaws[1:])
	_, out, _ := run("laws", "--repo", r.Dir)
	says(t, out, "nothing-new: broken, 2 breaks\n", "  break: web/cart.js: Scan OSS eval, 2 times\n")
	if strings.Contains(out, "Note: ") {
		t.Errorf("findings of this tree are doubted:\n%s", out)
	}

	r.Write("web/pay.js", "eval(1)\n")
	scan(r, at("eval", "web/cart.js", 3), at("eval", "web/pay.js", 1))
	says(t, check(t, r), "It breaks 1 of 1 law: nothing-new.\n", "  break: web/pay.js: Scan OSS eval, 1 time\n", "nothing-new: 1 break ended\n")

	give(r, findingsVar, "")
	_, out, _ = run("laws", "--repo", r.Dir)
	says(t, out, "as the last landing kept it, and not of this tree", "  break: web/cart.js: Scan OSS eval, 2 times\n")
	says(t, check(t, r), "1 law holds what checkers find, which the gate judges and this did not")
	r.Git("update-ref", "-d", "refs/notes/caliper")
	_, out, _ = run("laws", "--repo", r.Dir)
	says(t, out, "1 not judged in full.", "nothing says what checkers find here", "  note: Scan OSS: no findings of this checker are known here")
	give(r, findingsVar, "out")
	says(t, check(t, r), "It breaks none of 1 law anew.\n", "what Scan OSS found before the change is not known")

	// An import on paper, the hook, and ties have no use for the file.
	r.Write("out/all.sarif", "cut off")
	out = check(t, r, "web/pay.js", "--uses", "./web/cart.js")
	says(t, out, "It would break none of 0 laws anew.\n")
	if got := afterIn(t, envOf(r.Dir), edited(r, "web/pay.js")); got != "" {
		t.Errorf("the hook says %q", got)
	}
	if code, out, stderr := run("ties", "--repo", r.Dir, "web/pay.js"); code != exitOK || !strings.Contains(out, "Bound by 0 laws.") {
		t.Errorf("caliper ties = %d\n%s%s", code, out, stderr)
	}
}

const acmeParts = "parts: {web: ./web}\n"

// A gate with no such law never opens the file.
func TestAGateOfStructureReadsNoFindings(t *testing.T) {
	t.Parallel()
	r := landed(t, acmeLaws)
	r.Write("out/all.sarif", "cut off")
	give(r, findingsVar, "out")
	give(r, ontoVar, "out")
	gate(t, r, exitOK)
}
