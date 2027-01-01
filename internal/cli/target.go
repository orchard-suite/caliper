package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/read"
	"github.com/orchard-suite/caliper/internal/review"
)

// target is what a command reads: a repository's working tree, or one of its
// commits. It holds the flags every command that reads one shares.
type target struct {
	call     *call
	flags    *flag.FlagSet
	at, repo string
	takes    string // what the command's one word is, and empty when it takes none
	about    string // what to say of that word
	word     string // the word it was given
	commit   string // the full id of what was read, once read
	head     string // the commit a working tree is checked out at, once read
	edited   bool   // it is a working tree with edits, once read
	shallow  bool   // the clone lacks older history, once read
	// findings says the answer tells of what checkers found. A findings file
	// can be large, and one that does not read stops the command, so only such
	// an answer waits for it.
	findings bool
	// reviews says the answer tells of what the AI reviewer found or read.
	// Nothing that stops a change sets it.
	reviews bool
	// record is the last review made in this clone as it stands at what was
	// read, and nil when there is none or nothing asked for it.
	record *review.Record
	// onto is the commit a change lands on, for the gate alone: the one that
	// ontoVar speaks for.
	onto string
	// hints says the answer's head may name free checkers, and after the read
	// that what the last landing kept could be asked.
	hints bool
}

// newTarget answers a command's flags with the shared ones on them.
func newTarget(c *call) (*target, *flag.FlagSet) {
	t := &target{call: c, flags: flag.NewFlagSet("caliper "+c.verb, flag.ContinueOnError)}
	t.flags.SetOutput(io.Discard) // parse prints what went wrong, once
	t.flags.StringVar(&t.at, "at", "", "a `commit` to read; left out, the working tree as it stands, edits and all")
	t.flags.StringVar(&t.repo, "repo", ".", "a `directory` in the repository to read; left out, the one this runs in")
	return t, t.flags
}

// takesWord says the command takes one word that is no flag.
func (t *target) takesWord(name, about string) { t.takes, t.about = name, about }

// parse reads the arguments. Flags and the word come in any order. Its
// second answer is false when the command is over, with the exit code.
func (t *target) parse() (code int, ok bool) {
	if t.call.describe != nil {
		t.call.describe(t)
		return exitOK, false
	}
	rest, words := t.call.args, []string(nil)
	if i := slices.Index(rest, "--"); i >= 0 {
		rest, words = rest[:i], rest[i+1:]
	}
	var before []string
	for {
		err := t.flags.Parse(rest)
		if errors.Is(err, flag.ErrHelp) {
			t.help()
			return exitOK, false
		} else if err != nil {
			return t.refuse(err), false
		}
		if t.flags.NArg() == 0 {
			break
		}
		before, rest = append(before, t.flags.Arg(0)), t.flags.Args()[1:]
	}
	words = append(before, words...)
	most := 0
	if t.takes != "" {
		most = 1
	}
	if len(words) > most {
		return t.refuse(fmt.Errorf("%q is one word too many", words[most])), false
	}
	if len(words) == 1 {
		t.word = words[0]
	}
	return exitOK, true
}

func (t *target) help() {
	out := t.call.stderr
	if t.takes == "" {
		fmt.Fprintf(out, "Usage: caliper %s [flags]\n\n", t.call.verb)
	} else {
		fmt.Fprintf(out, "Usage: caliper %s [flags] [%s]\n\nThe %s is %s.\n\n", t.call.verb, t.takes, t.takes, t.about)
	}
	t.flags.SetOutput(out)
	t.flags.PrintDefaults()
}

// rootsVar names the variable that says which file holds the company's list
// of its Terraform roots, in the order it runs them.
const rootsVar = "CALIPER_ROOTS"

// plansVar names the variable that says which folder holds the records the
// infra tool wrote beside each apply.
const plansVar = "CALIPER_PLANS"

// findingsVar names the variable that says which file or folder holds the
// SARIF the repository's own checkers left.
const findingsVar = "CALIPER_FINDINGS"

// ontoVar names the variable that says which file or folder holds the SARIF
// the same checkers left on the tree a change lands on.
const ontoVar = "CALIPER_FINDINGS_ONTO"

// read answers the map of what was asked for: its code, in every language
// Caliper reads, and the facts of the readers named.
func (t *target) read(readers ...read.Reader) (m *facts.Map, err error) {
	err = t.open(func(c *read.Checkout) error {
		m, err = t.mapOf(c, t.commit, readers)
		return err
	})
	return m, err
}

// before is another commit, to compare what was read with.
type before struct {
	commit  string
	m       *facts.Map
	carried *facts.Carried // m, under the names of what was read
}

// compare reads what was asked for, as read does, and the commit a revision
// names beside it.
func (t *target) compare(rev string, readers ...read.Reader) (was *before, m *facts.Map, err error) {
	err = t.open(func(c *read.Checkout) error {
		commit, err := c.Commit(t.call.ctx, rev)
		if err != nil {
			return err
		}
		was, m, err = t.beside(c, commit, readers)
		return err
	})
	return was, m, err
}

// beside reads what was asked for and another commit, from an open checkout.
func (t *target) beside(c *read.Checkout, commit string, readers []read.Reader) (*before, *facts.Map, error) {
	was := &before{commit: commit}
	// The two share nothing but the cache, so they are read at once.
	then := make(chan error, 1)
	go func() {
		var err error
		was.m, err = t.mapOf(c, commit, readers)
		then <- err
	}()
	m, err := t.mapOf(c, t.commit, readers)
	if err := errors.Join(<-then, err); err != nil {
		return nil, nil, err
	}
	was.carried, err = c.Carry(t.call.ctx, was.m, commit, t.commit)
	return was, m, err
}

// open finds what was asked for and hands over the checkout to read it from,
// which holds the edits of a working tree only until use returns.
func (t *target) open(use func(c *read.Checkout) error) (err error) {
	ctx := t.call.ctx
	c, err := read.Open(ctx, t.repo)
	if err != nil {
		return err
	}
	if t.shallow, err = c.Shallow(); err != nil {
		return err
	}
	if t.at != "" {
		t.commit, err = c.Commit(ctx, t.at)
	} else {
		var now *read.Working
		if now, err = c.Working(ctx); err == nil {
			defer func() { err = errors.Join(err, now.Close()) }()
			c, t.commit, t.head, t.edited = now.Checkout, now.Commit, now.Head, now.Edited
		}
	}
	if err != nil {
		return err
	}
	return use(c)
}

// mapOf reads one commit.
func (t *target) mapOf(c *read.Checkout, commit string, readers []read.Reader) (*facts.Map, error) {
	// The last landing's note is read beside the code, so it adds no wait.
	ran := make(chan *facts.Map, 1)
	if t.hints {
		go func() {
			// A note that does not read costs the hint, and never the answer.
			m, _ := c.Ran(t.call.ctx, commit)
			ran <- m
		}()
	}
	m, err := c.At(t.call.ctx, commit, slices.Concat(readers, read.Code)...)
	if err != nil {
		return nil, err
	}
	if err := c.Plans(t.call.ctx, m, commit, t.call.getenv(plansVar)); err != nil {
		return nil, fmt.Errorf("the plans reader: %w", err)
	}
	if there := t.call.getenv(ontoVar); t.findings && there != "" && commit == t.onto {
		if err := c.FindingsThere(t.call.ctx, m, commit, there); err != nil {
			return nil, fmt.Errorf("the findings reader: %s: %w", ontoVar, err)
		}
	} else if t.findings {
		if err := c.Findings(t.call.ctx, m, commit, t.call.getenv(findingsVar)); err != nil {
			return nil, fmt.Errorf("the findings reader: %w", err)
		}
	}
	if t.reviews {
		if err := t.addReview(c, m, commit); err != nil {
			return nil, err
		}
	}
	if t.hints {
		looked := <-ran
		if t.hints = looked != nil; t.hints {
			if err := m.Merge(looked); err != nil {
				return nil, err
			}
		}
	}
	if err := read.RootOrder(m, t.call.getenv(rootsVar)); err != nil {
		return nil, fmt.Errorf("%s: %w", rootsVar, err)
	}
	return m, nil
}

// checked says the findings brought are of what was read, and not of another
// tree. Only then can they tell what the checkers find in it.
func (t *target) checked(c *read.Checkout) (bool, error) {
	if t.call.getenv(findingsVar) == "" {
		return false, nil
	}
	if t.at != "" {
		// A checker reads the files as they lie there, so with edits it never
		// saw HEAD.
		now, err := c.Working(t.call.ctx)
		if err != nil {
			return false, err
		}
		if err := now.Close(); err != nil || now.Edited {
			return false, err
		}
	}
	return c.Now(t.call.ctx, t.commit)
}

// name says what was read, in a few words. A working tree with edits goes by
// the commit that would hold them, so two answers of the same edits show it.
func (t *target) name() string {
	if t.edited {
		return fmt.Sprintf("%.12s (the working tree, with edits not committed)", t.commit)
	}
	return fmt.Sprintf("%.12s", t.commit)
}

// again is this same call with some flags set anew, each a name and then its
// value. It names the commit by its id, so the next page is of the same
// answer after someone commits. Edits have no name to ask by, so a call on
// them reads them as they then are.
func (t *target) again(set ...string) string {
	args := []string{}
	if t.at != "" || !t.edited {
		args = append(args, "at", t.commit)
	}
	t.flags.Visit(func(f *flag.Flag) {
		if f.Name != "at" && !slices.Contains(set, f.Name) {
			args = append(args, f.Name, f.Value.String())
		}
	})
	args = append(args, set...)
	if t.call.agent {
		return t.toolCall(args)
	}
	line := "caliper " + t.call.verb
	for i := 0; i < len(args); i += 2 {
		line += " --" + args[i] + " " + quote(args[i+1])
	}
	if t.word != "" {
		line += " -- " + quote(t.word)
	}
	return line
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

func (t *target) fail(err error) int {
	fmt.Fprintf(t.call.stderr, "caliper %s: %v\n", t.call.verb, err)
	return exitFailed
}

func (t *target) refuse(err error) int {
	hint := "; run caliper " + t.call.verb + " --help"
	if t.call.agent {
		hint = ""
	}
	fmt.Fprintf(t.call.stderr, "caliper %s: %v%s\n", t.call.verb, err, hint)
	return exitUsage
}
