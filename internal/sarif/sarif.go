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
		ID         string            `json:"id"`
		Says       message           `json:"shortDescription"`
		Fix        message           `json:"help"`
		Properties map[string]string `json:"properties"`
	}
	message struct {
		Text string `json:"text"`
	}
	result struct {
		Rule      string     `json:"ruleId"`
		Index     int        `json:"ruleIndex"`
		Level     string     `json:"level"`
		Message   message    `json:"message"`
		Locations []location `json:"locations"`
		// Prints tell one finding from another across commits. They hold no
		// line, since a break's name holds none.
		Prints map[string]string `json:"partialFingerprints"`
		State  string            `json:"baselineState"`
	}
	location struct {
		Physical *physical `json:"physicalLocation,omitempty"`
		Logical  []logical `json:"logicalLocations,omitempty"`
	}
	physical struct {
		Artifact artifact `json:"artifactLocation"`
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

// Of writes the findings of a gate: each break that is new, old, or ended,
// and each law over its ceiling. version is the version of Caliper.
func Of(g delta.Gate, version string) ([]byte, error) {
	r := run{Results: []result{}}
	d := driver{Name: "Caliper", Version: version, URI: "https://github.com/orchard-suite/caliper", Rules: []rule{}}
	at := map[string]int{}
	index := func(l laws.Law) int {
		i, held := at[l.Name]
		if !held {
			i = len(d.Rules)
			at[l.Name] = i
			d.Rules = append(d.Rules, rule{l.Name, message{l.Says}, message{l.Fix}, map[string]string{string(l.Origin): l.Source}})
		}
		return i
	}
	add := func(l laws.Law, level, state, why string, breaks []laws.Break) {
		for _, b := range breaks {
			text := fmt.Sprintf("%s uses %s. %s Fix: %s%s", b.Link.From.Label(), b.Link.To.Label(), l.Says, l.Fix, why)
			r.Results = append(r.Results, result{l.Name, index(l), level, message{text}, []location{place(b.Link.From)},
				map[string]string{breakPrint: b.Name()}, state})
		}
	}
	for _, h := range g.Laws {
		index(h.Law.Law)
		add(h.Law.Law, stops, added, "", h.New)
		add(h.Law.Law, note, unchanged, "", h.Standing)
		add(h.Law.Law, note, absent, "", h.Ended)
		if h.Over() {
			text := fmt.Sprintf("%d breaks of this law, and it may have %d. %s Fix: %s", len(h.Breaks), h.Limit, h.Law.Law.Says, h.Law.Law.Fix)
			r.Results = append(r.Results, result{h.Law.Law.Name, index(h.Law.Law), stops, message{text}, []location{place(facts.File(laws.Path))},
				map[string]string{breakPrint: h.Law.Law.Name + "\tceiling"}, unchanged})
		}
	}
	for _, l := range g.Edited {
		add(l.Law, stops, added, " The change edits this law, and is judged by it as it stood.", l.New)
	}
	r.Tool.Driver = d
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	err := enc.Encode(log{"https://json.schemastore.org/sarif-2.1.0.json", "2.1.0", []run{r}})
	return b.Bytes(), err
}

// place is where a part is. Only a file has a place in the tree.
func place(id facts.ID) location {
	if id.Grain() == facts.GrainFile {
		return location{Physical: &physical{artifact{(&url.URL{Path: id.Path()}).String(), "%SRCROOT%"}}}
	}
	return location{Logical: []logical{{id.Label(), "module"}}}
}
