package read

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// checked is one run of a checker, as its findings file tells it. Each
// result is what the checker says is wrong now: what passed, what was there
// only in an older run, and what the checker was told to keep quiet about
// are none of them.
type checked struct {
	checker string
	// reported says the run lists what it found, if only an empty list.
	reported bool
	results  []result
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
			Succeeded *bool `json:"executionSuccessful"`
		} `json:"invocations"`
		Bases     map[string]sarifPlace `json:"originalUriBaseIds"`
		Artifacts []struct {
			Location sarifPlace `json:"location"`
		} `json:"artifacts"`
		Results  *[]sarifResult `json:"results"`
		External struct {
			Results []json.RawMessage `json:"results"`
		} `json:"externalPropertyFileReferences"`
	}
	sarifTool struct {
		Name  string `json:"name"`
		GUID  string `json:"guid"`
		Rules []struct {
			ID string `json:"id"`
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
		Locations []struct {
			Physical struct {
				Artifact sarifPlace      `json:"artifactLocation"`
				Region   json.RawMessage `json:"region"`
			} `json:"physicalLocation"`
			Logical json.RawMessage `json:"logicalLocations"`
		} `json:"locations"`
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
		c := checked{checker: run.Tool.Driver.Name, reported: run.Results != nil}
		if c.checker == "" {
			return nil, errors.New("a run in it does not name its checker")
		}
		for _, i := range run.Invocations {
			if i.Succeeded != nil && !*i.Succeeded {
				return nil, fmt.Errorf("%s says its run failed, so what it found is not all there is", c.checker)
			}
		}
		if len(run.External.Results) > 0 {
			return nil, fmt.Errorf("%s keeps its results in another file, which this does not read", c.checker)
		}
		if c.reported {
			for _, r := range *run.Results {
				if r.stands() {
					c.results = append(c.results, run.result(r))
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

func (run sarifRun) result(r sarifResult) result {
	out := result{rule: run.rule(r), at: string(r.Message)}
	if len(r.Locations) > 0 {
		// Every other location is part of the same one thing to mend.
		l := r.Locations[0]
		out.path, out.base = run.place(l.Physical.Artifact)
		out.at += "\n" + string(l.Physical.Region) + "\n" + string(l.Logical)
	}
	return out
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
