package whatif

import (
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/laws"
)

// wide is a map of one npm package of two folders, whose files are used by
// name, and a file no reader knows.
func wide(t *testing.T) *facts.Map {
	t.Helper()
	m := facts.New()
	add := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	unit := facts.Unit("npm", "@acme/ui")
	add(m.AddPart(facts.Part{ID: facts.Repository()}))
	add(m.AddPart(facts.Part{ID: unit, In: facts.Repository()}))
	for _, f := range []string{"ui/page/a.ts", "ui/page/a.test.ts", "ui/kit/b.ts", "ui/kit/c.ts"} {
		add(m.AddPart(facts.Part{ID: facts.File(f), In: unit}))
	}
	add(m.AddPart(facts.Part{ID: facts.File("ui/page/a.css"), In: facts.Repository()}))
	add(m.AddMeasure(facts.Measure{Part: facts.File("ui/page/a.test.ts"), Kind: facts.KindTest, Value: 1, Reader: "typescript"}))
	add(m.AddLink(imports("ui/kit/b.ts", facts.File("ui/kit/c.ts"))))
	return m
}

func imports(from string, to facts.ID) facts.Link {
	return facts.Link{From: facts.File(from), To: to, Kind: facts.Imports, Sources: []facts.Source{{Provenance: facts.Declared, Reader: "typescript"}}}
}

// leads is a reader that knows where a few names lead.
func leads(names map[string]facts.ID) Draft {
	return func(file, name string) (*facts.Map, error) {
		m := facts.New()
		if to, held := names[name]; held {
			return m, m.AddLink(imports(file, to))
		}
		return m, nil
	}
}

func TestADirectoryIsTriedThroughItsCode(t *testing.T) {
	m := wide(t)
	file, err := laws.Parse([]byte(`
parts: {page: ./ui/page, kit: ./ui/kit}
laws:
- {name: down, says: A., from: {decision: B}, fix: C., layers: [page, kit]}
`))
	if err != nil {
		t.Fatal(err)
	}
	names := leads(map[string]facts.ID{"../page/a": facts.File("ui/page/a.ts"), "events": facts.Unit("node", "events")})

	// Each file of the folder is one that might import it, and no test or
	// style sheet stands for the code.
	up, err := Try(m, file, Change{Part: "ui/kit", Uses: "../page/a"}, names)
	if err != nil {
		t.Fatal(err)
	}
	if len(up.Links) != 2 || len(up.Laws) != 1 || len(up.Laws[0].New) != 2 || len(up.Cycles.New) != 0 {
		t.Errorf("the kit using a page: %+v", up)
	}
	down, err := Try(m, file, Change{Part: "ui/page", Uses: "ui/kit/b.ts"}, names)
	if err != nil {
		t.Fatal(err)
	}
	if len(down.Links) != 1 || down.Links[0].From != facts.File("ui/page/a.ts") || down.Uses != facts.File("ui/kit/b.ts") || len(down.Laws[0].New) != 0 {
		t.Errorf("a page using the kit: %+v", down)
	}
	// Only the file that has the old import gets the new one.
	moved, err := Try(m, file, Change{Part: "ui/kit", Uses: "events", InsteadOf: "ui/kit/c.ts"}, names)
	if err != nil {
		t.Fatal(err)
	}
	if len(moved.Links) != 1 || moved.Links[0].From != facts.File("ui/kit/b.ts") || moved.Uses != facts.Unit("node", "events") || moved.Known {
		t.Errorf("the kit using events instead: %+v", moved)
	}
	for _, name := range []string{"ui/kit", "@acme/ui"} {
		if _, err := Try(m, file, Change{Part: "ui/page", Uses: name}, names); err == nil || !strings.Contains(err.Error(), "holds many parts") {
			t.Errorf("an import of %s, which is many files, answers %v", name, err)
		}
	}
	if len(m.Links()) != 1 {
		t.Errorf("what was tried on paper is on the map: %v", m.Links())
	}
}
