package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/read"
)

// target is the commit a command reads, and the flags every command that
// reads one shares.
type target struct {
	verb     string
	at, repo string
	commit   string // the full id of at, once read
	shallow  bool   // the clone lacks older history, once read
}

// newTarget answers a command's flags with the shared ones on them.
func newTarget(verb string, stderr io.Writer) (*target, *flag.FlagSet) {
	t := &target{verb: verb}
	fs := flag.NewFlagSet("caliper "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&t.at, "at", "HEAD", "the `commit` to read")
	fs.StringVar(&t.repo, "repo", ".", "a `directory` in the repository to read")
	return t, fs
}

// parse reads the arguments, at most most of them words that are no flag.
// Its second answer is false when the command is over, with the exit code.
func (t *target) parse(fs *flag.FlagSet, args []string, most int) (code int, ok bool) {
	switch err := fs.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return exitOK, false
	case err != nil:
		return exitUsage, false
	case fs.NArg() > most:
		return refuse(fs.Output(), t.verb, fmt.Errorf("%q is one word too many", fs.Arg(most))), false
	}
	return exitOK, true
}

// rootsVar names the variable that says which file holds the company's list
// of its Terraform roots, in the order it runs them.
const rootsVar = "CALIPER_ROOTS"

// read answers the map of the commit asked for: its code, in every language
// Caliper reads, and the facts of the readers named.
func (t *target) read(readers ...read.Reader) (*facts.Map, error) {
	ctx := context.Background()
	c, err := read.Open(ctx, t.repo)
	if err != nil {
		return nil, err
	}
	if t.commit, err = c.Commit(ctx, t.at); err != nil {
		return nil, err
	}
	if t.shallow, err = c.Shallow(); err != nil {
		return nil, err
	}
	m, err := c.At(ctx, t.commit, append(readers, read.Code...)...)
	if err != nil {
		return nil, err
	}
	if err := read.RootOrder(m, os.Getenv(rootsVar)); err != nil {
		return nil, fmt.Errorf("%s: %w", rootsVar, err)
	}
	return m, nil
}

// again is the call that reads the same commit once more, with more words
// after it. It names the commit by its id, so the next page is of the same
// answer after someone commits.
func (t *target) again(more string) string {
	call := "caliper " + t.verb + " --at " + t.commit
	if t.repo != "." {
		call += " --repo " + quote(t.repo)
	}
	return call + " " + more
}

// quote writes one word for a shell.
func quote(word string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+=:,@", r)
	}
	if word != "" && strings.TrimLeftFunc(word, plain) == "" {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

func fail(stderr io.Writer, verb string, err error) int {
	fmt.Fprintf(stderr, "caliper %s: %v\n", verb, err)
	return exitFailed
}

func refuse(stderr io.Writer, verb string, err error) int {
	fmt.Fprintf(stderr, "caliper %s: %v; run caliper %s --help\n", verb, err, verb)
	return exitUsage
}
