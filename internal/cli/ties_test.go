package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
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
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "1 pair of files often change together with no link between them, at " + last + ".\n" + unread +
			"pair  together  either  files\n   1         6       7  app/send.zorp  store/take.zorp\n"},
		{[]string{"./store/take.zorp"}, "1 file often changed together with store/take.zorp with no link between them, at " + last + ".\n" + unread +
			"pair  together  either  files\n   1         6       7  app/send.zorp\n"},
		{[]string{"app/other.zorp"}, "0 files often changed together with app/other.zorp with no link between them, at " + last + ".\n" + unread},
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
	args, pair, pages := []string{"ties", "--repo", r.Dir, "--", first}, 0, 0
	for args != nil {
		code, out, stderr := run(args...)
		if code != exitOK || len(out) > answerLimit {
			t.Fatalf("caliper %v = %d, %d bytes, %s", args, code, len(out), stderr)
		}
		pages++
		args = nil
		for _, line := range strings.Split(strings.TrimSpace(out), "\n")[3:] {
			if call, more := strings.CutPrefix(line, "more: caliper "); more {
				words, found := strings.CutSuffix(call, " '"+first+"'")
				if !found {
					t.Fatalf("the call drops the file: %s", line)
				}
				args = append(strings.Fields(words), first)
				continue
			}
			pair++
			if !strings.HasPrefix(strings.TrimSpace(line), fmt.Sprintf("%d ", pair)) {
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
		{[]string{"take.zorp"}, exitFailed, "from the repository's root"},
		{[]string{"--from", "2"}, exitUsage, "--from 2"},
		{[]string{"app/send.zorp", "more"}, exitUsage, "too many"},
		{[]string{"--help"}, exitOK, "[file]"},
	} {
		code, out, stderr := run(append([]string{"ties", "--repo", r.Dir}, c.args...)...)
		if code != c.code || out != "" || !strings.Contains(stderr, c.says) {
			t.Errorf("caliper ties %v = %d, stdout %q, stderr %q", c.args, code, out, stderr)
		}
	}
}
