package sarif

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/review"
)

// recordKey and looksKey name what a review leaves that SARIF has no place
// for: the whole record, to go on from, and the files it read, for the map.
const (
	recordKey = "caliperReview"
	looksKey  = "caliperLooks"
)

// OfReview writes a review under the reviewer's own name. What was found is a
// warning, since it stops nothing. What nobody settled is for a person to
// review, which SARIF tells from what is wrong. A claim proved wrong is no
// result, and stays in the record.
func OfReview(r review.Record, looks []facts.Look, version string) ([]byte, error) {
	out := run{Results: []result{}, Properties: map[string]any{recordKey: r, looksKey: looks}}
	d := driver{Name: facts.Reviewer, Version: version, URI: "https://github.com/orchard-suite/caliper", Rules: []rule{}}
	at := map[string]int{}
	for _, state := range []review.State{review.Found, review.Unsure} {
		for _, c := range r.Of(state) {
			name := c.Claim.Rule()
			if _, held := at[name]; !held {
				at[name] = len(d.Rules)
				d.Rules = append(d.Rules, rule{ID: name, Says: message{"A security flaw of the kind " + name + "."},
					Fix:        message{fmt.Sprintf("Read https://cwe.mitre.org/data/definitions/%d.html", c.Weaknesses[0])},
					Properties: map[string]any{"tags": []string{"security", fmt.Sprintf("external/cwe/cwe-%03d", c.Weaknesses[0])}}})
			}
			var tags []string
			for _, n := range c.Weaknesses {
				tags = append(tags, fmt.Sprintf("CWE-%d", n))
			}
			one := result{Rule: name, Index: at[name], Level: "warning", Message: message{c.Says + " An attacker gains: " + c.Gains},
				Locations: []location{spot(c.At.File, c.At.First, c.At.Last, "")}, Properties: map[string]any{"tags": tags}}
			if state == review.Unsure {
				one.Kind, one.Level = "review", "none"
				one.Message.Text += " Not settled: " + c.Why
			}
			var t thread
			for _, s := range c.Path {
				t.Steps = append(t.Steps, step{spot(s.File, s.Line, s.Line, s.Does)})
			}
			one.Flows = []flow{{[]thread{t}}}
			out.Results = append(out.Results, one)
		}
	}
	out.Tool.Driver = d
	return written(out)
}

func spot(file string, first, last int, says string) location {
	l := location{Physical: &physical{artifact{(&url.URL{Path: file}).String(), "%SRCROOT%"}, &region{first, last}}}
	if says != "" {
		l.Message = &message{says}
	}
	return l
}

// WithRecord puts a record in the place of the one a review holds, where
// nothing else the review says has changed.
func WithRecord(text []byte, r review.Record) ([]byte, error) {
	var l map[string]any
	if err := json.Unmarshal(text, &l); err != nil {
		return nil, err
	}
	runs, _ := l["runs"].([]any)
	for _, each := range runs {
		one, _ := each.(map[string]any)
		if kept, _ := one["properties"].(map[string]any); kept[recordKey] != nil {
			kept[recordKey] = r
			return json.MarshalIndent(l, "", "  ")
		}
	}
	return nil, errors.New("it holds no review")
}

// Record reads back the record of a review that OfReview wrote.
func Record(text []byte) (*review.Record, error) {
	var l struct {
		Runs []struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(text, &l); err != nil {
		return nil, err
	}
	for _, r := range l.Runs {
		if kept := r.Properties[recordKey]; kept != nil {
			return review.Parse(kept)
		}
	}
	return nil, errors.New("it holds no review")
}
