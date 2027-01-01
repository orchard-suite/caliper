// Package review is the engine behind Caliper's AI reviewer. A model reads the
// code and claims what is wrong; this engine holds each claim to the code,
// settles it by what a second model said, and says which parts were read. It
// calls no model, works on values and the map alone, and prints nothing.
package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Method is the version of the method the model follows, which is the text of
// the two prompts in skills/security-review. Raise it when they change: every
// part is then due to be read again.
const Method = 1

// Step is one line on the way from where a request enters to where the harm is
// done.
type Step struct {
	File string `json:"file"`
	Line int    `json:"line"`
	// Code is what the model says the line holds. It is checked and never kept:
	// it may hold a secret.
	Code string `json:"code,omitempty"`
	Does string `json:"does,omitempty"`
	// Print tells the line again at another commit, by what it holds.
	Print string `json:"print,omitempty"`
}

// Span is the lines a flaw is on.
type Span struct {
	File  string `json:"file"`
	First int    `json:"first_line"`
	Last  int    `json:"last_line"`
}

// Claim is one flaw a model says is there.
type Claim struct {
	// Name is what the claim goes by from its first review on, whatever its code
	// does after. A scanner rule names the finding it came from by it.
	Name       string `json:"name,omitempty"`
	Weaknesses []int  `json:"cwe"`
	Says       string `json:"says"`
	Gains      string `json:"gains"`
	At         Span   `json:"at"`
	// Path is every step from where the caller or the value comes in to where
	// the harm is done.
	Path []Step `json:"path"`
}

// Rule names the kind of flaw, by the first weakness the claim goes by.
func (c Claim) Rule() string { return fmt.Sprintf("CWE-%d", c.Weaknesses[0]) }

// named answers the claim with its name. The name is worked out once, from
// where the claim first was, and kept: what it holds is no secret.
func (c Claim) named() Claim {
	if c.Name == "" {
		text := fmt.Sprintf("%s:%d-%d", c.At.File, c.At.First, c.At.Last)
		for _, s := range c.Path {
			text += " " + s.File + " " + s.Print
		}
		c.Name = c.Rule() + "-" + printOf(text)[:12]
	}
	return c
}

// Pass is what one conversation with a model left.
type Pass struct {
	Model string
	// Read are the files it opened, as its own transcript tells, and not what
	// it says it read.
	Read []string
	// Entries are where requests enter, each as a step.
	Entries  []Step
	Claims   []Claim
	Verdicts []Verdict
}

// Verdict is what the second model says of one question it was asked.
type Verdict struct {
	ID    string `json:"id"`
	Word  string `json:"verdict"`
	Why   string `json:"why"`
	Guard *Step  `json:"guard"`
}

// What a second model may say of a claim.
const (
	saysWrong  = "wrong"
	saysStands = "stands"
)

// ReadPass reads the transcript an agent's runtime wrote: a line of JSON for
// each thing that happened, and the answer last. within answers a path as the
// repository names it. A transcript with no answer is an error, since a
// conversation that was cut off must not read as one that found nothing.
func ReadPass(transcript []byte, within func(path string) string) (Pass, error) {
	var p Pass
	answered := false
	why := "it holds no answer"
	opened := map[string]string{} // each file a call asked for, by the call
	// An answer is a call too. One whose cost met the cap has no result that
	// holds it, and it is whole all the same.
	var given json.RawMessage
	var giver string
	take := func(answer json.RawMessage) error {
		var a struct {
			Entries  []Step    `json:"entries"`
			Findings []Claim   `json:"findings"`
			Verdicts []Verdict `json:"verdicts"`
		}
		if err := json.Unmarshal(answer, &a); err != nil {
			return fmt.Errorf("its answer does not read: %w", err)
		}
		p.Entries, p.Claims, p.Verdicts, answered = a.Entries, a.Findings, a.Verdicts, true
		return nil
	}
	for line := range bytes.Lines(transcript) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var said struct {
			Type    string          `json:"type"`
			Subtype string          `json:"subtype"`
			Model   string          `json:"model"`
			Message json.RawMessage `json:"message"`
			Result  string          `json:"result"`
			Answer  json.RawMessage `json:"structured_output"`
		}
		if err := json.Unmarshal(line, &said); err != nil {
			return p, fmt.Errorf("it is no transcript: %w", err)
		}
		switch said.Type {
		case "system":
			if said.Subtype == "init" {
				p.Model = said.Model
			}
		case "assistant", "user":
			for _, b := range blocks(said.Message) {
				if b.Type == "tool_use" && b.Name == "StructuredOutput" {
					given, giver = b.Input, b.ID
				}
				if b.Type == "tool_result" && b.Failed && b.Of == giver {
					given = nil // it was told to answer again
				}
				if b.Type == "tool_use" && b.Name == "Read" {
					var asked struct {
						File string `json:"file_path"`
					}
					if json.Unmarshal(b.Input, &asked) == nil && asked.File != "" {
						opened[b.ID] = within(asked.File)
					}
				}
				if file := opened[b.Of]; b.Type == "tool_result" && !b.Failed && file != "" && !slices.Contains(p.Read, file) {
					p.Read = append(p.Read, file)
				}
			}
		case "result":
			why = strings.TrimSpace(said.Subtype + " " + said.Result)
			if len(said.Answer) == 0 || string(said.Answer) == "null" {
				continue
			}
			if err := take(said.Answer); err != nil {
				return p, err
			}
		}
	}
	if !answered && given != nil {
		if err := take(given); err != nil {
			return p, err
		}
	}
	if !answered {
		return p, errors.New("the model gave no answer: " + why)
	}
	for i := range p.Entries {
		p.Entries[i].File = within(p.Entries[i].File)
	}
	for i := range p.Claims {
		c := &p.Claims[i]
		c.At.File = within(c.At.File)
		for j := range c.Path {
			c.Path[j].File = within(c.Path[j].File)
		}
	}
	for _, v := range p.Verdicts {
		if v.Guard != nil {
			v.Guard.File = within(v.Guard.File)
		}
	}
	return p, nil
}

type block struct {
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Of     string          `json:"tool_use_id"`
	Failed bool            `json:"is_error"`
	Input  json.RawMessage `json:"input"`
}

// blocks are the parts of one message. What does not read as one is passed
// over: a runtime adds kinds of its own.
func blocks(message json.RawMessage) (out []block) {
	var m struct {
		Content []json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(message, &m)
	for _, each := range m.Content {
		var b block
		if json.Unmarshal(each, &b) == nil {
			out = append(out, b)
		}
	}
	return out
}

// Files answers what a file holds at the commit under review, and false when
// the commit has no such text file.
type Files func(path string) (string, bool)

const (
	// drift is how far from the line it names a step's code may be. A model
	// miscounts lines, and the code it quotes says which one it means.
	drift = 10
	// spanMost is the most lines a flaw is on. More than that names no place.
	spanMost = 200
)

// hold checks that a step is in the code: the file is there, and the line
// holds what the step says it does. It answers the step at its true line, with
// its print and without its code.
func (s Step) hold(files Files) (Step, error) {
	text, held := files(s.File)
	if !held {
		return s, fmt.Errorf("%s is no text file at this commit", s.File)
	}
	var want string
	for line := range strings.Lines(s.Code) {
		if want = flat(line); strings.ContainsFunc(want, word) {
			break
		}
	}
	if !strings.ContainsFunc(want, word) {
		return s, fmt.Errorf("the step at %s:%d quotes no code", s.File, s.Line)
	}
	lines := strings.Split(text, "\n")
	at := nearest(lines, s.Line, drift, func(line string) bool { return strings.Contains(flat(line), want) })
	if at == 0 {
		return s, fmt.Errorf("%s does not hold the quoted code near line %d", s.File, s.Line)
	}
	s.Line, s.Print, s.Code = at, printOf(lines[at-1]), ""
	return s, nil
}

// again finds a step that was checked at another commit, by what its line held
// then.
func (s Step) again(files Files) (Step, bool) {
	text, held := files(s.File)
	if !held {
		return s, false
	}
	lines := strings.Split(text, "\n")
	at := nearest(lines, s.Line, len(lines)+s.Line, func(line string) bool { return printOf(line) == s.Print })
	if at == 0 {
		return s, false
	}
	s.Line = at
	return s, true
}

// nearest answers the line nearest to one that is as wanted, counting from 1,
// and 0 when none within reach is.
func nearest(lines []string, to, reach int, wanted func(string) bool) int {
	best := 0
	for i, line := range lines {
		far := abs(i + 1 - to)
		if far <= reach && (best == 0 || far < abs(best-to)) && wanted(line) {
			best = i + 1
		}
	}
	return best
}

func abs(n int) int { return max(n, -n) }

func word(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127
}

// flat is a line with each run of blanks as one.
func flat(line string) string { return strings.Join(strings.Fields(line), " ") }

// printOf is a short sum of what a line holds (FNV-1a), to know the line again.
// It proves nothing, so it needs to withstand nobody.
func printOf(line string) string {
	sum := uint64(14695981039346656037)
	for _, b := range []byte(flat(line)) {
		sum = (sum ^ uint64(b)) * 1099511628211
	}
	return fmt.Sprintf("%016x", sum)
}

// check holds a claim to the code, and answers it as the code has it. enters
// says whether requests were found to enter in a file, or in another of its
// module: a route is often named in one file and answered in the next.
func (c Claim) check(files Files, enters func(file string) bool) (Claim, error) {
	c.Weaknesses = slices.DeleteFunc(slices.Clone(c.Weaknesses), func(n int) bool { return n <= 0 })
	switch {
	case len(c.Weaknesses) == 0:
		return c, errors.New("it names no weakness")
	case strings.TrimSpace(c.Says) == "" || strings.TrimSpace(c.Gains) == "":
		return c, errors.New("it does not say what is wrong and what an attacker gains")
	case len(c.Path) == 0:
		return c, errors.New("it has no path")
	}
	c.Name = "" // a model names nothing
	c.Path = slices.Clone(c.Path)
	for i, s := range c.Path {
		held, err := s.hold(files)
		if err != nil {
			return c, fmt.Errorf("step %d: %w", i+1, err)
		}
		c.Path[i] = held
	}
	if first := c.Path[0].File; !enters(first) {
		return c, fmt.Errorf("its path starts in %s, where no entry point was found, nor in its module", first)
	}
	text, held := files(c.At.File)
	if !held {
		return c, fmt.Errorf("%s is no text file at this commit", c.At.File)
	}
	lines := len(strings.Split(strings.TrimSuffix(text, "\n"), "\n"))
	if c.At.First < 1 || c.At.Last < c.At.First || c.At.Last > lines || c.At.Last-c.At.First >= spanMost {
		return c, fmt.Errorf("%s:%d-%d is no place in the code", c.At.File, c.At.First, c.At.Last)
	}
	// The path must come to the place, or nothing ties the two.
	if !slices.ContainsFunc(c.Path, func(s Step) bool {
		return s.File == c.At.File && s.Line >= c.At.First-drift && s.Line <= c.At.Last+drift
	}) {
		return c, fmt.Errorf("no step of its path is at %s:%d-%d", c.At.File, c.At.First, c.At.Last)
	}
	secrets := c.secrets(files)
	c.Says, c.Gains = plain(c.Says, secrets), plain(c.Gains, secrets)
	for i := range c.Path {
		c.Path[i].Does = plain(c.Path[i].Does, secrets)
	}
	return c, nil
}

// again holds a claim that was checked once to another commit.
func (c Claim) again(files Files) (Claim, bool) {
	c.Path = slices.Clone(c.Path)
	moved, known := 0, false
	for i, s := range c.Path {
		now, held := s.again(files)
		if !held {
			return c, false
		}
		// The place moves with the step that is in it.
		if s.File == c.At.File && !known {
			moved, known = now.Line-s.Line, s.Line >= c.At.First && s.Line <= c.At.Last
		}
		c.Path[i] = now
	}
	c.At.First, c.At.Last = max(1, c.At.First+moved), max(1, c.At.Last+moved)
	return c, true
}

// aboutSecrets are the weaknesses of a secret kept where it can be read.
var aboutSecrets = []int{256, 257, 259, 260, 312, 313, 321, 522, 540, 547, 615, 798}

var (
	literal = regexp.MustCompile("\"([^\"\\s]{6,})\"|'([^'\\s]{6,})'|`([^`\\s]{6,})`|[=:]\\s*([^\\s\"'`,;]{6,})")
	letter  = regexp.MustCompile(`[A-Za-z]`)
	digit   = regexp.MustCompile(`[0-9]`)
)

// secrets are the values on a claim's own lines that may be a secret. A claim
// says where one is, and never what it is. In a claim about a secret that is
// each value there. In any other it is each long one of letters and digits.
func (c Claim) secrets(files Files) []string {
	about := slices.ContainsFunc(c.Weaknesses, func(n int) bool { return slices.Contains(aboutSecrets, n) })
	var out []string
	add := func(line string) {
		for _, m := range literal.FindAllStringSubmatch(line, -1) {
			value := m[1] + m[2] + m[3] + m[4]
			if about || len(value) >= 16 && letter.MatchString(value) && digit.MatchString(value) && !strings.ContainsAny(value, "/(){} ") {
				out = append(out, value)
			}
		}
	}
	lines := func(file string, first, last int) {
		text, _ := files(file)
		for i, line := range strings.Split(text, "\n") {
			if i+1 >= first && i+1 <= last {
				add(line)
			}
		}
	}
	for _, s := range c.Path {
		lines(s.File, s.Line, s.Line)
	}
	lines(c.At.File, c.At.First, c.At.Last)
	return out
}

// plain is a model's words on one line, with no secret in them.
func plain(text string, secrets []string) string {
	for _, s := range secrets {
		text = strings.ReplaceAll(text, s, "(a value left out)")
	}
	return flat(text)
}
