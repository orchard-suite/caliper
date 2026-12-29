package git_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/gittest"
)

func history(t *testing.T, dir string) []git.Commit {
	t.Helper()
	repo, err := git.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := repo.Commit(context.Background(), "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	list, err := repo.History(context.Background(), commit)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// touched is each file with the commits that touched it, by their subjects,
// sorted: two branches have no order between them. A commit that renamed the
// file has the old path after it.
func touched(t *testing.T, r *gittest.Repo) map[string][]string {
	t.Helper()
	got := map[string][]string{}
	for _, c := range history(t, r.Dir) {
		subject := r.Git("log", "-1", "--format=%s", c.ID)
		for _, f := range c.Touched {
			word := subject
			if f.From != "" {
				word += " from " + f.From
			}
			got[f.Path] = append(got[f.Path], word)
		}
	}
	for _, words := range got {
		slices.Sort(words)
	}
	return got
}

func TestEachFileHasEveryChangeMadeToIt(t *testing.T) {
	edit := func(r *gittest.Repo, path, word, message string) {
		r.Write(path, body(word)+message+"\n")
		r.Commit(message)
	}
	rename := func(r *gittest.Repo, from, to string) {
		r.Move(from, to)
		r.Commit("rename")
	}
	for name, tc := range map[string]struct {
		do   func(r *gittest.Repo)
		want map[string][]string
	}{
		"renamed twice": {
			func(r *gittest.Repo) {
				edit(r, "a", "a", "one")
				rename(r, "a", "x")
				edit(r, "x", "a", "two")
				rename(r, "x", "dir/y")
			},
			map[string][]string{"dir/y": {"one", "rename from a", "rename from x", "start", "two"}, "b": {"start"}},
		},
		"renamed and rewritten": {
			func(r *gittest.Repo) { rename(r, "a", "x"); edit(r, "x", "other", "rewrite") },
			map[string][]string{"x": {"rename from a", "rewrite", "start"}, "b": {"start"}},
		},
		"a new file took its path": {
			func(r *gittest.Repo) { rename(r, "a", "x"); edit(r, "a", "new", "new"); edit(r, "a", "new", "newer") },
			map[string][]string{"x": {"rename from a", "start"}, "a": {"new", "newer"}, "b": {"start"}},
		},
		"it took the path of one that is gone": {
			func(r *gittest.Repo) {
				edit(r, "b", "b", "lost")
				r.Git("rm", "-q", "b")
				r.Commit("delete")
				rename(r, "a", "b")
			},
			map[string][]string{"b": {"rename from a", "start"}},
		},
		"two moved along in one commit": {
			func(r *gittest.Repo) {
				edit(r, "a", "a", "one")
				edit(r, "b", "b", "two")
				r.Move("a", "c")
				r.Move("b", "d")
				r.Commit("both")
			},
			map[string][]string{"c": {"both from a", "one", "start"}, "d": {"both from b", "start", "two"}},
		},
		"renamed, then deleted": {
			func(r *gittest.Repo) {
				rename(r, "a", "x")
				edit(r, "x", "a", "one")
				r.Git("rm", "-q", "x")
				r.Commit("delete")
			},
			map[string][]string{"b": {"start"}},
		},
		"deleted and brought back": {
			func(r *gittest.Repo) {
				r.Git("rm", "-q", "a")
				r.Commit("delete")
				edit(r, "a", "a", "back")
			},
			map[string][]string{"a": {"back", "start"}, "b": {"start"}},
		},
		// The merge holds nothing of its own, and the change made to the old
		// path on the other branch is the renamed file's.
		"renamed on one branch and changed on the other": {
			func(r *gittest.Repo) {
				r.Git("checkout", "-q", "-b", "side")
				rename(r, "a", "x")
				edit(r, "x", "a", "on the side")
				r.Git("checkout", "-q", "main")
				edit(r, "b", "b", "meanwhile")
				r.Write("a", "first\n"+body("a"))
				r.Commit("on main")
				r.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
			},
			map[string][]string{"x": {"on main", "on the side", "rename from a", "start"}, "b": {"meanwhile", "start"}},
		},
		"made and renamed in the merge itself": {
			func(r *gittest.Repo) {
				r.Git("checkout", "-q", "-b", "side")
				edit(r, "b", "b", "on the side")
				r.Git("checkout", "-q", "main")
				edit(r, "a", "a", "on main")
				r.Git("merge", "-q", "--no-ff", "--no-commit", "side")
				r.Move("a", "x")
				r.Write("c", body("c"))
				r.Commit("merge")
			},
			map[string][]string{"x": {"merge from a", "on main", "start"}, "c": {"merge"}, "b": {"on the side", "start"}},
		},
		"renamed on main and changed on the branch": {
			func(r *gittest.Repo) {
				r.Git("checkout", "-q", "-b", "side")
				edit(r, "a", "a", "on the side")
				r.Git("checkout", "-q", "main")
				rename(r, "a", "x")
				r.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
				edit(r, "x", "a", "after")
			},
			map[string][]string{"x": {"after", "on the side", "rename from a", "start"}, "b": {"start"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := gittest.New(t)
			r.Write("a", body("a"))
			r.Write("b", body("b"))
			r.Commit("start")
			tc.do(r)
			got := touched(t, r)
			for path, want := range tc.want {
				if !slices.Equal(got[path], want) {
					t.Errorf("%s was touched by %q, want %q", path, got[path], want)
				}
				delete(got, path)
			}
			if len(got) != 0 {
				t.Errorf("files that are not here were touched: %q", got)
			}
		})
	}
}

func TestACommitHasItsAuthorAndItsTime(t *testing.T) {
	r := gittest.New(t)
	commit := func(email string) {
		r.Write("a", email)
		r.Git("add", "-A")
		r.Git("-c", "user.email="+email, "commit", "-q", "-m", "by "+email)
	}
	t.Setenv("GIT_COMMITTER_DATE", "1700000000 +0900")
	commit("One@Example.com")
	commit("two@example.com")
	authors := func() []string {
		var got []string
		for _, c := range history(t, r.Dir) {
			got = append(got, c.Author)
			if c.When != 1700000000 {
				t.Errorf("%s was made at %d", c.ID, c.When)
			}
		}
		return got
	}

	// A .mailmap a person keeps, or one where Caliper was started, is not the
	// repository's.
	stray := t.TempDir()
	text := "Stray <stray@example.com> <two@example.com>\n"
	if err := os.WriteFile(filepath.Join(stray, ".mailmap"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "mailmap.file")
	t.Setenv("GIT_CONFIG_VALUE_0", filepath.Join(stray, ".mailmap"))
	t.Chdir(stray)
	if got := authors(); !slices.Equal(got, []string{"two@example.com", "one@example.com"}) {
		t.Errorf("authors = %q", got)
	}

	r.Write(".mailmap", "One <one@example.com> <two@example.com>\n")
	commit("two@example.com")
	if got := authors(); !slices.Equal(got, []string{"one@example.com", "one@example.com", "one@example.com"}) {
		t.Errorf("authors = %q, want one person", got)
	}
}

// The oldest commit a cut off clone has looks as if it added every file.
func TestACloneCutOffClaimsNoChangeItCannotSee(t *testing.T) {
	r := gittest.New(t)
	r.Write("a", body("a"))
	r.Write("b", body("b"))
	r.Commit("start")
	for _, word := range []string{"one", "two"} {
		r.Write("a", body("a")+word)
		r.Commit(word)
	}
	clone := gittest.New(t)
	clone.Git("fetch", "-q", "--depth=2", "file://"+filepath.ToSlash(r.Dir), "main")
	clone.Git("reset", "-q", "--hard", "FETCH_HEAD")
	if got := touched(t, clone); len(got) != 1 || strings.Join(got["a"], ",") != "two" {
		t.Errorf("touched = %q, want only the last change", got)
	}
}
