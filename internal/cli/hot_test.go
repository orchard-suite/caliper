package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
)

// The repository is in a language no toolchain knows, and nothing in it
// says how it is built.
func TestHotRanksARepositoryInAnyLanguage(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("store/open.zorp", "fnord open\n  gleep\nend\n")
	r.Write("store/close.zorp", "fnord close\nend\n")
	r.Write("app/main.zorp", strings.Repeat("gleep\n", 6))
	r.Write("logo.bin", "\x00\x01")
	first := r.Commit("start")
	r.Write("store/open.zorp", "fnord open\n  gleep gleep\nend\n")
	r.Commit("open")
	r.Move("store/close.zorp", "store/shut.zorp")
	last := r.Commit("rename")

	code, out, stderr := run("hot", "--repo", r.Dir)
	want := "3 modules at " + last[:12] + ", hottest first. Heat is changes times lines.\n" +
		"No linter or scanner has reported here. Free ones that fit: gitleaks. To add them: caliper checkers --repo " + quote(r.Dir) + "\n" +
		"rank  heat  changes  lines  module\n" +
		"   1    15        3      5  store/\n" +
		"   2     6        1      6  app/\n" +
		"   3     0        1      0  ./\n"
	if code != exitOK || out != want || stderr != "" {
		t.Errorf("caliper hot = %d %q\n%s\nwant\n%s", code, stderr, out, want)
	}
	if _, out, _ = run("hot", "--repo", r.Dir, "--at", first); !strings.Contains(out, "   1     6        1      6  app/\n") {
		t.Errorf("at the first commit, app is the hottest:\n%s", out)
	}
}

// Where a reader knows the language, a module is a package and goes by its
// import path.
func TestHotNamesGoPackages(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("go.mod", "module example.com/acme/app\n")
	r.Write("store/store.go", "package store\n\nimport \"os\"\n")
	r.Write("store/schema.sql", "gleep\n")
	r.Commit("start")
	_, out, stderr := run("hot", "--repo", r.Dir)
	for _, want := range []string{"3 modules", "  3  example.com/acme/app/store\n", "  1  store/\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("caliper hot lacks %q: %s\n%s", want, stderr, out)
		}
	}
}

// Each answer stays under the limit, and the calls the answers name read
// every module once, even when someone commits between two of them.
func TestHotNamesTheCallThatReadsMore(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	const modules = 150
	for i := range modules {
		r.Write(fmt.Sprintf("module-%03d/%s/a.zorp", i, strings.Repeat("x", i)), strings.Repeat("gleep\n", i+1))
	}
	r.Write(strings.Repeat(strings.Repeat("é", 100)+"/", 4)+"a.zorp", "gleep\n")
	r.Commit("start")

	args := []string{"hot", "--repo", r.Dir}
	rank, pages := 0, 0
	for args != nil {
		code, out, stderr := run(args...)
		if code != exitOK || len(out) > answerLimit {
			t.Fatalf("caliper %v = %d, %d bytes, %s", args, code, len(out), stderr)
		}
		pages++
		args = nil
		_, table, _ := strings.Cut(strings.TrimSpace(out), "  module\n")
		for line := range strings.SplitSeq(table, "\n") {
			if call, more := strings.CutPrefix(line, "more: caliper "); more {
				args = strings.Fields(call)
				continue
			}
			rank++
			if !strings.HasPrefix(strings.TrimSpace(line), fmt.Sprintf("%d ", rank)) {
				t.Fatalf("rank %d reads %q", rank, line)
			}
		}
		r.Write(fmt.Sprintf("later-%d/a.zorp", pages), strings.Repeat("gleep\n", 999))
		r.Commit("later")
	}
	if rank != modules+1 || pages < 2 {
		t.Errorf("%d pages name %d modules, want %d", pages, rank, modules+1)
	}
}

func TestHotSaysWhenHistoryIsCutOff(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("a.zorp", "gleep\n")
	r.Commit("one")
	r.Write("a.zorp", "gleep gleep\n")
	r.Commit("two")
	clone := t.TempDir()
	r.Git("clone", "-q", "--depth", "1", "file://"+r.Dir, clone)
	if _, out, _ := run("hot", "--repo", r.Dir); strings.Contains(out, "cut off") {
		t.Errorf("a full clone is called cut off:\n%s", out)
	}
	if code, out, _ := run("hot", "--repo", clone); code != exitOK || !strings.Contains(out, "cut off") {
		t.Errorf("caliper hot = %d:\n%s", code, out)
	}
}

func TestHotRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("a.zorp", "gleep\n")
	r.Commit("one")
	for _, c := range []struct {
		args []string
		code int
		says string
	}{
		{[]string{"--repo", t.TempDir()}, exitFailed, "not a git repository"},
		{[]string{"--repo", r.Dir, "--at", "nowhere"}, exitFailed, `"nowhere"`},
		{[]string{"--repo", r.Dir, "--from", "2"}, exitUsage, "--from 2"},
		{[]string{"--repo", r.Dir, "--from", "0"}, exitUsage, "--from 0"},
		{[]string{"--sideways"}, exitUsage, "-sideways"},
		{[]string{r.Dir}, exitUsage, "too many"},
		{[]string{"--help"}, exitOK, "-from rank"},
	} {
		code, out, stderr := run(append([]string{"hot"}, c.args...)...)
		if code != c.code || out != "" || !strings.Contains(stderr, c.says) {
			t.Errorf("caliper hot %v = %d, stdout %q, stderr %q", c.args, code, out, stderr)
		}
	}
}

func TestQuoteWritesOneWordForAShell(t *testing.T) {
	for word, want := range map[string]string{"/src/store": "/src/store", "/my src": "'/my src'", "it's": `'it'\''s'`, "": "''"} {
		if got := quote(word); got != want {
			t.Errorf("quote(%q) = %s, want %s", word, got, want)
		}
	}
}

// A Terraform root goes by its name in the catalog, and a company's list
// that is named and not there is an error, never an order left out.
func TestHotNamesTerraformRoots(t *testing.T) {
	r := gittest.New(t)
	r.Git("remote", "add", "origin", "https://github.com/acme/infra.git")
	r.Write("network/main.tf", "terraform {\n  backend \"s3\" {}\n}\n")
	r.Commit("start")
	list := filepath.Join(t.TempDir(), "roots.yaml")
	t.Setenv(rootsVar, list)
	if code, _, stderr := run("hot", "--repo", r.Dir); code != exitFailed || !strings.Contains(stderr, rootsVar+": the list of Terraform roots") {
		t.Errorf("a list that is not there: %d, %s", code, stderr)
	}
	if err := os.WriteFile(list, []byte("- root: github/acme/infra/network\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, out, stderr := run("hot", "--repo", r.Dir); !strings.Contains(out, "  github/acme/infra/network\n") {
		t.Errorf("caliper hot names no root: %s\n%s", stderr, out)
	}
}
