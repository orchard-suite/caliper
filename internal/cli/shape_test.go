package cli

import (
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
)

func TestShapeSaysHowFarAChangeSpreadsAtAnyCommit(t *testing.T) {
	r := gittest.New(t)
	r.Write("store/a.src", "one\n")
	before := r.Commit("one module")
	r.Write("store/a.src", "two\n")
	r.Write("app/a.src", "two\n")
	r.Write("web/a.src", "two\n")
	r.Write("docs/a.src", "two\n")
	after := r.Commit("four modules")
	for _, c := range []struct {
		args []string
		want []string
	}{
		{nil, []string{"at " + after[:12] + ": 2.0 modules", "newest 2,", "one module: 1.", "Widest: 4 modules, in " + after[:12]}},
		{[]string{"--at", before}, []string{"at " + before[:12] + ": 1.0 modules", "newest 1,", "one module: 1."}},
	} {
		code, out, stderr := run(append([]string{"shape", "--repo", r.Dir}, c.args...)...)
		if code != exitOK {
			t.Fatalf("caliper shape %v = %d %q", c.args, code, stderr)
		}
		for _, want := range c.want {
			if !strings.Contains(out, want) {
				t.Errorf("caliper shape %v does not say %q:\n%s", c.args, want, out)
			}
		}
	}
}

func TestShapeSaysWhyItHasNoNumber(t *testing.T) {
	r := gittest.New(t)
	r.Commit("nothing in it")
	code, out, stderr := run("shape", "--repo", r.Dir)
	if code != exitFailed || out != "" || !strings.Contains(stderr, "no change to count") {
		t.Errorf("caliper shape = %d, stdout %q, stderr %q", code, out, stderr)
	}
}
