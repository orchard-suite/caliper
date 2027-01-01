package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/cache"
	"github.com/orchard-suite/caliper/internal/grade"
	"github.com/orchard-suite/caliper/internal/read"
)

// aReviewer is the name an AI reviewer's findings go by. Every other checker
// is a scanner.
const aReviewer = "reviewer"

// The endings of what a run leaves beside each case: a checker's findings, or
// why it has none.
const (
	foundEnding  = ".sarif"
	failedEnding = ".failed"
)

// grading is one call of grade.
type grading struct {
	call                *call
	flags               *flag.FlagSet
	lay, score, fetched string
	missed              string
	open                bool
	reviews, from       int
	files               []string
	sets                []*grade.Set
	dirs                map[*grade.Set]string // where each set's file is
}

// runGrade scores checkers on flaws whose answers are known. It lays the
// cases out for them, or reads what they left. It runs none of them: that
// costs time and money, which scripts/known-flaws.sh caps.
func runGrade(c *call) int {
	g := &grading{call: c, flags: flag.NewFlagSet("caliper grade", flag.ContinueOnError), dirs: map[*grade.Set]string{}}
	g.flags.SetOutput(io.Discard)
	g.flags.StringVar(&g.lay, "lay", "", "write each case's code under this new `directory`, and print what to check")
	g.flags.StringVar(&g.score, "score", "", "score what the checkers left in this `directory`")
	g.flags.StringVar(&g.fetched, "fetched", "", "the `directory` the public sets were fetched to")
	g.flags.BoolVar(&g.open, "open", false, "leave the hidden cases out, to tune a reviewer; this is no grade")
	g.flags.IntVar(&g.reviews, "reviews", 0, "with --lay, the most cases to ask an AI reviewer of")
	g.flags.StringVar(&g.missed, "missed", "", "with --score, list every flaw this `checker` missed")
	g.flags.IntVar(&g.from, "from", 1, "with --missed, the `row` to start at")
	err := g.flags.Parse(c.args)
	g.files = g.flags.Args()
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(c.stderr, "Usage: caliper grade --lay DIR | --score DIR [flags] FILE...\n\nEach FILE holds cases. scripts/known-flaws.sh runs the whole of it.\n\n")
		g.flags.SetOutput(c.stderr)
		g.flags.PrintDefaults()
		return exitOK
	case err != nil:
	case (g.lay == "") == (g.score == ""):
		err = errors.New("say --lay or --score, and one of them alone")
	case len(g.files) == 0:
		err = errors.New("name a file of cases, after the flags")
	}
	if err != nil {
		fmt.Fprintf(c.stderr, "caliper grade: %v; run caliper grade --help\n", err)
		return exitUsage
	}
	if err = g.read(); err == nil && g.lay != "" {
		err = g.layOut()
	} else if err == nil {
		err = g.report()
	}
	if err != nil {
		fmt.Fprintf(c.stderr, "caliper grade: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// read reads the files of cases.
func (g *grading) read() error {
	var wrong []error
	from := map[string]string{}
	for _, file := range g.files {
		text, err := os.ReadFile(file)
		var s *grade.Set
		if err == nil {
			s, err = grade.Parse(text)
		}
		if err != nil {
			wrong = append(wrong, fmt.Errorf("%s: %w", file, err))
			continue
		}
		if other, held := from[s.Name]; held {
			wrong = append(wrong, fmt.Errorf("%s and %s are both the set %s", other, file, s.Name))
		}
		from[s.Name] = file
		if g.open && s.Hidden {
			continue
		}
		g.sets, g.dirs[s] = append(g.sets, s), filepath.Dir(file)
	}
	if len(wrong) == 0 && !g.open {
		if err := grade.HalfHidden(g.sets); err != nil {
			return fmt.Errorf("%w; --open leaves the hidden ones out, to tune on the rest", err)
		}
	}
	return errors.Join(wrong...)
}

// id names a case's directory. It says nothing of the case, since a reviewer
// sees it, and it changes when the case does, so no old reading is scored.
func id(s *grade.Set, c grade.Case) string {
	return cache.Key(s.Name, c.Text())[:12]
}

// at is where a case's code is, as its file names it.
func (g *grading) at(s *grade.Set, name string) (string, error) {
	if rest, home := strings.CutPrefix(name, "~/"); home {
		dir, err := os.UserHomeDir()
		return filepath.Join(dir, rest), err
	}
	switch {
	case filepath.IsAbs(name):
		return name, nil
	case s.Kind != grade.Public:
		return filepath.Join(g.dirs[s], name), nil
	case g.fetched == "":
		return "", errors.New("it is a public set, so say where it was fetched to with --fetched")
	}
	return filepath.Join(g.fetched, name), nil
}

// code answers a case's wanted files, and its answers in them.
func (g *grading) code(s *grade.Set, c grade.Case, want func(path string) bool) (map[string]string, grade.Answers, error) {
	files, err := g.tree(s, c, want)
	if err != nil {
		return nil, grade.Answers{}, err
	}
	a, err := c.Answers(files)
	return files, a, err
}

func (g *grading) tree(s *grade.Set, c grade.Case, want func(path string) bool) (map[string]string, error) {
	dir, err := g.at(s, c.Repository+c.Folder)
	if err != nil {
		return nil, err
	}
	if c.Folder != "" {
		return read.Folder(dir, want)
	}
	repo, err := read.Open(g.call.ctx, dir)
	if err != nil {
		return nil, err
	}
	rev := c.Fix
	if c.State == grade.Before {
		rev += "^"
	}
	return repo.Tree(g.call.ctx, rev, want)
}

// each hands over every case, and says which one failed.
func (g *grading) each(do func(s *grade.Set, c grade.Case) error) error {
	var wrong []error
	for _, s := range g.sets {
		for _, c := range s.Cases {
			if err := do(s, c); err != nil {
				wrong = append(wrong, fmt.Errorf("%s/%s: %w", s.Name, c.Name, err))
			}
		}
	}
	return errors.Join(wrong...)
}

// layOut writes each case's code, and prints a line for each: its directory's
// name, its language, whether to ask the reviewer, and its scope.
func (g *grading) layOut() error {
	asked := grade.Pick(g.reviews, g.sets)
	var lines []string
	err := g.each(func(s *grade.Set, c grade.Case) error {
		files, _, err := g.code(s, c, c.Lays)
		if err != nil {
			return err
		}
		for path, text := range files {
			files[path] = c.Clear(text)
		}
		who := "scan"
		if asked[s.Name+"/"+c.Name] {
			who = "review"
		}
		lines = append(lines, strings.Join([]string{id(s, c), c.Language, who, strings.Join(c.Scope, " ")}, "\t"))
		return read.LayTree(filepath.Join(g.lay, id(s, c), "tree"), files)
	})
	if err == nil {
		fmt.Fprintln(g.call.stdout, strings.Join(lines, "\n"))
	}
	return err
}

// reading is what a checker left of a case, as the engine takes it. What
// cannot be read in full is no reading, and the score says so.
func reading(text string) grade.Reading {
	named, doubts, err := read.Report([]byte(text))
	if err != nil {
		return grade.Reading{Failed: err.Error()}
	}
	r := grade.Reading{Doubts: doubts}
	for _, n := range named {
		f := grade.Finding{Weaknesses: n.Weaknesses}
		for _, l := range n.At {
			f.At = append(f.At, grade.Place(l))
		}
		r.Findings = append(r.Findings, f)
	}
	return r
}

// graded reads what every checker left of every case.
func (g *grading) graded() (cases []grade.Graded, checkers []string, err error) {
	err = g.each(func(s *grade.Set, c grade.Case) error {
		// An answer is always in the scope, so the rest of the code is not read.
		_, a, err := g.code(s, c, func(path string) bool { return c.Lays(path) && grade.Within(path, c.Scope) })
		if err != nil {
			return err
		}
		dir := filepath.Join(g.score, id(s, c))
		found, err := read.Left(dir, foundEnding)
		if err != nil {
			return fmt.Errorf("nothing was laid out for this case as it now stands: %w", err)
		}
		failed, err := read.Left(dir, failedEnding)
		if err != nil {
			return err
		}
		one := grade.Graded{Set: s, Case: c, Answers: a, Read: map[string]grade.Reading{}}
		for name, text := range found {
			one.Read[name] = reading(text)
		}
		for name, why := range failed {
			one.Read[name] = grade.Reading{Failed: strings.TrimSpace(why)}
		}
		for name := range one.Read {
			if !slices.Contains(checkers, name) {
				checkers = append(checkers, name)
			}
		}
		cases = append(cases, one)
		return nil
	})
	// A scanner reads every case, so one with nothing from it is said. The
	// reviewer is asked of some, and one it was asked of says why it failed.
	for _, one := range cases {
		for _, name := range checkers {
			if _, held := one.Read[name]; !held && name != aReviewer {
				one.Read[name] = grade.Reading{Failed: "it left nothing"}
			}
		}
	}
	slices.SortFunc(checkers, func(a, b string) int {
		if (a == aReviewer) != (b == aReviewer) { // the reviewer last
			return map[bool]int{true: 1, false: -1}[a == aReviewer]
		}
		return strings.Compare(a, b)
	})
	return cases, checkers, err
}

// kindNames say what each kind of set is, over its scores.
var kindNames = map[grade.Kind]string{
	grade.Own:    "Your own code. This is the grade.",
	grade.Public: "Public sets. A model may have read them and their answers, so this is no grade.",
	grade.MadeUp: "Made-up code. It shows what a checker can follow, and is no grade.",
}

func (g *grading) report() error {
	cases, checkers, err := g.graded()
	if err != nil {
		return err
	}
	if len(checkers) == 0 {
		return fmt.Errorf("no checker left anything in %s", g.score)
	}
	if g.missed != "" {
		return g.listMissed(cases, checkers)
	}
	var b strings.Builder
	if g.open {
		b.WriteString("The hidden cases are left out, so this is practice and no grade.\n")
	}
	for _, kind := range grade.Kinds {
		of := only(cases, func(c grade.Graded) bool { return c.Set.Kind == kind })
		if len(of) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s\n", kindNames[kind])
		var languages []string
		for _, c := range of {
			if !slices.Contains(languages, c.Case.Language) {
				languages = append(languages, c.Case.Language)
			}
		}
		slices.Sort(languages)
		for _, l := range languages {
			g.scores(&b, l, only(of, func(c grade.Graded) bool { return c.Case.Language == l }), checkers)
		}
	}
	fmt.Fprint(g.call.stdout, strings.TrimPrefix(b.String(), "\n"))
	return nil
}

func only(cases []grade.Graded, want func(grade.Graded) bool) []grade.Graded {
	return slices.DeleteFunc(slices.Clone(cases), func(c grade.Graded) bool { return !want(c) })
}

// scores writes one language's scores: each checker alone, and then each
// scanner with the reviewer over the cases both read.
func (g *grading) scores(b *strings.Builder, language string, cases []grade.Graded, checkers []string) {
	fmt.Fprintf(b, "  %s, %s\n", language, count(len(cases), "case", "cases"))
	for _, c := range checkers {
		t := grade.Score(cases, c)
		if t.Cases+len(t.Unread) == 0 {
			continue
		}
		fmt.Fprintf(b, "    %s alone: %s\n", c, tallyText(t))
		if t.Near > 0 {
			fmt.Fprintf(b, "      it was at %d more, and called them something else, which counts as missed\n", t.Near)
		}
		if t.Doubts > 0 {
			fmt.Fprintf(b, "      it said %s that it could not read a part or gave a rule up\n", count(t.Doubts, "time", "times"))
		}
		g.missedText(b, c, t.Missed)
		for _, u := range t.Unread {
			fmt.Fprintf(b, "      not read: %s\n", u)
		}
	}
	for _, c := range checkers {
		pair := []string{c, aReviewer}
		t := grade.ScoreOver(cases, pair, pair)
		if c == aReviewer || t.Cases == 0 {
			continue
		}
		fmt.Fprintf(b, "    %s and %s together: %s\n", c, aReviewer, tallyText(t))
		fmt.Fprintf(b, "      on those same cases, %s alone found %d and %s alone found %d\n",
			c, grade.ScoreOver(cases, pair, pair[:1]).Found, aReviewer, grade.ScoreOver(cases, pair, pair[1:]).Found)
		g.missedText(b, c+"+"+aReviewer, t.Missed)
	}
}

func tallyText(t grade.Tally) string {
	text := fmt.Sprintf("found %d of %s", t.Found, count(t.Flaws, "flaw", "flaws"))
	if t.HiddenFlaws > 0 {
		text += fmt.Sprintf(" (%d of the %d hidden)", t.HiddenFound, t.HiddenFlaws)
	}
	return text + fmt.Sprintf(", wrong at %d of %s, %d more not judged, in %s",
		t.Wrong, count(t.Safe, "safe place", "safe places"), t.Unjudged, count(t.Cases, "case", "cases"))
}

// missedShown is how many missed flaws a score names.
const missedShown = 12

func (g *grading) missedText(b *strings.Builder, checker string, missed []string) {
	if len(missed) == 0 {
		return
	}
	fmt.Fprintf(b, "      missed: %s", strings.Join(missed[:min(missedShown, len(missed))], ", "))
	if more := len(missed) - missedShown; more > 0 {
		fmt.Fprintf(b, ", and %d more: %s", more, g.again(checker, 1))
	}
	b.WriteString("\n")
}

// again is the call that lists what a checker missed, from a row on.
func (g *grading) again(checker string, from int) string {
	words := []string{"caliper", "grade", "--score", g.score}
	if g.fetched != "" {
		words = append(words, "--fetched", g.fetched)
	}
	if g.open {
		words = append(words, "--open")
	}
	words = append(words, "--missed", checker, "--from", strconv.Itoa(from))
	words = append(words, g.files...)
	for i, w := range words {
		words[i] = quote(w)
	}
	return strings.Join(words, " ")
}

func (g *grading) listMissed(cases []grade.Graded, checkers []string) error {
	who := strings.Split(g.missed, "+")
	for _, w := range who {
		if !slices.Contains(checkers, w) {
			return fmt.Errorf("no checker here is %q: there are %s", w, strings.Join(checkers, ", "))
		}
	}
	t := grade.Score(cases, who...)
	if g.from < 1 || g.from > max(1, len(t.Missed)) {
		return fmt.Errorf("--from %d is not one of the %d rows", g.from, len(t.Missed))
	}
	head := fmt.Sprintf("%s missed %d of %s, and %d of them are named here. A hidden one never is.\n",
		g.missed, t.Flaws-t.Found, count(t.Flaws, "flaw", "flaws"), len(t.Missed))
	fmt.Fprint(g.call.stdout, page(head, t.Missed, g.from, func(next int) string { return g.again(g.missed, next) }))
	return nil
}
