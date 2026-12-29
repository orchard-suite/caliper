package git_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/gittest"
)

// body is a file's text that git knows from any other word's.
func body(word string) string {
	var b strings.Builder
	for i := range 12 {
		fmt.Fprintf(&b, "%s line %d\n", word, i)
	}
	return b.String()
}

func moves(t *testing.T, dir, from, to string) git.Moves {
	t.Helper()
	repo, err := git.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := repo.Moves(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// want holds where each file should be now, and "" for one that is gone.
func check(t *testing.T, m git.Moves, want map[string]string) {
	t.Helper()
	for old, path := range want {
		if got, ok := m.Next(old); got != path || ok != (path != "") {
			t.Errorf("%s is now %q, %v, want %q", old, got, ok, path)
		}
	}
}

func TestAFileIsFollowedThroughItsHistory(t *testing.T) {
	for name, tc := range map[string]struct {
		steps []func(r *gittest.Repo)
		want  map[string]string
	}{
		"renamed": {
			[]func(*gittest.Repo){func(r *gittest.Repo) { r.Move("a", "dir/x") }},
			map[string]string{"a": "dir/x", "b": "b"},
		},
		"renamed, then rewritten": {
			[]func(*gittest.Repo){
				func(r *gittest.Repo) { r.Move("a", "x") },
				func(r *gittest.Repo) { r.Write("x", body("other")) },
			},
			map[string]string{"a": "x", "b": "b"},
		},
		"renamed twice": {
			[]func(*gittest.Repo){
				func(r *gittest.Repo) { r.Move("a", "x") },
				func(r *gittest.Repo) { r.Move("x", "y") },
			},
			map[string]string{"a": "y", "b": "b"},
		},
		"renamed and put back": {
			[]func(*gittest.Repo){
				func(r *gittest.Repo) { r.Move("a", "x") },
				func(r *gittest.Repo) { r.Move("x", "a") },
			},
			map[string]string{"a": "a", "b": "b"},
		},
		"renamed, and a new file took its path": {
			[]func(*gittest.Repo){
				func(r *gittest.Repo) { r.Move("a", "x") },
				func(r *gittest.Repo) { r.Write("a", body("new")) },
			},
			map[string]string{"a": "x", "b": "b"},
		},
		"renamed to the path of one that was deleted": {
			[]func(*gittest.Repo){
				func(r *gittest.Repo) { r.Git("rm", "-q", "b") },
				func(r *gittest.Repo) { r.Move("a", "b") },
			},
			map[string]string{"a": "b", "b": ""},
		},
		"two that traded paths": {
			[]func(*gittest.Repo){
				func(r *gittest.Repo) { r.Move("a", "x") },
				func(r *gittest.Repo) { r.Move("b", "a") },
				func(r *gittest.Repo) { r.Move("x", "b") },
			},
			map[string]string{"a": "b", "b": "a"},
		},
		"renamed, then deleted": {
			[]func(*gittest.Repo){
				func(r *gittest.Repo) { r.Move("a", "x") },
				func(r *gittest.Repo) { r.Git("rm", "-q", "x") },
			},
			map[string]string{"a": "", "b": "b"},
		},
		"deleted and brought back": {
			[]func(*gittest.Repo){
				func(r *gittest.Repo) { r.Git("rm", "-q", "a") },
				func(r *gittest.Repo) { r.Write("a", body("a")) },
			},
			map[string]string{"a": "a", "b": "b"},
		},
		"renamed on a branch that was merged": {
			[]func(*gittest.Repo){func(r *gittest.Repo) {
				r.Git("checkout", "-q", "-b", "side")
				r.Move("a", "x")
				r.Commit("rename")
				r.Write("x", body("other"))
				r.Commit("rewrite")
				r.Git("checkout", "-q", "main")
				r.Write("c", body("c"))
				r.Commit("meanwhile")
				r.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
			}},
			map[string]string{"a": "x", "b": "b"},
		},
		"renamed in the merge itself": {
			[]func(*gittest.Repo){func(r *gittest.Repo) {
				r.Git("checkout", "-q", "-b", "side")
				r.Write("c", body("c"))
				r.Commit("side work")
				r.Git("checkout", "-q", "main")
				r.Git("merge", "-q", "--no-ff", "--no-commit", "side")
				r.Move("a", "x")
			}},
			map[string]string{"a": "x", "b": "b"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := gittest.New(t)
			r.Write("a", body("a"))
			r.Write("b", body("b"))
			from := r.Commit("start")
			to := from
			for _, step := range tc.steps {
				step(r)
				to = r.Commit("step")
			}
			check(t, moves(t, r.Dir, from, to), tc.want)

			// The other way round, each file that is still there leads back.
			back := map[string]string{}
			for old, path := range tc.want {
				if path != "" {
					back[path] = old
				}
			}
			check(t, moves(t, r.Dir, to, from), back)
		})
	}
}

func TestAFileIsFollowedFromOneBranchToAnother(t *testing.T) {
	r := gittest.New(t)
	r.Write("a", body("a"))
	r.Write("b", body("b"))
	r.Commit("start")
	r.Git("checkout", "-q", "-b", "side")
	r.Move("a", "x")
	r.Commit("rename")
	r.Write("x", body("other"))
	side := r.Commit("rewrite")
	r.Git("checkout", "-q", "main")
	r.Move("b", "y")
	r.Commit("rename")
	r.Write("y", body("another"))
	main := r.Commit("rewrite")
	check(t, moves(t, r.Dir, side, main), map[string]string{"x": "a", "b": "y"})
}

func TestACloneCutOffStillFollowsWhatItsTreesShow(t *testing.T) {
	r := gittest.New(t)
	r.Write("a", body("a"))
	from := r.Commit("start")
	r.Move("a", "x")
	to := r.Commit("rename")
	r.Git("config", "uploadpack.allowAnySHA1InWant", "true")

	clone := gittest.New(t)
	url := "file://" + filepath.ToSlash(r.Dir)
	clone.Git("fetch", "-q", "--depth=1", url, from)
	clone.Git("fetch", "-q", "--depth=1", url, to)
	repo, err := git.Open(context.Background(), clone.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := repo.Boundary(); err != nil || b == "" {
		t.Errorf("a clone cut off has the boundary %q, %v", b, err)
	}
	check(t, moves(t, clone.Dir, from, to), map[string]string{"a": "x"})
}

func TestFilesAreTheFilesAlone(t *testing.T) {
	r := gittest.New(t)
	odd := "a b\tü.go"
	if runtime.GOOS == "windows" {
		odd = "a b ü.go"
	} else if err := os.Symlink("sub/run.sh", filepath.Join(r.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	r.Write(odd, "x")
	r.Write("sub/run.sh", "x")
	if err := os.Chmod(filepath.Join(r.Dir, "sub", "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	commit := r.Commit("start")
	repo, err := git.Open(context.Background(), filepath.Join(r.Dir, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := repo.Files(context.Background(), commit)
	if err != nil || !slices.Equal(files, []string{odd, "sub/run.sh"}) {
		t.Errorf("files = %q, %v", files, err)
	}
	if _, err := repo.Commit(context.Background(), "no-such-branch"); err == nil {
		t.Error("a revision that names nothing was answered")
	}
}

// A hook runs with variables that point git at the hook's repository.
func TestAHooksRepositoryIsNotTheOneRead(t *testing.T) {
	r, other := gittest.New(t), gittest.New(t)
	r.Write("mine", "x")
	commit := r.Commit("start")
	t.Setenv("GIT_DIR", filepath.Join(other.Dir, ".git"))
	repo, err := git.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if files, err := repo.Files(context.Background(), commit); err != nil || !slices.Equal(files, []string{"mine"}) {
		t.Errorf("files = %q, %v", files, err)
	}
}
