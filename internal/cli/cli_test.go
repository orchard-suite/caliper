package cli

import (
	"bytes"
	"strings"
	"testing"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, err bytes.Buffer
	code = Main(args, &out, &err)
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
