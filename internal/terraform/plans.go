package terraform

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// RecordSuffix ends the name of each file the infra tool writes beside an
// apply to say what the root made and read: "links.json", or
// "shop.links.json" for a state of another name.
const RecordSuffix = "links.json"

// recordVersion is the one version of that file this reads. A field that is
// only new does not raise it.
const recordVersion = 1

// Record is what one apply of one Terraform root resolved, as the infra tool
// wrote it down.
type Record struct {
	End
	environment string
	applied     time.Time
	makes       []thing
	reads       []thing
	links       []End
}

// End is a root a plan named: by its name in the catalog, by where its state
// is, or both. Either may be empty, and never the two.
type End struct {
	Root  string
	State State
}

// Tie says one root read what another makes.
type Tie struct{ From, To End }

// thing is a resource or a data source, by the attributes that name it.
type thing struct {
	Type  string            `json:"type"`
	Names map[string]string `json:"names"`
}

type recordState struct{ Account, Container, Key string }

func (s recordState) name() State {
	if s.Account == "" || s.Container == "" || s.Key == "" {
		return ""
	}
	return AzureState(s.Account, s.Container, s.Key)
}

// remoteState is the type of a read of another root's outputs.
const remoteState = "terraform_remote_state"

// ReadRecord reads one record.
func ReadRecord(text []byte) (Record, error) {
	var version struct{ Version int }
	if err := json.Unmarshal(text, &version); err != nil {
		return Record{}, err
	}
	if version.Version != recordVersion {
		return Record{}, fmt.Errorf("it is a record of version %d, and this reads version %d", version.Version, recordVersion)
	}
	var f struct {
		Root        string
		Environment string
		State       recordState
		AppliedAt   time.Time `json:"applied_at"`
		Makes       []thing
		Reads       []thing
		Links       []struct {
			Root  string
			State recordState
		}
	}
	if err := json.Unmarshal(text, &f); err != nil {
		return Record{}, err
	}
	r := Record{End: End{rootName(f.Root), f.State.name()}, environment: f.Environment, applied: f.AppliedAt, makes: f.Makes, reads: f.Reads}
	if r.End == (End{}) {
		return Record{}, errors.New("it names neither its root nor where its state is")
	}
	for _, l := range f.Links {
		if to := (End{rootName(l.Root), l.State.name()}); to != (End{}) {
			r.links = append(r.links, to)
		}
	}
	return r, nil
}

// rootName writes a root's name as the catalog does.
func rootName(name string) string { return strings.ToLower(strings.Trim(strings.TrimSpace(name), "/")) }

// Resolve answers which root reads from which, by every record held at once.
// A record lists the links its apply could see. One to a root whose record
// that apply could not reach is found here, by matching what each root reads
// with what the others make.
func Resolve(records []Record) []Tie {
	records = newest(records)
	byState, makers := map[State]End{}, map[string][]maker{}
	for _, r := range records {
		if r.State != "" {
			byState[r.State] = r.End
		}
		for _, made := range r.makes {
			makers[made.Type] = append(makers[made.Type], maker{r.End, made.Names})
		}
	}
	found := map[Tie]bool{}
	add := func(from, to End) {
		// A link may name a root by its state alone, and a record knows both.
		if known, held := byState[to.State]; held && to.Root == "" {
			to = known
		}
		if from != to && (from.Root == "" || from.Root != to.Root) {
			found[Tie{from, to}] = true
		}
	}
	for _, r := range records {
		for _, to := range r.links {
			add(r.End, to)
		}
		for _, read := range r.reads {
			if read.Type == remoteState {
				at := recordState{read.Names["storage_account_name"], read.Names["container_name"], read.Names["key"]}.name()
				if at != "" {
					add(r.End, End{State: at})
				}
				continue
			}
			for _, m := range makers[read.Type] {
				if sameThing(read.Names, m.names) {
					add(r.End, m.root)
				}
			}
		}
	}
	return slices.SortedFunc(maps.Keys(found), func(a, b Tie) int {
		return strings.Compare(a.text(), b.text())
	})
}

func (t Tie) text() string {
	return strings.Join([]string{t.From.Root, string(t.From.State), t.To.Root, string(t.To.State)}, "\n")
}

// maker is a root and the names of one thing it makes.
type maker struct {
	root  End
	names map[string]string
}

// newest keeps the last record of each root in each environment. A state
// that moved leaves its last record behind.
func newest(records []Record) []Record {
	type apply struct{ root, environment string }
	last := map[apply]Record{}
	for _, r := range records {
		of := apply{r.Root, r.environment}
		if r.Root == "" {
			of = apply{string(r.State), ""}
		}
		if was, held := last[of]; !held || r.applied.After(was.applied) {
			last[of] = r
		}
	}
	return slices.SortedFunc(maps.Values(last), func(a, b Record) int {
		return strings.Compare(Tie{From: a.End}.text(), Tie{From: b.End}.text())
	})
}

// ids are the names that are one thing's alone.
var ids = []string{"id", "object_id", "client_id"}

// sameThing says two sets of names are of one thing. An id both hold decides
// it: two groups may share a display name. With none, every name must agree.
func sameThing(a, b map[string]string) bool {
	for _, id := range ids {
		if a[id] != "" && b[id] != "" {
			return strings.EqualFold(a[id], b[id])
		}
	}
	shared := false
	for _, names := range []map[string]string{a, b} {
		for name := range names {
			if slices.Contains(ids, name) {
				continue
			}
			if !strings.EqualFold(a[name], b[name]) {
				return false
			}
			shared = shared || a[name] != ""
		}
	}
	return shared
}
