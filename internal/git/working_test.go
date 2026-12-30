package git_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/gittest"
)

func working(t *testing.T, r *gittest.Repo) *git.Working {
	t.Helper()
	repo, err := git.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := repo.Working(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	return w
}

// The made-up commit holds what `git add -A` and a commit would, whatever
// was staged, and the repository is as it was.
func TestWorkingHoldsWhatACommitWould(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write(".gitignore", "*.log\n")
	for _, name := range []string{"edited", "staged", "gone", "gone-staged", "was-dir/file", "same"} {
		r.Write(name, name+"\n")
	}
	r.Write("moved", strings.Repeat("moved\n", 9))
	r.Commit("start")
	r.Write("staged", "staged\nonce\n")
	r.Write("new-staged", "new\n")
	r.Git("add", "staged", "new-staged")
	r.Git("rm", "-q", "gone-staged")
	r.Move("moved", "deep/moved")
	r.Write("staged", "staged\nonce\ntwice\n")
	r.Write("edited", "EDITED\n") // as long as before
	r.Write("new file\twith a tab", "new\n")
	r.Write("intended", "to add\n")
	r.Git("add", "-N", "intended")
	r.Write("noise.log", "ignored\n")
	for _, name := range []string{"gone", "was-dir"} {
		if err := os.RemoveAll(filepath.Join(r.Dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	r.Write("was-dir", "now a file\n")
	// Another repository inside this one, with nothing committed.
	r.Write("inner/file", "not ours\n")
	r.Git("init", "-q", "inner")

	state := func() string {
		index, err := os.ReadFile(filepath.Join(r.Dir, ".git", "index"))
		if err != nil {
			t.Fatal(err)
		}
		return string(index) + r.Git("count-objects", "-v") + r.Git("for-each-ref")
	}
	was := state()
	w := working(t, r)
	ctx := context.Background()
	got, err := w.Repo.Files(ctx, w.Commit)
	if err != nil {
		t.Fatal(err)
	}
	if state() != was {
		t.Error("reading the working tree changed the repository")
	}
	held := map[string]string{}
	for _, name := range got {
		text, err := w.Repo.Read(ctx, w.Commit, name)
		if err != nil {
			t.Fatal(err)
		}
		held[name] = string(text)
	}
	if held["edited"] != "EDITED\n" || held["staged"] != "staged\nonce\ntwice\n" || held["was-dir"] != "now a file\n" {
		t.Errorf("an edit is missing: %q", held)
	}
	if again := working(t, r); again.Commit != w.Commit || w.Commit == w.Head {
		t.Errorf("the same edits are %s and then %s, on %s", w.Commit, again.Commit, w.Head)
	}
	if err := os.RemoveAll(filepath.Join(r.Dir, "inner")); err != nil {
		t.Fatal(err)
	}
	r.Commit("all of it")
	want := strings.Split(r.Git("-c", "core.quotePath=false", "ls-tree", "-r", "-z", "--name-only", "HEAD"), "\x00")
	want = slices.DeleteFunc(want, func(s string) bool { return s == "" })
	if !slices.Equal(got, want) {
		t.Errorf("the working tree holds\n%q\nand a commit of it\n%q", got, want)
	}
	// Committed, it is a commit like any other.
	if w := working(t, r); w.Commit != w.Head || w.Head != r.Git("rev-parse", "HEAD") {
		t.Errorf("a clean working tree is %s, and HEAD is %s", w.Commit, w.Head)
	}
}

// Git tells an edited file by its size and time. One edited in the moment
// the index was written has both as they were.
func TestWorkingSeesAnEditMadeInTheSameMoment(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("a", "one\n")
	r.Commit("start")
	r.Write("a", "two\n")
	when := time.Now().Truncate(time.Second)
	for _, name := range []string{"a", ".git/index"} {
		if err := os.Chtimes(filepath.Join(r.Dir, name), when, when); err != nil {
			t.Fatal(err)
		}
	}
	if w := working(t, r); w.Commit == w.Head {
		t.Error("the edit is not seen")
	}
}

// A conflict that waits to be solved is read as the files stand.
func TestWorkingReadsThroughAConflict(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("a", "start\n")
	r.Commit("start")
	r.Git("branch", "other")
	r.Write("a", "ours\n")
	r.Commit("ours")
	r.Git("checkout", "-q", "other")
	r.Write("a", "theirs\n")
	r.Commit("theirs")
	r.Git("read-tree", "-m", "main~1", "other", "main")
	if r.Git("ls-files", "-u") == "" {
		t.Fatal("there is no conflict to read through")
	}
	w := working(t, r)
	if text, err := w.Repo.Read(context.Background(), w.Commit, "a"); err != nil || string(text) != "theirs\n" {
		t.Errorf("a holds %q: %v", text, err)
	}
}

// A hook of the person's, or of the repository's, never runs.
func TestWorkingRunsNoHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook is a shell script")
	}
	t.Parallel()
	r := gittest.New(t)
	r.Write("a", "one\n")
	r.Commit("start")
	hook := filepath.Join(r.Dir, ".git", "hooks", "post-index-change")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+r.Dir+"/ran'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Write("a", "two\n")
	working(t, r)
	if _, err := os.Stat(filepath.Join(r.Dir, "ran")); err == nil {
		t.Error("the hook ran")
	}
}

// A linked worktree has its own edits, a directory below the top reads the
// whole of it, and a bare repository has only its HEAD.
func TestWorkingIsOfTheWorktreeAskedFrom(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("in/a", "one\n")
	head := r.Commit("start")
	side := filepath.Join(t.TempDir(), "side")
	r.Git("worktree", "add", "-q", side)
	if err := os.WriteFile(filepath.Join(side, "b"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(t.TempDir(), "bare")
	r.Git("clone", "-q", "--bare", ".", bare)
	for dir, want := range map[string]int{r.Dir: 1, filepath.Join(side, "in"): 2, bare: 1, filepath.Join(r.Dir, ".git"): 1} {
		repo, err := git.Open(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		w, err := repo.Working(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		files, err := w.Repo.Files(context.Background(), w.Commit)
		if err != nil || len(files) != want || w.Head != head || (want == 1) != (w.Commit == head) {
			t.Errorf("%s holds %q at %s: %v", dir, files, w.Commit, err)
		}
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}
}
