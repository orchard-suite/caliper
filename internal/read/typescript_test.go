package read_test

import (
	"context"
	"slices"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/read"
)

func TestTypeScriptReadsACommitBesideGo(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("go.mod", "module example.com/acme\n\ngo 1.27\n")
	r.Write("main.go", "package main\n\nfunc main() {}\n")
	r.Write("package.json", `{"name": "acme", "workspaces": ["ui"]}`)
	r.Write("ui/package.json", `{"name": "@acme/ui"}`)
	r.Write("ui/index.ts", `import { useState } from "react"`)
	r.Write("site.ts", `import "@acme/ui"`)
	r.Commit("start")
	r.Write("site.ts", `import "changed-and-not-committed"`)
	c, err := read.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.At(context.Background(), "HEAD", read.Code...)
	if err != nil {
		t.Fatal(err)
	}
	for file, unit := range map[string]facts.ID{"ui/index.ts": facts.Unit("npm", "@acme/ui"), "site.ts": facts.Unit("npm", "acme")} {
		if p, _ := m.Part(facts.File(file)); p.In != unit {
			t.Errorf("%s is in %s, want %s", file, p.In, unit)
		}
	}
	if p, _ := m.Part(facts.File("main.go")); p.In.Toolchain() == "npm" || p.In.Grain() != facts.GrainUnit {
		t.Errorf("main.go is in %s, want its Go package", p.In)
	}
	var links []string
	for _, l := range m.Links() {
		links = append(links, l.Name())
	}
	want := []string{"file:site.ts\timports\tfile:ui/index.ts", "file:ui/index.ts\timports\tunit:npm:react"}
	if !slices.Equal(links, want) {
		t.Errorf("links = %q, want %q", links, want)
	}
}
