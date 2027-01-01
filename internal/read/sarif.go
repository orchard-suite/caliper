package read

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
)

// checked is one run of a checker, as its findings file tells it. Each
// result is what the checker says is wrong now: what passed, what was there
// only in an older run, and what the checker was told to keep quiet about
// are none of them.
type checked struct {
	checker string
	// reported says the run lists what it found, if only an empty list.
	reported bool
	// doubts is how many times the checker said it could not read a part, or
	// gave a rule up.
	doubts  int
	results []result
	// notes are what it said of those doubts, in its own words.
	notes []string
	// quiet are the results it was told to keep quiet about.
	quiet []result
	// looks are the parts the run says it read, which only Caliper's own
	// reviewer writes.
	looks []facts.Look
}

// result is one thing a checker found.
type result struct {
	rule string
	// path is the file it is in, with slashes: whole, or from the root of what
	// was checked. It is empty when the result is of no file.
	path string
	// base is the directory the file says path starts at, and empty when it
	// says none.
	base string
	// weaknesses are the CWE numbers it goes by, and steps the lines it is on,
	// then those of each step of the path to it.
	weaknesses []int
	steps      []Lines
	// at tells two results of one rule in one file apart. It may hold a line,
	// so it is compared within one reading and never kept.
	at string
}

// unruled is the rule of a result that names none, which the format allows.
const unruled = "(no rule)"

// The parts of SARIF 2.1.0 that say what was found, and where.
type (
	sarifLog struct {
		Version string     `json:"version"`
		Runs    []sarifRun `json:"runs"`
	}
	sarifRun struct {
		Tool struct {
			Driver     sarifTool   `json:"driver"`
			Extensions []sarifTool `json:"extensions"`
		} `json:"tool"`
		Invocations []struct {
			Succeeded *bool             `json:"executionSuccessful"`
			Notes     []json.RawMessage `json:"toolExecutionNotifications"`
		} `json:"invocations"`
		Bases     map[string]sarifPlace `json:"originalUriBaseIds"`
		Artifacts []struct {
			Location sarifPlace `json:"location"`
		} `json:"artifacts"`
		Results  *[]sarifResult `json:"results"`
		External struct {
			Results []json.RawMessage `json:"results"`
		} `json:"externalPropertyFileReferences"`
		Properties struct {
			Looks []facts.Look `json:"caliperLooks"`
		} `json:"properties"`
	}
	sarifTool struct {
		Name  string `json:"name"`
		GUID  string `json:"guid"`
		Rules []struct {
			ID         string          `json:"id"`
			Properties json.RawMessage `json:"properties"`
		} `json:"rules"`
	}
	sarifPlace struct {
		URI   string `json:"uri"`
		Base  string `json:"uriBaseId"`
		Index *int   `json:"index"`
	}
	sarifResult struct {
		RuleID    string `json:"ruleId"`
		RuleIndex *int   `json:"ruleIndex"`
		Rule      struct {
			ID    string `json:"id"`
			Index *int   `json:"index"`
			Tool  struct {
				Name  string `json:"name"`
				GUID  string `json:"guid"`
				Index *int   `json:"index"`
			} `json:"toolComponent"`
		} `json:"rule"`
		Kind         string          `json:"kind"`
		State        string          `json:"baselineState"`
		Message      json.RawMessage `json:"message"`
		Suppressions []struct {
			Status string `json:"status"`
		} `json:"suppressions"`
		Properties json.RawMessage `json:"properties"`
		Locations  []sarifSpot     `json:"locations"`
		Flows      []struct {
			Threads []struct {
				Steps []struct {
					At sarifSpot `json:"location"`
				} `json:"locations"`
			} `json:"threadFlows"`
		} `json:"codeFlows"`
	}
	sarifSpot struct {
		Physical struct {
			Artifact sarifPlace      `json:"artifactLocation"`
			Region   json.RawMessage `json:"region"`
		} `json:"physicalLocation"`
		Logical json.RawMessage `json:"logicalLocations"`
	}
)

// readSarif reads a findings file. It refuses one that cannot say all that
// was found, since what it leaves out would look mended.
func readSarif(text []byte) ([]checked, error) {
	var log sarifLog
	if err := json.Unmarshal(bytes.TrimPrefix(text, []byte("\ufeff")), &log); err != nil {
		return nil, fmt.Errorf("it is not SARIF: %w", err)
	}
	if log.Version != "2.1.0" {
		return nil, fmt.Errorf("it is SARIF of version %q, and this reads 2.1.0", log.Version)
	}
	var out []checked
	for _, run := range log.Runs {
		c := checked{checker: run.Tool.Driver.Name, reported: run.Results != nil, looks: run.Properties.Looks}
		if c.checker == "" {
			return nil, errors.New("a run in it does not name its checker")
		}
		for _, i := range run.Invocations {
			c.doubts += len(i.Notes)
			for _, n := range i.Notes {
				c.notes = append(c.notes, noteText(n))
			}
			if i.Succeeded != nil && !*i.Succeeded {
				return nil, fmt.Errorf("%s says its run failed, so what it found is not all there is", c.checker)
			}
		}
		if len(run.External.Results) > 0 {
			return nil, fmt.Errorf("%s keeps its results in another file, which this does not read", c.checker)
		}
		if c.reported {
			about := run.about()
			for _, r := range *run.Results {
				if r.stands() {
					c.results = append(c.results, run.result(r, about))
				} else if r.quieted() {
					c.quiet = append(c.quiet, run.result(r, about))
				}
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// stands says the checker holds the result to be wrong as of this run.
func (r sarifResult) stands() bool {
	if r.Kind != "" && r.Kind != "fail" || r.State == "absent" {
		return false
	}
	// One suppression still under review, or turned down, leaves it standing.
	for _, s := range r.Suppressions {
		if s.Status != "" && s.Status != "accepted" {
			return true
		}
	}
	return len(r.Suppressions) == 0
}

// quieted says it would stand, had nobody told the checker to keep quiet.
func (r sarifResult) quieted() bool {
	r.Suppressions = nil
	return r.stands()
}

// noteText is what a checker says of a doubt, and all of it when its words sit
// where the format does not put them.
func noteText(note json.RawMessage) string {
	var n struct {
		Message struct {
			Text string `json:"text"`
		} `json:"message"`
	}
	if json.Unmarshal(note, &n) != nil || n.Message.Text == "" {
		return string(note)
	}
	return n.Message.Text
}

func (run sarifRun) result(r sarifResult, about map[string][]int) result {
	out := result{rule: run.rule(r), at: string(r.Message)}
	// What a result says of itself is nearer than what its rule says.
	if out.weaknesses = weaknesses(string(r.Properties)); len(out.weaknesses) == 0 {
		out.weaknesses = about[out.rule]
	}
	for _, l := range r.Locations {
		out.steps = append(out.steps, run.lines(l))
	}
	for _, f := range r.Flows {
		for _, t := range f.Threads {
			for _, s := range t.Steps {
				out.steps = append(out.steps, run.lines(s.At))
			}
		}
	}
	if len(r.Locations) > 0 {
		// Every other location is part of the same one thing to mend.
		l := r.Locations[0]
		out.path, out.base = run.place(l.Physical.Artifact)
		out.at += "\n" + string(l.Physical.Region) + "\n" + string(l.Logical)
	}
	return out
}

// Lines are some lines of a file. Both are zero when a checker names the file
// alone.
type Lines struct {
	Path        string
	First, Last int
}

func (run sarifRun) lines(s sarifSpot) Lines {
	file, _ := run.place(s.Physical.Artifact)
	var at struct {
		First int `json:"startLine"`
		Last  int `json:"endLine"`
	}
	_ = json.Unmarshal(s.Physical.Region, &at) // No region names no line.
	return Lines{strings.TrimPrefix(file, "./"), at.First, max(at.First, at.Last)}
}

// weakness is how a rule or a result says which weakness it is about.
var weakness = regexp.MustCompile(`(?i)\bCWE-(\d+)`)

func weaknesses(text string) []int {
	var out []int
	for _, m := range weakness.FindAllStringSubmatch(text, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// about answers which weaknesses each rule says it is about.
func (run sarifRun) about() map[string][]int {
	about := map[string][]int{}
	for _, tool := range append([]sarifTool{run.Tool.Driver}, run.Tool.Extensions...) {
		for _, r := range tool.Rules {
			about[r.ID] = weaknesses(r.ID + " " + string(r.Properties))
		}
	}
	return about
}

// Named is one thing a checker says is wrong, with what it calls it and where.
type Named struct {
	// Weaknesses are CWE numbers, and none when it is about something other
	// than security.
	Weaknesses []int
	// At is where it is, and then each step of the path to it.
	At []Lines
}

// Report reads all of what one checker left of one tree, and how many times
// it said it could not read a part or gave a rule up. A file with no run in it
// that lists results is an error: nothing was checked.
func Report(text []byte) (named []Named, doubts int, err error) {
	runs, err := readSarif(text)
	if err != nil {
		return nil, 0, err
	}
	reported := false
	for _, run := range runs {
		reported, doubts = reported || run.reported, doubts+run.doubts
		for _, r := range run.results {
			if len(r.steps) > 0 {
				named = append(named, Named{r.weaknesses, r.steps})
			}
		}
	}
	if !reported {
		return nil, 0, errors.New("it lists no results, so nothing was checked")
	}
	return named, doubts, nil
}

// Scan is all one checker left of one tree.
type Scan struct {
	Checker string
	// Found are the lines of each thing it says is wrong, and Quiet of each it
	// was told to say nothing of.
	Found, Quiet [][]Lines
	// Doubts are what it said of a part it could not read or a rule it gave up.
	Doubts []string
}

// Scans reads what each checker in a findings file left. One that lists no
// results is not among them, since what it would find is not known.
func Scans(text []byte) ([]Scan, error) {
	runs, err := readSarif(text)
	if err != nil {
		return nil, err
	}
	var out []Scan
	for _, run := range runs {
		if !run.reported {
			continue
		}
		s := Scan{Checker: run.checker, Doubts: run.notes}
		for _, r := range run.results {
			s.Found = append(s.Found, r.steps)
		}
		for _, r := range run.quiet {
			s.Quiet = append(s.Quiet, r.steps)
		}
		out = append(out, s)
	}
	return out, nil
}

// rule answers a result's rule by its id, or by its place in the list of the
// tool, or of the plugin of the tool, that holds it.
func (run sarifRun) rule(r sarifResult) string {
	if r.RuleID != "" {
		return r.RuleID
	}
	if r.Rule.ID != "" {
		return r.Rule.ID
	}
	from, owner := run.Tool.Driver, r.Rule.Tool
	if owner.Index != nil || owner.GUID != "" || owner.Name != "" {
		for i, e := range run.Tool.Extensions {
			if owner.Index != nil && *owner.Index == i || owner.Index == nil && (owner.GUID != "" && owner.GUID == e.GUID || owner.GUID == "" && owner.Name == e.Name) {
				from = e
			}
		}
	}
	index := r.RuleIndex
	if index == nil {
		index = r.Rule.Index
	}
	if index != nil && *index >= 0 && *index < len(from.Rules) && from.Rules[*index].ID != "" {
		return from.Rules[*index].ID
	}
	return unruled
}

// place answers the path of a file, and the directory it starts at when the
// run says which.
func (run sarifRun) place(p sarifPlace) (path, base string) {
	if p.URI == "" && p.Index != nil && *p.Index >= 0 && *p.Index < len(run.Artifacts) {
		p = run.Artifacts[*p.Index].Location
	}
	path = pathOf(p.URI)
	// A base may start at another one. A file whose bases go round in a ring
	// is read no further than each of them once.
	for range len(run.Bases) {
		next, held := run.Bases[p.Base]
		if path == "" || whole(path) || !held {
			break
		}
		at := pathOf(next.URI)
		if whole(at) {
			return path, at
		}
		if at != "" {
			path = strings.TrimSuffix(at, "/") + "/" + path
		}
		p = next
	}
	return path, ""
}

// pathOf answers the path a URI names, with slashes, and nothing when it
// names no file. Some checkers write a bare path where a URI belongs.
func pathOf(uri string) string {
	uri = strings.ReplaceAll(uri, `\`, "/")
	if drive(uri) {
		return uri
	}
	u, err := url.Parse(uri)
	switch {
	case err != nil:
		return uri
	case u.Scheme == "":
		return u.Path
	case u.Scheme != "file":
		return ""
	case u.Host != "" && u.Host != "localhost":
		return "//" + u.Host + u.Path
	case drive(strings.TrimPrefix(u.Path, "/")):
		return u.Path[1:]
	}
	return u.Path
}

// whole says a path starts at the root of a disk.
func whole(path string) bool { return strings.HasPrefix(path, "/") || drive(path) }

// drive says a path starts with a Windows drive, such as C:/.
func drive(path string) bool {
	return len(path) > 2 && path[1] == ':' && path[2] == '/' && (path[0]|0x20) >= 'a' && (path[0]|0x20) <= 'z'
}
