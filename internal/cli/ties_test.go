package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
	"github.com/orchard-suite/caliper/internal/laws"
)

// tied is a made-up repository where the wire's two ends change together, and
// a third file changes alone. It answers each commit's id, oldest first.
func tied(t *testing.T) (r *gittest.Repo, commits []string) {
	t.Helper()
	r = gittest.New(t)
	for i := range 6 {
		r.Write("app/send.zorp", strings.Repeat("send\n", i+1))
		r.Write("store/take.zorp", strings.Repeat("take\n", i+1))
		commits = append(commits, r.Commit("wire"))
	}
	r.Write("app/other.zorp", "gleep\n")
	r.Write("app/send.zorp", "send\n")
	return r, append(commits, r.Commit("alone"))
}

func TestTiesShowsFilesThatChangeTogether(t *testing.T) {
	t.Parallel()
	r, commits := tied(t)
	last := commits[len(commits)-1][:12]
	const unread = "No reader found links in this code, so some of these may have one.\n"
	const unlinked = "No reader found a link to or from this code, so what it uses, what uses it, and what a change reaches are not known.\n\n"
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "1 pair of files often change together with no link between them, at " + last + ".\n" + unread +
			"pair  together  either  files\n   1         6       7  app/send.zorp  store/take.zorp\n"},
		{[]string{"./store/take.zorp"}, "store/take.zorp, at " + last + ".\n" + unlinked +
			"Often changes with 1 file outside it, 1 with no link to say why.\n" +
			"together  either  link  files\n       6       7    no  app/send.zorp\n"},
		{[]string{"app"}, "app/, 2 files, at " + last + ".\n" + unlinked +
			"1 pair of files often change together across its edge, 1 with no link to say why.\n" +
			"together  either  link  files\n       6       7    no  app/send.zorp  store/take.zorp\n"},
		{[]string{"app/other.zorp"}, "app/other.zorp, at " + last + ".\n" + unlinked +
			"Often changes with 0 files outside it, 0 with no link to say why.\n"},
	} {
		code, out, stderr := run(append([]string{"ties", "--repo", r.Dir}, c.args...)...)
		if code != exitOK || out != c.want || stderr != "" {
			t.Errorf("caliper ties %v = %d %q\n%s\nwant\n%s", c.args, code, stderr, out, c.want)
		}
	}
}

// The count at a past commit is what it was that day, whatever came later.
func TestTiesCountsAtAnyPastCommit(t *testing.T) {
	t.Parallel()
	r, commits := tied(t)
	for i, commit := range commits {
		want := "0 pairs"
		if i >= 4 {
			want = "1 pair "
		}
		code, out, stderr := run("ties", "--repo", r.Dir, "--at", commit)
		if code != exitOK || !strings.HasPrefix(out, want) || !strings.Contains(out, commit[:12]) {
			t.Errorf("after %d commits: %d %s\n%swant %s", i+1, code, stderr, out, want)
		}
	}
}

func TestTiesNamesTheCallThatReadsMore(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	const files = 40
	for i := range 5 {
		for f := range files {
			r.Write(fmt.Sprintf("-made up/%02d-%s.zorp", f, strings.Repeat("x", 90)), strings.Repeat("gleep\n", i+1))
		}
		r.Commit("all")
	}
	// A name with a dash and a space reads back from the call as one word.
	first := fmt.Sprintf("-made up/00-%s.zorp", strings.Repeat("x", 90))
	args, pair, pages := []string{"ties", "--show", "changes", "--repo", r.Dir, "--", first}, 0, 0
	for args != nil {
		code, out, stderr := run(args...)
		if code != exitOK || len(out) > answerLimit {
			t.Fatalf("caliper %v = %d, %d bytes, %s", args, code, len(out), stderr)
		}
		pages++
		args = nil
		for _, line := range strings.Split(strings.TrimSpace(out), "\n")[5:] {
			if call, more := strings.CutPrefix(line, "more: caliper "); more {
				words, found := strings.CutSuffix(call, " '"+first+"'")
				if !found {
					t.Fatalf("the call drops the file: %s", line)
				}
				args = append(strings.Fields(words), first)
				continue
			}
			pair++
			if !strings.Contains(line, fmt.Sprintf("/%02d-", pair)) {
				t.Fatalf("pair %d reads %q", pair, line)
			}
		}
	}
	if pair != files-1 || pages < 2 {
		t.Errorf("%d pages name %d files, want %d", pages, pair, files-1)
	}
}

func TestTiesRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	r, _ := tied(t)
	for _, c := range []struct {
		args []string
		code int
		says string
	}{
		{[]string{"take.zorp"}, exitFailed, "such as store/take.zorp"},
		{[]string{"--from", "2"}, exitUsage, "--from 2"},
		{[]string{"app/send.zorp", "more"}, exitUsage, "too many"},
		{[]string{"--help"}, exitOK, "[part]"},
		{[]string{"--show", "uses"}, exitUsage, "none is named"},
		{[]string{"app", "--from", "2"}, exitUsage, "--from needs --show"},
		{[]string{"app", "--show", "all"}, exitUsage, "used-by, uses, changes, laws, reach"},
		{[]string{"app", "--show", "changes", "--from", "3"}, exitUsage, "--from 3"},
	} {
		code, out, stderr := run(append([]string{"ties", "--repo", r.Dir}, c.args...)...)
		if code != c.code || out != "" || !strings.Contains(stderr, c.says) {
			t.Errorf("caliper ties %v = %d, stdout %q, stderr %q", c.args, code, out, stderr)
		}
	}
}

// layered is a made-up Go repository: users of a store, a test of it, and
// as many packages over them as asked for.
func layered(t *testing.T, over int) *gittest.Repo {
	t.Helper()
	r := gittest.New(t)
	r.Write("go.mod", "module example.com/acme/app\n")
	r.Write("store/store.go", "package store\n\nimport \"os\"\n")
	r.Write("store/store_test.go", "package store\n\nimport \"testing\"\n")
	r.Write("api/api.go", "package api\n\nimport \"example.com/acme/app/store\"\n")
	r.Write("api/api_test.go", "package api\n")
	for i := range over {
		r.Write(fmt.Sprintf("cmd/tool%03d/main.go", i), "package main\n\nimport \"example.com/acme/app/api\"\n")
	}
	r.Commit("start")
	return r
}

func TestTiesSaysWhatAChangeReaches(t *testing.T) {
	t.Parallel()
	r := layered(t, 1)
	head := r.Git("rev-parse", "HEAD")[:12]
	code, out, stderr := run("ties", "--repo", r.Dir, "store")
	want := `example.com/acme/app/store (go), 2 files, at ` + head + `.

Used by 1 part.
files  tests  part
    1      0  example.com/acme/app/api

Uses 2 parts, 0 of them held here.
files    from  part
    1  go-std  os
    1  go-std  testing

0 pairs of files often change together across its edge, 0 with no link to say why.

A change can reach 2 more parts, with 2 test files behind it, 1 of them its own.
steps  tests  part
    1      1  example.com/acme/app/api
    2      0  example.com/acme/app/cmd/tool000
`
	if code != exitOK || out != want || stderr != "" {
		t.Errorf("caliper ties store = %d %q\n%s\nwant\n%s", code, stderr, out, want)
	}
}

// Nothing has to be committed, or even staged, and the calls an answer names
// read the edits too.
func TestTiesAnswersOnAWorkingTree(t *testing.T) {
	t.Parallel()
	r := layered(t, 200)
	r.Write("web/web.go", "package web\n\nimport \"example.com/acme/app/store\"\n")
	r.Write("api/api.go", "package api\n")
	_, out, _ := run("ties", "--repo", r.Dir, "store")
	if !strings.Contains(out, "with edits not committed") || !strings.Contains(out, "example.com/acme/app/web\n") || strings.Contains(out, "acme/app/api\n") {
		t.Errorf("the edits are not read:\n%s", out)
	}
	if _, out, _ = run("ties", "--repo", r.Dir, "--at", "HEAD", "store"); strings.Contains(out, "app/web") || !strings.Contains(out, "app/api\n") {
		t.Errorf("--at HEAD reads the edits:\n%s", out)
	}
	r.Write("api/api.go", "package api\n\nimport \"example.com/acme/app/store\"\n")
	_, out, _ = run("ties", "--repo", r.Dir, "store")
	if want := "more: caliper ties --repo " + quote(r.Dir) + " --show reach --from "; !strings.Contains(out, want) {
		t.Errorf("no line says %q:\n%s", want, out)
	}
	if len(out) > answerLimit {
		t.Errorf("the answer holds %d bytes", len(out))
	}
}

func TestTiesNamesTheLawsThatBindAPart(t *testing.T) {
	t.Parallel()
	r, _, _ := acme(t)
	ask := func(args ...string) string {
		t.Helper()
		code, out, stderr := run(append([]string{"ties", "--repo", r.Dir}, args...)...)
		if code != exitOK || len(out) > answerLimit {
			t.Fatalf("caliper ties %v = %d, %d bytes, %q", args, code, len(out), stderr)
		}
		return out
	}
	if out := ask("app"); strings.Contains(out, "aw") {
		t.Errorf("a repository with no laws hears of them:\n%s", out)
	}
	says(t, ask("app", "--show", "laws"), "Bound by no law: the repository holds no laws/caliper.yaml.\n")

	r.Write(laws.Path, acmeLaws)
	want := "Bound by 3 laws.\n   limits       law  says\n" +
		"its users  top-down  The app uses the web, and the web uses the store.\n" +
		" its uses     apart  The app never uses the far package.\n" +
		" its uses  one-user  Only the web may use the far package.\n"
	says(t, ask("app"), want)
	says(t, ask("app", "--show", "laws"), want)
	says(t, ask("example.com/far"), "Bound by 2 laws.\n", "its users  one-user  ", "its users     apart  ")
	says(t, ask("web"), "Bound by 1 law.\n", "both  top-down  ")

	r.Write(laws.Path, "laws: nonsense\n")
	says(t, ask("app"), "The laws that bind it are not known: laws/caliper.yaml is refused", "Used by ")
}
