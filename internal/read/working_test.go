package read

import (
	"context"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/gittest"
)

// The code is read as it stands, and the history as it is committed, under
// the names the files have now.
func TestAWorkingTreeIsReadWithTheHistoryBehindIt(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("go.mod", "module example.com/acme/app\n")
	r.Write("store/store.go", "package store\n\nimport \"os\"\n\nvar _ = os.Args\n")
	r.Write("store/old.go", "package store\n\n// Old holds what the store held before.\ntype Old struct{}\n")
	r.Commit("start")
	r.Write("store/store.go", "package store\n\nimport \"io\"\n")
	r.Move("store/old.go", "store/past.go")
	r.Write("app/app.go", "package app\n\nimport _ \"example.com/acme/app/store\"\n")
	read := func() *facts.Map {
		w, err := open(t, r).Working(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		return at(t, w.Checkout, w.Commit, History, Size, Go)
	}
	m := read()
	links := map[string]bool{}
	for _, l := range m.Links() {
		links[l.From.Path()+" "+l.To.Path()] = true
	}
	if !links["app/app.go example.com/acme/app/store"] || !links["store/store.go io"] || links["store/store.go os"] {
		t.Errorf("the links are not of the edits: %v", links)
	}
	changes := m.Changes()
	if len(changes) != 1 {
		t.Fatalf("%d changes are counted, and one was committed", len(changes))
	}
	names := map[string]bool{}
	for _, f := range changes[0].Files {
		names[f.File.Path()] = true
	}
	if !names["store/past.go"] || names["store/old.go"] || names["app/app.go"] {
		t.Errorf("the change names %v", names)
	}
	// Nothing of the edits is kept, so the next edit is seen.
	r.Write("app/app.go", "package app\n")
	for _, l := range read().Links() {
		if l.From.Path() == "app/app.go" {
			t.Errorf("a link that is gone is still read: %s", l.Name())
		}
	}
}
