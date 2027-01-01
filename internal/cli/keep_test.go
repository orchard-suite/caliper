package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestWhatACheckerFoundShowsAndIsKept(t *testing.T) {
	r := gittest.New(t)
	r.Write(".gitignore", "out/\n")
	body := strings.Repeat("const shop = open()\n", 20)
	r.Write("web/cart.js", body)
	first := r.Commit("start")
	lint := func(results ...string) {
		r.Write("out/lint.sarif", `{"version": "2.1.0", "runs": [{"tool": {"driver": {"name": "lint"}}, "results": [`+strings.Join(results, ",")+`]}]}`)
	}
	found := func(rule, file string, line int) string {
		return fmt.Sprintf(`{"ruleId": %q, "message": {"text": "a secret"}, "locations": [{"physicalLocation": {"artifactLocation": {"uri": %q}, "region": {"startLine": %d}}}]}`, rule, file, line)
	}
	lint(found("unused", "web/cart.js", 3), found("stale", "out/made.js", 1))
	t.Setenv(findingsVar, "out")
	code, text, stderr := run("keep", "--repo", r.Dir)
	if code != exitOK || strings.Contains(text, "a secret") {
		t.Fatalf("caliper keep = %d %q %q", code, text, stderr)
	}
	says(t, stderr, "2 findings from checkers, 1 of them in no file of this commit, to keep")
	r.Git("notes", "--ref", "refs/notes/caliper", "add", "-m", text, "HEAD")

	r.Git("mv", "web/cart.js", "web/basket.js")
	r.Write("web/basket.js", "// first\n"+body)
	lint(found("unused", "web/basket.js", 4), found("shadow", "web/basket.js", 9), found("stale", "out/made.js", 2))
	out := shape(t, r, "--since", first, "--level", "file")
	says(t, out, "moved    file      web/cart.js to web/basket.js", "new      finding   web/basket.js lint shadow: 1 time")
	if strings.Contains(out, "unused") || strings.Contains(out, "stale") {
		t.Errorf("an old finding reads as new:\n%s", out)
	}
	lint(found("unused", "web/basket.js", 4))
	says(t, shape(t, r, "--since", first), "gone     finding   the repository lint stale: 1 time")

	// Only an answer that tells of findings reads the file.
	r.Write("out/lint.sarif", "cut off")
	for want, args := range map[int][]string{exitOK: {"ties", "web"}, exitFailed: {"shape", "--since", first}} {
		if code, out, stderr := run(append(args, "--repo", r.Dir)...); code != want {
			t.Errorf("caliper %v = %d, want %d\n%s%s", args, code, want, out, stderr)
		}
	}
}
