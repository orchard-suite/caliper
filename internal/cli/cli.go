// Package cli is Caliper's commands. A command parses its arguments and
// prints an answer; it holds no logic of its own.
package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// Version is set at build time.
var Version = "dev"

// Exit codes every command keeps.
const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 2
)

// command is one verb on the command line. The feature it belongs to is
// declared in orrery.yaml, and a test holds the two together.
type command struct {
	name    string
	aliases []string
	summary string
	run     func(args []string, stdout, stderr io.Writer) int
}

func (c command) answers(word string) bool {
	return c.name == word || slices.Contains(c.aliases, word)
}

// commands are every verb, in the order help lists them.
func commands() []command {
	return []command{
		{name: "hot", summary: "rank the modules that are big and change often", run: runHot},
		{name: "shape", summary: "say how many modules a typical change touches", run: runShape},
		{name: "ties", summary: "show files that change together with no link between them", run: runTies},
		{name: "help", aliases: []string{"-h", "--help"}, summary: "print this help", run: runHelp},
		{name: "version", aliases: []string{"-v", "--version"}, summary: "print the version", run: runVersion},
	}
}

// Main runs one command and answers its exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runHelp(nil, stdout, stderr)
	}
	for _, c := range commands() {
		if c.answers(args[0]) {
			return c.run(args[1:], stdout, stderr)
		}
	}
	fmt.Fprintf(stderr, "caliper: unknown command %q; run caliper help\n", args[0])
	return exitUsage
}

func runHelp(_ []string, stdout, _ io.Writer) int {
	var b strings.Builder
	b.WriteString("Caliper maps how a repository's code depends on itself.\n\nUsage:\n")
	for _, c := range commands() {
		fmt.Fprintf(&b, "  caliper %-10s %s\n", c.name, c.summary)
	}
	fmt.Fprint(stdout, b.String())
	return exitOK
}

func runVersion(_ []string, stdout, _ io.Writer) int {
	fmt.Fprintln(stdout, "caliper", Version)
	return exitOK
}
