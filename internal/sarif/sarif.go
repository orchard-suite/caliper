// Package sarif writes what a gate found in SARIF, the standard format for
// findings, which forges and other tools read. It works on the gate's answer
// alone, and prints nothing.
package sarif

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/orchard-suite/caliper/internal/delta"
	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/laws"
)

// The parts of SARIF 2.1.0 that Caliper writes.
type (
	log struct {
		Schema  string `json:"$schema"`
		Version string `json:"version"`
		Runs    []run  `json:"runs"`
	}
	run struct {
		Tool    tool     `json:"tool"`
		Results []result `json:"results"`
		// Properties hold what SARIF has no place for.
		Properties map[string]any `json:"properties,omitempty"`
	}
	tool struct {
		Driver driver `json:"driver"`
	}
	driver struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		URI     string `json:"informationUri"`
		Rules   []rule `json:"rules"`
	}
	rule struct {
		ID         string         `json:"id"`
		Says       message        `json:"shortDescription"`
		Fix        message        `json:"help"`
		Properties map[string]any `json:"properties,omitempty"`
	}
	message struct {
		Text string `json:"text"`
	}
	result struct {
		Rule  string `json:"ruleId"`
		Index int    `json:"ruleIndex"`
		// Kind is left out of what is wrong now, which SARIF calls a fail.
		Kind      string     `json:"kind,omitempty"`
		Level     string     `json:"level"`
		Message   message    `json:"message"`
		Locations []location `json:"locations"`
		// Prints tell one finding from another across commits. They hold no
		// line, since a break's name holds none.
		Prints map[string]string `json:"partialFingerprints,omitempty"`
		State  string            `json:"baselineState,omitempty"`
		Flows  []flow            `json:"codeFlows,omitempty"`
		// Properties hold what SARIF has no place for.
		Properties map[string]any `json:"properties,omitempty"`
	}
	flow struct {
		Threads []thread `json:"threadFlows"`
	}
	thread struct {
		Steps []step `json:"locations"`
	}
	step struct {
		At location `json:"location"`
	}
	location struct {
		Physical *physical `json:"physicalLocation,omitempty"`
		Logical  []logical `json:"logicalLocations,omitempty"`
		Message  *message  `json:"message,omitempty"`
	}
	physical struct {
		Artifact artifact `json:"artifactLocation"`
		Region   *region  `json:"region,omitempty"`
	}
	region struct {
		First int `json:"startLine"`
		Last  int `json:"endLine"`
	}
	artifact struct {
		URI  string `json:"uri"`
		Base string `json:"uriBaseId"`
	}
	logical struct {
		Name string `json:"fullyQualifiedName"`
		Kind string `json:"kind"`
	}
)

// What became of a finding since the tree the change lands on.
const (
	added     = "new"
	unchanged = "unchanged"
	absent    = "absent"
)

// How much a finding matters. An error stops the change.
const (
	stops = "error"
	note  = "note"
)

// breakPrint names the fingerprint. Its number goes up when a break is named
// another way.
const breakPrint = "caliperBreak/v1"

// planRule names the rule a change past its plan breaks. No law can have the
// name, since a law's holds no slash.
const planRule = "caliper/plan"

// Of writes the findings of a gate: each break that is new, old, or ended,
// each law over its ceiling, and each part past the plan. version is the version of Caliper.
func Of(g delta.Gate, version string) ([]byte, error) {
	r := run{Results: []result{}}
	d := driver{Name: "Caliper", Version: version, URI: "https://github.com/orchard-suite/caliper", Rules: []rule{}}
	at := map[string]int{}
	index := func(l laws.Law) int {
		i, held := at[l.Name]
		if !held {
			i = len(d.Rules)
			at[l.Name] = i
			d.Rules = append(d.Rules, rule{l.Name, message{l.Says}, message{l.Fix}, map[string]any{string(l.Origin): l.Source}})
		}
		return i
	}
	add := func(l laws.Law, level, state, why string, breaks []laws.Break) {
		for _, b := range breaks {
			text := fmt.Sprintf("%s. %s Fix: %s%s", told(b), l.Says, l.Fix, why)
			r.Results = append(r.Results, result{Rule: l.Name, Index: index(l), Level: level, Message: message{text}, Locations: []location{place(b.At())},
				Prints: map[string]string{breakPrint: b.Name()}, State: state})
		}
	}
	for _, h := range g.Laws {
		index(h.Law.Law)
		add(h.Law.Law, stops, added, "", h.New)
		add(h.Law.Law, note, unchanged, "", h.Standing)
		add(h.Law.Law, note, absent, "", h.Ended)
		if h.Over() {
			text := fmt.Sprintf("%d breaks of this law, and it may have %d. %s Fix: %s", len(h.Breaks), h.Limit, h.Law.Law.Says, h.Law.Law.Fix)
			r.Results = append(r.Results, result{Rule: h.Law.Law.Name, Index: index(h.Law.Law), Level: stops, Message: message{text}, Locations: []location{place(facts.File(laws.Path))},
				Prints: map[string]string{breakPrint: h.Law.Law.Name + "\tceiling"}, State: unchanged})
		}
	}
	for _, l := range g.Edited {
		add(l.Law, stops, added, " The change edits this law, and is judged by it as it stood.", l.New)
	}
	if g.Reach != nil {
		says, fix := "A change touches only the parts its plan names.", "Take the change out of the part, or ask again with it named."
		i := len(d.Rules)
		d.Rules = append(d.Rules, rule{ID: planRule, Says: message{says}, Fix: message{fix}})
		for _, p := range g.Reach.Past {
			text := fmt.Sprintf("The change touches %s, which its plan does not name. Fix: %s", p.Name, fix)
			r.Results = append(r.Results, result{Rule: planRule, Index: i, Level: stops, Message: message{text}, Locations: []location{place(facts.File(p.Files[0]))},
				Prints: map[string]string{breakPrint: planRule + "\t" + p.Name}, State: added})
		}
	}
	r.Tool.Driver = d
	return written(r)
}

func written(r run) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	err := enc.Encode(log{"https://json.schemastore.org/sarif-2.1.0.json", "2.1.0", []run{r}})
	return b.Bytes(), err
}

// told is what a break is, with no stop at its end. It holds none of a
// checker's own words: those may quote a secret, and the map keeps none.
func told(b laws.Break) string {
	if !b.Found() {
		return b.Link.From.Label() + " uses " + b.Link.To.Label()
	}
	in := b.Finding.Part.Label()
	if b.Finding.Part == facts.Repository() {
		in = "the repository, in no file it holds"
	}
	return fmt.Sprintf("%s found %s in %s", b.Finding.Checker, b.Finding.Rule, in)
}

// place is where a part is. Only a file has a place in the tree. What is of
// no file is shown at the laws, since a forge shows nothing that has no place.
func place(id facts.ID) location {
	if id == facts.Repository() {
		id = facts.File(laws.Path)
	}
	if id.Grain() == facts.GrainFile {
		return location{Physical: &physical{Artifact: artifact{(&url.URL{Path: id.Path()}).String(), "%SRCROOT%"}}}
	}
	return location{Logical: []logical{{id.Label(), "module"}}}
}
