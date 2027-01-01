package cli

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
)

// given holds, by a repository's directory, the variables a test set for it.
// Setting the process's own would keep tests from running at once.
var given sync.Map

// give sets a variable for the commands run on one repository.
func give(r *gittest.Repo, name, value string) {
	held, _ := given.LoadOrStore(r.Dir, &sync.Map{})
	held.(*sync.Map).Store(name, value)
}

func envOf(dir string) func(string) string {
	return func(name string) string {
		if held, ok := given.Load(dir); ok {
			value, _ := held.(*sync.Map).Load(name)
			text, _ := value.(string)
			return text
		}
		return os.Getenv(name)
	}
}

func run(args ...string) (code int, stdout, stderr string) {
	var out, err bytes.Buffer
	dir := ""
	if i := slices.Index(args, "--repo"); i >= 0 {
		dir = args[i+1]
	}
	code = runIn(envOf(dir), args, &out, &err)
	return code, out.String(), err.String()
}

func TestVersionPrintsTheBuild(t *testing.T) {
	for _, word := range []string{"version", "--version", "-v"} {
		code, out, _ := run(word)
		if code != exitOK || out != "caliper "+Version+"\n" {
			t.Errorf("caliper %s = %d %q", word, code, out)
		}
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	for _, args := range [][]string{nil, {"help"}, {"--help"}} {
		code, out, _ := run(args...)
		if code != exitOK {
			t.Errorf("caliper %v exits %d", args, code)
		}
		for _, c := range commands() {
			if !strings.Contains(out, "caliper "+c.name) {
				t.Errorf("caliper %v does not list %s:\n%s", args, c.name, out)
			}
		}
	}
}

func TestAnUnknownCommandIsRefused(t *testing.T) {
	code, out, stderr := run("measure")
	if code != exitUsage || out != "" || !strings.Contains(stderr, `"measure"`) {
		t.Errorf("caliper measure = %d, stdout %q, stderr %q", code, out, stderr)
	}
}
