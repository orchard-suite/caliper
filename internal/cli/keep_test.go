package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
)

func TestLinksAPlanResolvedShowAndAreKept(t *testing.T) {
	r := gittest.New(t)
	r.Git("remote", "add", "origin", "https://github.com/acme/infra")
	for _, root := range []string{"network", "shop"} {
		r.Write(root+"/main.tf", "terraform {\n  backend \"azurerm\" {}\n}\n")
	}
	first := r.Commit("start")
	records := t.TempDir()
	for file, record := range map[string]string{
		"links.json": `{"version": 1, "root": "github/acme/infra/shop", "environment": "prod",
			"links": [{"root": "github/acme/infra/network", "environment": "prod"}, {"root": "github/acme/directory", "environment": "prod"}]}`,
		"site.links.json": `{"version": 1, "root": "github/acme/site", "environment": "prod",
			"links": [{"root": "github/acme/infra/network", "environment": "prod"}]}`,
	} {
		if err := os.WriteFile(filepath.Join(records, file), []byte(record), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keep := func() string {
		t.Helper()
		code, out, stderr := run("keep", "--repo", r.Dir)
		if code != exitOK {
			t.Fatalf("caliper keep = %d %q", code, stderr)
		}
		return out
	}
	if out := keep(); out != "" {
		t.Errorf("with no records, caliper keep prints %q", out)
	}
	t.Setenv(plansVar, records)
	r.Write("read.me", "x")
	second := r.Commit("land")
	text := keep()
	says(t, text, "tree "+r.Git("rev-parse", "HEAD^{tree}"), `"provenance":"resolved","reader":"plans"`)
	r.Git("notes", "--ref", "refs/notes/caliper", "add", "-m", text, "HEAD")

	// The records go, and the links stay.
	t.Setenv(plansVar, "")
	says(t, shape(t, r, "--at", second), "3 units at", "with 1 link between them", "Used from outside: 1 terraform-root.")
	says(t, shape(t, r, "--since", first, "--level", "file"),
		"new      link      github/acme/infra/shop reads github/acme/infra/network")
	code, out, stderr := run("ties", "--repo", r.Dir, "network")
	if code != exitOK {
		t.Fatalf("caliper ties = %d %q", code, stderr)
	}
	says(t, out, "Used by 2 parts.", "github/acme/infra/shop", "github/acme/site")

	if code, _, _ := run("keep", "--repo", r.Dir, "--at", first); code != exitUsage {
		t.Errorf("caliper keep --at = %d", code)
	}
}
