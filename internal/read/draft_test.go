package read

import (
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/gittest"
)

// What a reader says of an import nobody has written is what it says once
// the import is there: each is asked for on paper, then written.
func TestADraftSaysWhatTheReaderSaysOnceItIsWritten(t *testing.T) {
	r := gittest.New(t)
	r.Write("go.mod", "module acme/app\n")
	r.Write("store/store.go", "package store\n")
	r.Write("ui/package.json", `{"name": "@acme/ui", "dependencies": {"react": "1"}}`)
	r.Write("ui/kit/b.ts", "export {}\n")
	r.Write("infra/net/main.tf", "terraform {\n  backend \"local\" {}\n}\n")
	r.Write("infra/tags/main.tf", "locals {}\n")
	r.Commit("start")

	goText := func(name string) string { return "package x\n\nimport \"" + name + "\"\n" }
	tsText := func(name string) string { return "import \"" + name + "\";\n" }
	module := func(name string) string { return "module \"m\" {\n  source = \"" + name + "\"\n}\n" }
	provider := func(name string) string {
		return "terraform {\n  required_providers {\n    p = { source = \"" + name + "\" }\n  }\n}\n"
	}
	for _, c := range []struct {
		file, name string
		text       func(string) string
	}{
		{"store/more.go", "os/exec", goText},
		{"store/more_test.go", "example.com/far", goText},
		{"new/deep/x.go", "acme/app/store", goText},
		{"ui/page/a.ts", "../kit/b", tsText},
		{"ui/page/a.test.ts", "react", tsText},
		{"ui/a.ts", "node:fs", tsText},
		{"ui/a.ts", "./gone", tsText},
		{"infra/net/more.tf", "../tags", module},
		{"infra/new/main.tf", "acme/network/azurerm", module},
		{"infra/net/more.tf", "git::https://example.com/acme/modules.git//net?ref=v1", module},
		{"infra/net/more.tf", "hashicorp/azurerm", provider},
	} {
		open := func() *Checkout {
			checkout, err := Open(t.Context(), r.Dir)
			if err != nil {
				t.Fatal(err)
			}
			return checkout
		}
		drawn, err := open().Draft(t.Context(), "HEAD", c.file, c.name)
		if err != nil || drawn == nil {
			t.Fatalf("%s on paper: %v", c.file, err)
		}
		r.Write(c.file, c.text(c.name))
		r.Commit("write it")
		real, err := open().At(t.Context(), "HEAD", Code...)
		if err != nil {
			t.Fatal(err)
		}
		id := facts.File(c.file)
		says := func(m *facts.Map) (in facts.ID, test bool, to facts.ID) {
			p, _ := m.Part(id)
			for _, l := range m.Links() {
				if l.From == id {
					to = l.To
				}
			}
			return p.In, m.Tests()[id], to
		}
		in, test, to := says(drawn)
		wantIn, wantTest, wantTo := says(real)
		if in != wantIn || test != wantTest || to != wantTo {
			t.Errorf("%s importing %s is in %s, a test %v, and leads to %s on paper; written, %s, %v, %s",
				c.file, c.name, in, test, to, wantIn, wantTest, wantTo)
		}
		r.Git("rm", "-q", c.file)
		r.Commit("take it back")
	}
	checkout, err := Open(t.Context(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := checkout.Draft(t.Context(), "HEAD", "notes.txt", "fmt"); m != nil || err != nil {
		t.Errorf("a file of no language has a draft: %v", err)
	}
}
