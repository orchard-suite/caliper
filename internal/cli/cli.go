// Package cli is Caliper's commands. A command parses its arguments and
// prints an answer; it holds no logic of its own.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
)

// Version is set at build time.
var Version = "dev"

// Exit codes every command keeps.
const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 2
	// exitStopped is the gate's alone: it ran, and the change may not land.
	exitStopped = 3
)

// command is one verb. The feature it belongs to is declared in orrery.yaml,
// and a test holds the two together.
type command struct {
	name    string
	aliases []string
	summary string
	// tool makes the verb an agent's tool too, named caliper_<verb>. It is
	// what an agent reads to pick the tool: what it answers, and when to ask.
	// Its arguments are the command's own flags and words.
	tool string
	run  func(c *call) int
}

// call is one run of a command, from a shell or from an agent.
type call struct {
	ctx            context.Context
	verb           string
	args           []string
	stdin          io.Reader
	stdout, stderr io.Writer
	// env answers what a variable holds, and is the process's own when nil.
	// Tests that run at once each give theirs.
	env func(name string) string
	// agent says an agent's tool asked, so the answer names calls of tools.
	agent bool
	// describe is set to learn what the command takes. It is handed that in
	// place of a run.
	describe func(t *target)
}

func (c *call) getenv(name string) string {
	if c.env == nil {
		return os.Getenv(name)
	}
	return c.env(name)
}

func (c command) answers(word string) bool {
	return c.name == word || slices.Contains(c.aliases, word)
}

// commands are every verb, in the order help lists them.
func commands() []command {
	return []command{
		{name: "hot", summary: "rank the modules that are big and change often", run: runHot,
			tool: "Rank a repository's modules by heat, which is how many commits touched one times the lines it holds now. " +
				"Ask it where work piles up, and what to look at first."},
		{name: "shape", summary: "show the layout, or every fact that changed since a commit", run: runShape,
			tool: "Show a repository's layout: its units in layers, how much each is used, its cycles, and the cheapest links to cut. " +
				"With since, name what is new, gone, or changed since that commit instead. " +
				"Ask it to learn a repository, and after a change to see what the change did to the structure."},
		{name: "ties", summary: "say what a part ties together, and what a change to it can reach", run: runTies,
			tool: "Say what a file, package, or directory ties together: what uses it, what it uses, what changes with it, " +
				"which laws bind it, and what a change to it can reach, with the tests behind that. Ask it before you change code. " +
				"With no part, it lists files that change together with no link."},
		{name: "check", summary: "say what a change breaks, or what an import would before anyone writes it", run: runCheck,
			tool: "Say if a change breaks the repository's laws or makes a cycle, with each new break's fix. " +
				"With no arguments it checks your edits; with part and uses, an import not yet written."},
		{name: "gate", summary: "stop a change that breaks a law anew or grew past its plan, before it lands", run: runGate},
		{name: "plan", summary: "print a plan of the parts a change will touch, for someone to agree to", run: runPlan},
		{name: "laws", summary: "show the repository's own laws, and what breaks each", run: runLaws},
		{name: "review", summary: "show what the AI reviewer found and which parts it read, or check what it claims", run: runReview},
		{name: "rule", summary: "prove that a scanner rule finds a security flaw that was fixed, and passes its fix", run: runRule},
		{name: "checkers", summary: "name the free linters and scanners that fit, and how to add them", run: runCheckers},
		{name: "keep", summary: "print what git cannot give again about HEAD, for a landing to keep", run: runKeep},
		{name: "push", summary: "send HEAD's numbers and laws to an Orrery catalog, after a landing", run: runPush},
		{name: "hook", summary: "answer an agent's runtime after an edit: which laws it broke, and the fix", run: runHook},
		{name: "grade", summary: "score a scanner and an AI reviewer on security flaws whose answers are known", run: runGrade},
		{name: "mcp", summary: "serve the agent tools on standard input and output (MCP)", run: runMCP},
		{name: "help", aliases: []string{"-h", "--help"}, summary: "print this help", run: runHelp},
		{name: "version", aliases: []string{"-v", "--version"}, summary: "print the version", run: runVersion},
	}
}

// Main runs one command and answers its exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	return runIn(nil, args, stdout, stderr)
}

func runIn(env func(name string) string, args []string, stdout, stderr io.Writer) int {
	// Stopped by hand, a command still clears away what it wrote.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(args) == 0 {
		args = []string{"help"}
	}
	for _, c := range commands() {
		if c.answers(args[0]) {
			return c.run(&call{ctx: ctx, verb: c.name, args: args[1:], stdin: os.Stdin, stdout: stdout, stderr: stderr, env: env})
		}
	}
	fmt.Fprintf(stderr, "caliper: unknown command %q; run caliper help\n", args[0])
	return exitUsage
}

func runHelp(c *call) int {
	var b strings.Builder
	b.WriteString("Caliper maps how a repository's code depends on itself.\n\nUsage:\n")
	for _, each := range commands() {
		fmt.Fprintf(&b, "  caliper %-10s %s\n", each.name, each.summary)
	}
	fmt.Fprint(c.stdout, b.String())
	return exitOK
}

func runVersion(c *call) int {
	fmt.Fprintln(c.stdout, "caliper", Version)
	return exitOK
}
