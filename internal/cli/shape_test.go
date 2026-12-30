package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
)

// goFile is a made-up Go file that imports packages of the made-up module.
func goFile(name string, imports ...string) string {
	text := "package " + name + "\n"
	for _, to := range imports {
		text += fmt.Sprintf("import _ %q\n", to)
	}
	return text
}

const module = "example.com/acme/"

// acme commits a small Go module twice: first with no cycle, then with one.
func acme(t *testing.T) (r *gittest.Repo, first, second string) {
	r = gittest.New(t)
	r.Write("go.mod", "module example.com/acme\n")
	r.Write("app/app.go", goFile("app", module+"store", module+"web", "fmt"))
	r.Write("web/web.go", goFile("web", module+"store"))
	r.Write("web/two.go", goFile("web", module+"store"))
	r.Write("store/store.go", goFile("store"))
	r.Write("store/store_test.go", goFile("store_test", module+"app"))
	r.Write("store/old.go", goFile("store", "os"))
	first = r.Commit("start")
	r.Write("store/store.go", goFile("store", module+"web", "example.com/far"))
	r.Git("rm", "-q", "store/old.go")
	r.Move("web/two.go", "web/second.go")
	r.Write("docs/read.me", "one\ntwo\n")
	return r, first, r.Commit("tie a knot")
}

func shape(t *testing.T, r *gittest.Repo, args ...string) string {
	t.Helper()
	code, out, stderr := run(append([]string{"shape", "--repo", r.Dir}, args...)...)
	if code != exitOK {
		t.Fatalf("caliper shape %v = %d %q", args, code, stderr)
	}
	if len(out) > answerLimit {
		t.Errorf("caliper shape %v answers %d bytes", args, len(out))
	}
	return out
}

func says(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("the answer does not say %q:\n%s", want, out)
		}
	}
}

func TestShapeShowsTheLayoutAtALevel(t *testing.T) {
	t.Parallel()
	r, first, second := acme(t)
	says(t, shape(t, r, "--at", first),
		"4 units at "+first[:12]+", in 3 layers, with 4 links between them.",
		"No cycles", "Left out: 1 link from tests.", "Used from outside: 2 go-std.",
		"    3        0     2      1      4  example.com/acme/app\n",
		"    2        1     1      2      4  example.com/acme/web\n",
		"    1        2     0      3      5  example.com/acme/store\n",
		"    -        0     0      1      1  ./\n")
	says(t, shape(t, r, "--at", second),
		"1 cycle. 1 link points up",
		"cycle of 2: example.com/acme/store, example.com/acme/web; to end it, cut 1 link, the least that can\n",
		"  cut example.com/acme/store -> example.com/acme/web: 1 link, such as in store/store.go\n",
		"docs/\n")
	if out := shape(t, r, "--level", "repository"); strings.Contains(out, "used by") || !strings.Contains(out, "Its units: caliper shape") {
		t.Errorf("the repository's level lists parts, or names no call for them:\n%s", out)
	}
	says(t, shape(t, r, "--level", "file"), "7 files at", "links to a whole unit, which only the level unit shows", "web/second.go\n")
}

func TestShapeNamesWhatChangedSinceACommit(t *testing.T) {
	t.Parallel()
	r, first, second := acme(t)
	says(t, shape(t, r, "--since", first),
		"From "+first[:12]+" to "+second[:12]+", facts:", " 1 moved.",
		"Units: 4 to 5. Links between them: 4 to 5. Links that point up: 0 to 1. Layers: 3. Cycles: 0 to 1.",
		"Not shown at this level:", "--since "+first+" --level file",
		"new      cycle     of 2: example.com/acme/store, example.com/acme/web; to end it, cut 1 link, the least that can: example.com/acme/store -> example.com/acme/web: 1 link, such as in store/store.go\n",
		"new      unit      docs/\n",
		"new      use       example.com/acme/store -> example.com/acme/web: 1 link, such as in store/store.go\n",
		"new      outside   example.com/far: go\n",
		"gone     outside   os: go-std\n")
	says(t, shape(t, r, "--since", first, "--level", "file"),
		"moved    file      web/two.go to web/second.go\n",
		"new      file      docs/read.me: in no unit\n",
		"gone     file      store/old.go: in example.com/acme/store\n",
		"new      link      store/store.go imports example.com/acme/web\n",
		"gone     link      store/old.go imports os\n",
		"changed  measure   store/store.go lines: 1 to 3\n",
		"new      commit    "+second[:12])
	// Backwards, what was new is gone.
	says(t, shape(t, r, "--at", first, "--since", second), "gone     cycle     of 2", "gone     use ", "gone     unit      docs/")
	says(t, shape(t, r, "--since", second), "facts: 0 new, 0 gone, 0 changed, 0 moved.")
}

// An agent edits code, asks what that did to the structure before it commits,
// and follows the call the answer names for the rest.
func TestAnAgentSeesWhatItsEditsDid(t *testing.T) {
	t.Parallel()
	r, _, second := acme(t)
	r.Write("app/app.go", goFile("app", module+"store", module+"audit"))
	r.Write("audit/audit.go", goFile("audit"))
	s := agent(t)
	out, ok := callTool(t, s, "caliper_shape", map[string]any{"repo": r.Dir, "since": "HEAD"})
	if !ok {
		t.Fatal(out)
	}
	says(t, out, "From "+second[:12]+" to ", "(the working tree, with edits not committed)",
		"new      unit      example.com/acme/audit\n",
		"new      use       example.com/acme/app -> example.com/acme/audit: 1 link, such as in app/app.go\n",
		"gone     use       example.com/acme/app -> example.com/acme/web: 1 link, such as in app/app.go\n",
		"gone     outside   fmt: go-std\n")
	_, rest, found := strings.Cut(out, "To see more: caliper_shape ")
	if !found {
		t.Fatalf("the answer names no call for the facts it leaves out:\n%s", out)
	}
	rest, _, _ = strings.Cut(rest, "\n")
	if out, ok = callTool(t, s, "caliper_shape", json.RawMessage(rest)); !ok {
		t.Fatalf("%s: %s", rest, out)
	}
	says(t, out, "new      link      app/app.go imports example.com/acme/audit\n", "new      file      audit/audit.go: in example.com/acme/audit\n")
}

// Every page of an answer reads on where the last one stopped, and together
// they hold each row once.
func TestShapePagesThroughEveryFact(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("a.src", "one\n")
	first := r.Commit("start")
	for i := range 150 {
		r.Write(fmt.Sprintf("part%03d/a.src", i), "one\n")
	}
	r.Commit("many")
	seen := map[string]int{}
	args := []string{"--since", first, "--level", "file"}
	for pages := 0; ; pages++ {
		out := shape(t, r, args...)
		rest := ""
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "new ") {
				seen[line]++
			}
			if after, found := strings.CutPrefix(line, "more: caliper shape "); found {
				rest = after
			}
		}
		if rest == "" {
			break
		}
		if pages > 50 {
			t.Fatal("the pages never end")
		}
		args = nil
		for _, word := range strings.Fields(rest) {
			args = append(args, strings.Trim(word, "'"))
		}
	}
	for i := range 150 {
		for _, want := range []string{
			fmt.Sprintf("new      file      part%03d/a.src: in no unit", i),
			fmt.Sprintf("new      measure   part%03d/a.src lines: 1", i),
		} {
			if seen[want] != 1 {
				t.Errorf("%q shows %d times", want, seen[want])
			}
		}
	}
}

func TestShapeSaysHowFarAChangeSpreadsAtAnyCommit(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("store/a.src", "one\n")
	before := r.Commit("one module")
	r.Write("store/a.src", "two\n")
	r.Write("app/a.src", "two\n")
	r.Write("web/a.src", "two\n")
	r.Write("docs/a.src", "two\n")
	after := r.Commit("four modules")
	says(t, shape(t, r), "Change spread: 2.0 modules", "newest 2,", "one module: 1.", "Widest: 4 modules, in "+after[:12])
	says(t, shape(t, r, "--at", before), "Change spread: 1.0 modules", "newest 1,", "one module: 1.")
	says(t, shape(t, r, "--since", before), "Change spread: 1.0 to 2.0 modules")
}

func TestShapeSaysWhyItHasNoNumber(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Commit("nothing in it")
	says(t, shape(t, r), "0 units", "Change spread: none")
}

func TestShapeRefusesWhatItCannotShow(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("a.src", "one\n")
	r.Commit("start")
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--level", "symbol"}, exitUsage, "repository, unit, or file"},
		{[]string{"--from", "99"}, exitUsage, "--from 99"},
		{[]string{"--since", "nowhere"}, exitFailed, "nowhere"},
	} {
		code, out, stderr := run(append([]string{"shape", "--repo", r.Dir}, c.args...)...)
		if code != c.code || out != "" || !strings.Contains(stderr, c.want) {
			t.Errorf("caliper shape %v = %d, stdout %q, stderr %q", c.args, code, out, stderr)
		}
	}
}
