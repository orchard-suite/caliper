// Package hub sends a repository's numbers to an Orrery hub, the catalog of
// what an estate runs. It says what each request holds, and sends them. It
// works nothing out.
package hub

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/orchard-suite/caliper/internal/numbers"
)

// Request is one call to the hub.
type Request struct {
	Method string `json:"method"`
	// Path holds runSlot where the id of the open run goes, which only the hub
	// can give.
	Path string `json:"path"`
	Body any    `json:"body,omitempty"`
	// about is what the call sends, in words for an error.
	about string
}

// runSlot stands for the id of the run a request is part of.
const runSlot = "{run}"

// entity is one thing in the catalog, in a run.
type entity struct {
	Blueprint string            `json:"blueprint"`
	Key       string            `json:"key"`
	Title     string            `json:"title"`
	Fields    map[string]any    `json:"fields"`
	Relations map[string]string `json:"relations"`
}

// batchSize is how many entities go in one request.
const batchSize = 200

// Push answers every request that sends the numbers of a repository at a
// commit, in order. key is the repository's in the catalog, and when is the
// commit's own time: the hub keeps what it has where that is newer, so a push
// that runs late overwrites nothing.
func Push(key, commit string, when time.Time, n numbers.Numbers) []Request {
	at := when.UTC().Format(time.RFC3339)
	requests := []Request{
		{http.MethodPut, "/v1/ingest/blueprints", map[string]any{"blueprints": blueprints()}, "the fields"},
		{http.MethodPatch, "/v1/ingest/entities/" + repositoryKind + "/" + url.PathEscape(key),
			map[string]any{"mode": "enrich", "observedAt": at, "fields": repository(commit, n)}, "the numbers of " + key},
		// A snapshot tells the hub these are all the laws there are, so one that
		// was taken away is missing from it. It is sent with no law in it too.
		{http.MethodPost, "/v1/ingest/runs", map[string]any{"mode": "snapshot", "scope": key}, "the laws"},
	}
	for batch := range slices.Chunk(lawsOf(key, commit, n.Laws), batchSize) {
		requests = append(requests, Request{http.MethodPut, "/v1/ingest/runs/" + runSlot + "/entities",
			map[string]any{"observedAt": at, "entities": batch}, "the laws"})
	}
	return append(requests, Request{Method: http.MethodPost, Path: "/v1/ingest/runs/" + runSlot + "/commit", about: "the laws"})
}

// repository is what is written on the repository. A number that is not known
// goes as null, so the hub lets go of the one it has.
func repository(commit string, n numbers.Numbers) map[string]any {
	fields := map[string]any{commitField: commit, read(findings): nil, kinds: nil, checkers: nil, foundText: nil}
	if n.Found.Known {
		fields[read(findings)], fields[kinds], fields[foundText] = n.Found.Total, orNone(n.Found.Kinds), n.Found.Text()
		fields[checkers] = n.Found.Ran
	}
	for name, one := range map[string]numbers.Number{changeSpread: n.Spread, oldBreaks: n.OldBreaks, hiddenTies: n.HiddenTies} {
		fields[read(name)] = one.Value
		fields[name+"_evidence"] = one.Evidence
		fields[name+"_cut"] = nil
		if one.Cut != "" {
			fields[name+"_cut"] = one.Cut
		}
	}
	return fields
}

func lawsOf(key, commit string, laws []numbers.Law) []entity {
	var all []entity
	for _, l := range laws {
		var breaks any // No break found by a law nobody could judge is not none.
		if l.Stand != numbers.Unjudged {
			breaks = l.Breaks
		}
		all = append(all, entity{
			Blueprint: lawKind, Key: key + "/" + l.Name, Title: l.Name,
			Fields: map[string]any{
				"says": l.Says, "source": l.Source, "fix": l.Fix,
				"result": l.Stand, "breaks": breaks, "limit": l.Ceiling, "over": l.Over,
				"parts": orNone(l.Parts), "commit": commit,
			},
			Relations: map[string]string{"repository": key},
		})
	}
	return all
}

// orNone writes no list as an empty one, which is known to hold nothing.
func orNone[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

func (r Request) in(run string) Request {
	r.Path = strings.ReplaceAll(r.Path, runSlot, url.PathEscape(run))
	return r
}
