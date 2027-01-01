// Package grade is the engine that scores what checkers found against flaws
// whose answers are known. A checker is a code scanner, or an AI reviewer. It
// works on the text it is handed: the files that hold the cases, the code of
// each case, and the findings each checker left. It runs nothing, and prints
// nothing.
package grade

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Kind is where a set's code comes from. Each kind is scored apart: a model
// may have read public code and its answers, so only an organization's own
// past is the grade.
type Kind string

// The kinds of set.
const (
	Own    Kind = "own"
	Public Kind = "public"
	MadeUp Kind = "made-up"
)

// Kinds are all of them, in the order they are shown.
var Kinds = []Kind{Own, Public, MadeUp}

// State is which side of its fix a case is read on.
type State string

// The states. Before is the commit before the fix, where the flaw is. Fixed
// is the fix itself, where naming that flaw is a false alarm.
const (
	Before State = "before"
	Fixed  State = "fixed"
)

// Set is one file of cases.
type Set struct {
	Name string
	Kind Kind
	// Hidden says the answers are kept from whoever tunes a reviewer: a score
	// counts them, and never names them.
	Hidden bool
	// ScannerOnly is why no reviewer is asked of these cases, and is empty
	// when one is.
	ScannerOnly string
	Cases       []Case
}

// Case is some code, and what is known to be wrong with it.
type Case struct {
	Name     string
	Language string
	// Repository is a clone, and Fix the commit that ended the flaw.
	// Folder is the code itself, where it has no history.
	Repository, Fix, Folder string
	State                   State
	// Only and Hide say what of the code is laid out: all of it but what Hide
	// names, and only what Only names when it names something.
	Only, Hide []string
	// Scope is where the checkers are asked to look.
	Scope []string
	// Clean says nothing is wrong in the scope, so any finding there is.
	Clean bool
	Flaws []Flaw
	// Safe are places that are right, and look as if they were not.
	Safe  []Flaw
	Marks *Marks
	// Tidy is what to take out of each line before anyone reads it, such as a
	// comment that gives the answer away.
	Tidy *regexp.Regexp
	text string
}

// Text is the case as its file wrote it, so two cases that read the same are
// one.
func (c Case) Text() string { return c.text }

// Flaw is one thing that is wrong, or that is right and must not be named.
type Flaw struct {
	Name string
	Says string
	// Weaknesses are the CWE numbers a finding may call it by. None means any.
	Weaknesses []int
	At         []Place
}

// Place is some lines of a file. Last is the last of them.
type Place struct {
	Path        string
	First, Last int
}

// Marks say how to find the answers in code that carries them, as a public
// set does.
type Marks struct {
	// Head finds the line a method starts on, and its first group is the
	// method's name. What FlawIn and SafeIn match is "<path>:<method>", and
	// Test's first group is the name of the test a file belongs to.
	Head, FlawIn, SafeIn, Test *regexp.Regexp
	Weaknesses                 []int
	// Line finds a line that is wrong, and its first group holds the names of
	// the flaws it is part of. Near is how many lines off a finding may be.
	Line  *regexp.Regexp
	Near  int
	Names map[string][]int
}

// The case file as it is written.
type (
	setText struct {
		Name        string     `yaml:"name"`
		Kind        Kind       `yaml:"kind"`
		Hidden      bool       `yaml:"hidden"`
		ScannerOnly string     `yaml:"scanner-only"`
		Cases       []caseText `yaml:"cases"`
	}
	caseText struct {
		Name       string     `yaml:"name"`
		Language   string     `yaml:"language"`
		Repository string     `yaml:"repository"`
		Fix        string     `yaml:"fix"`
		Folder     string     `yaml:"folder"`
		State      State      `yaml:"state"`
		Only       []string   `yaml:"only"`
		Hide       []string   `yaml:"hide"`
		Scope      []string   `yaml:"scope"`
		Clean      bool       `yaml:"clean"`
		Flaws      []flawText `yaml:"flaws"`
		Safe       []flawText `yaml:"safe"`
		Marks      *marksText `yaml:"marks"`
		Tidy       string     `yaml:"tidy"`
	}
	flawText struct {
		Name string   `yaml:"name"`
		Says string   `yaml:"says"`
		CWE  []string `yaml:"cwe"`
		At   []string `yaml:"at"`
	}
	marksText struct {
		Head   string              `yaml:"method"`
		FlawIn string              `yaml:"flaw-in"`
		SafeIn string              `yaml:"safe-in"`
		Test   string              `yaml:"test"`
		CWE    []string            `yaml:"cwe"`
		Line   string              `yaml:"line"`
		Near   int                 `yaml:"near"`
		Names  map[string][]string `yaml:"names"`
	}
)

// unknown is how the YAML library says a key is not one it was told of.
var unknown = regexp.MustCompile(`field (\S+) not found in type \S+`)

// Parse reads a file of cases. It refuses the whole file when one case is
// wrong, and says everything that is wrong at once: a case that is passed
// over would read as a score over more than it covers.
func Parse(text []byte) (*Set, error) {
	from := yaml.NewDecoder(bytes.NewReader(text))
	from.KnownFields(true)
	var t setText
	if err := from.Decode(&t); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("it holds no cases")
		}
		return nil, errors.New(unknown.ReplaceAllString(err.Error(), "$1 is no key here"))
	}
	s := &Set{Name: t.Name, Kind: t.Kind, Hidden: t.Hidden, ScannerOnly: t.ScannerOnly}
	var wrong []error
	say := func(format string, args ...any) { wrong = append(wrong, fmt.Errorf(format, args...)) }
	if t.Name == "" {
		say("the set has no name")
	}
	if !slices.Contains(Kinds, t.Kind) {
		say("kind is %q, and must be own, public, or made-up", t.Kind)
	}
	if t.Hidden && t.Kind != Own {
		say("only an organization's own answers can be hidden: everyone can read the others")
	}
	if len(t.Cases) == 0 {
		say("it holds no cases")
	}
	names := map[string]bool{}
	for i, each := range t.Cases {
		c, errs := each.read()
		name := c.Name
		if name == "" {
			name = "case " + strconv.Itoa(i+1)
			errs = append(errs, errors.New("it has no name"))
		}
		if names[name] {
			errs = append(errs, errors.New("another case has its name"))
		}
		names[name] = true
		text, err := yaml.Marshal(each)
		if err != nil {
			errs = append(errs, err)
		}
		c.text = string(text)
		for _, err := range errs {
			say("%s: %w", name, err)
		}
		s.Cases = append(s.Cases, c)
	}
	return s, errors.Join(wrong...)
}

func (t caseText) read() (Case, []error) {
	c := Case{Name: t.Name, Language: t.Language, Repository: t.Repository, Fix: t.Fix, Folder: t.Folder,
		State: t.State, Only: t.Only, Hide: t.Hide, Scope: t.Scope, Clean: t.Clean}
	var wrong []error
	say := func(format string, args ...any) { wrong = append(wrong, fmt.Errorf(format, args...)) }
	if c.Language == "" {
		say("it names no language")
	}
	if (c.Repository == "") == (c.Folder == "") {
		say("it names a repository or a folder, and one of them alone")
	}
	if c.Repository != "" && c.Fix == "" {
		say("it names no fix")
	}
	if c.Folder != "" && c.Fix+string(c.State) != "" {
		say("a folder has no history, so it has no fix and no state")
	}
	if c.State == "" {
		c.State = Before
	}
	if c.State != Before && c.State != Fixed {
		say("state is %q, and must be before or fixed", c.State)
	}
	if len(c.Scope) == 0 {
		say("it has no scope: name where the checkers are asked to look")
	}
	for _, p := range slices.Concat(c.Scope, c.Only, c.Hide) {
		if p != path.Clean(p) || path.IsAbs(p) || strings.HasPrefix(p, "..") {
			say("%q is no path from the root of the code", p)
		}
	}
	var err error
	if c.Tidy, err = pattern(t.Tidy); err != nil {
		say("tidy: %w", err)
	}
	c.Flaws, c.Safe = readFlaws(t.Flaws, say), readFlaws(t.Safe, say)
	for _, f := range c.Flaws {
		if f.Name == "" || len(f.Weaknesses) == 0 {
			say("each flaw needs a name and its cwe")
		}
	}
	if t.Marks != nil {
		c.Marks = t.Marks.read(say)
	}
	kinds := 0
	for _, has := range []bool{c.Clean, len(c.Flaws)+len(c.Safe) > 0, c.Marks != nil} {
		if has {
			kinds++
		}
	}
	if kinds != 1 {
		say("its answer is one of three things: clean, its flaws and safe places, or marks")
	}
	if c.State == Fixed && len(c.Flaws) > 0 {
		say("it is read at its fix, so its flaws are gone: name those places under safe")
	}
	return c, wrong
}

func readFlaws(from []flawText, say func(string, ...any)) []Flaw {
	var flaws []Flaw
	for _, t := range from {
		f := Flaw{Name: t.Name, Says: t.Says, Weaknesses: readWeaknesses(t.CWE, say)}
		if len(t.At) == 0 {
			say("%q is at no place", t.Name)
		}
		for _, at := range t.At {
			p, err := readPlace(at)
			if err != nil {
				say("%w", err)
			}
			f.At = append(f.At, p)
		}
		flaws = append(flaws, f)
	}
	return flaws
}

// readPlace reads "<path>:<first>-<last>", or "<path>:<line>".
func readPlace(text string) (Place, error) {
	i := strings.LastIndex(text, ":")
	if i > 0 {
		first, last, ranged := strings.Cut(text[i+1:], "-")
		if !ranged {
			last = first
		}
		a, err := strconv.Atoi(first)
		b, err2 := strconv.Atoi(last)
		if err == nil && err2 == nil && 0 < a && a <= b {
			return Place{text[:i], a, b}, nil
		}
	}
	return Place{}, fmt.Errorf("%q is no place: write <file>:<first line>-<last line>", text)
}

func readWeaknesses(from []string, say func(string, ...any)) []int {
	var out []int
	for _, t := range from {
		n, err := strconv.Atoi(strings.TrimPrefix(t, "CWE-"))
		if err != nil {
			say("%q is no weakness: write CWE-<number>", t)
		}
		out = append(out, n)
	}
	return out
}

func (t marksText) read(say func(string, ...any)) *Marks {
	m := &Marks{Near: t.Near, Weaknesses: readWeaknesses(t.CWE, say), Names: map[string][]int{}}
	for _, name := range slices.Sorted(maps.Keys(t.Names)) {
		m.Names[name] = readWeaknesses(t.Names[name], say)
	}
	for _, p := range []struct {
		into   **regexp.Regexp
		text   string
		groups int
	}{{&m.Head, t.Head, 1}, {&m.FlawIn, t.FlawIn, 0}, {&m.SafeIn, t.SafeIn, 0}, {&m.Test, t.Test, 1}, {&m.Line, t.Line, 1}} {
		got, err := pattern(p.text)
		if err != nil {
			say("marks: %w", err)
		} else if got != nil && got.NumSubexp() < p.groups {
			say("marks: %q needs a group in brackets", p.text)
		}
		*p.into = got
	}
	if methods := m.Head != nil && m.FlawIn != nil && m.SafeIn != nil && m.Test != nil; methods == (m.Line != nil) {
		say("marks: name a line, or a method with flaw-in, safe-in, and test")
	}
	return m
}

func pattern(text string) (*regexp.Regexp, error) {
	if text == "" {
		return nil, nil
	}
	return regexp.Compile(text)
}

// Within says a path is one of some paths, or in one of them.
func Within(p string, paths []string) bool {
	return slices.ContainsFunc(paths, func(dir string) bool {
		return dir == "." || p == dir || strings.HasPrefix(p, dir+"/")
	})
}

// Lays says a file is laid out for the checkers.
func (c Case) Lays(p string) bool {
	return (len(c.Only) == 0 || Within(p, c.Only)) && !Within(p, c.Hide)
}

// HalfHidden says what is wrong with how a grade's own answers are split:
// in each language at least half must be hidden, so a reviewer tuned to the
// open ones shows it. One case over is no fault.
func HalfHidden(sets []*Set) error {
	open, hidden := map[string]int{}, map[string]int{}
	for _, s := range sets {
		for _, c := range s.Cases {
			switch {
			case s.Kind != Own:
			case s.Hidden:
				hidden[c.Language]++
			default:
				open[c.Language]++
			}
		}
	}
	var wrong []error
	for _, l := range slices.Sorted(maps.Keys(open)) {
		if hidden[l]+1 < open[l] {
			wrong = append(wrong, fmt.Errorf("%s has %d open cases of your own and %d hidden ones: a grade needs half of them hidden", l, open[l], hidden[l]))
		}
	}
	return errors.Join(wrong...)
}
