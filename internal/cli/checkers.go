package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/checkers"
	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
)

// runCheckers names the free checkers that fit a repository, and how to add
// each to the repository's own check. It runs none of them.
func runCheckers(c *call) int {
	t, fs := newTarget(c)
	from := fs.Int("from", 1, "the `checker` to start at")
	if code, ok := t.parse(); !ok {
		return code
	}
	t.findings = true
	m, err := t.read()
	if err != nil {
		return t.fail(err)
	}
	a := checkers.Of(m)
	if *from < 1 || *from > max(1, len(a.Fit)) {
		return t.refuse(fmt.Errorf("--from %d is not one of the %d checkers", *from, len(a.Fit)))
	}
	rows := make([]string, len(a.Fit))
	for i, f := range a.Fit {
		rows[i] = fitText(f)
	}
	fmt.Fprint(c.stdout, page(checkersHead(t, a), rows, *from, func(next int) string {
		return t.again("from", strconv.Itoa(next))
	}))
	return exitOK
}

// fetchKept brings what landings kept to a clone, which a plain one lacks.
const fetchKept = "git fetch origin " + read.KeptRef + ":" + read.KeptRef

func checkersHead(t *target, a checkers.Answer) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Free checkers that fit %s: %d. Each writes SARIF, which Caliper reads.\n", t.name(), len(a.Fit))
	if len(a.Ran) > 0 {
		fmt.Fprintf(&b, "Reported here: %s.\n", strings.Join(a.Ran, ", "))
	} else {
		b.WriteString("No linter or scanner has reported here.\n")
		if t.call.getenv(findingsVar) == "" {
			fmt.Fprintf(&b, "If this repository keeps its findings in git notes, this clone may lack them: %s\n", fetchKept)
		}
	}
	b.WriteString(`To add them:
- Keep a checker the repository already runs, and only have it write SARIF.
- Put each command in the repository's own check, and have that check make out/ first. Keep out/ out of git.
- A command passes when it only finds something, so old findings stop nothing, and fails when it cannot run.
  In a Makefile, write each $ as $$.
- Pin each checker's version, and install it wherever the check runs, the pipeline too.
- Set ` + findingsVar + `=out wherever caliper runs. This answer then names each checker that has reported.
  caliper shape --since <commit> --level file names what is new.
- A law in ` + laws.Path + ` may then stop a change that adds a finding: nothing-new-from, with the names as reported here.
Caliper ships no rule and runs no checker. The repository's own settings for each one decide what it reports.
`)
	return b.String()
}

// fitText is one checker. It is one row of many lines, so no page cuts it.
func fitText(f checkers.Fit) string {
	title := "\n" + f.Name + ": " + f.Finds
	if f.Ran {
		title += " (has reported)"
	}
	fits := "any repository"
	if len(f.For) > 0 {
		fits = few(f.For)
	}
	lines := []string{title, "  fits: " + fits, "  run: " + f.Command}
	if f.Needs != "" {
		lines = append(lines, "  needs: "+f.Needs)
	}
	return strings.Join(append(lines, "  license: "+f.License+", "+f.Home), "\n")
}

// hint asks for the line that names free checkers, on the first page of an
// answer about the repository as it stands. Where CALIPER_FINDINGS is set
// there are checkers, so that file is left alone: a fault in it is not this
// answer's.
func (t *target) hint(from int) {
	t.hints = from == 1 && t.at == "" && t.call.getenv(findingsVar) == ""
}

// firstRun is that line, and empty once any checker has reported.
func (t *target) firstRun(m *facts.Map) string {
	if !t.hints {
		return ""
	}
	a := checkers.Of(m)
	if len(a.Ran) > 0 || len(a.Fit) == 0 {
		return ""
	}
	names := make([]string, len(a.Fit))
	for i, f := range a.Fit {
		names[i] = f.Name
	}
	call := "caliper checkers"
	if t.repo != "." {
		call += " --repo " + quote(t.repo)
	}
	return fmt.Sprintf("No linter or scanner has reported here. Free ones that fit: %s. To add them: %s\n", strings.Join(names, ", "), call)
}
