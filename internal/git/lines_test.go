package git_test

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/gittest"
)

func TestLinesCountsEveryTextFile(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	long := strings.Repeat("a line longer than git looks at\n", 5000)
	r.Write("ended.txt", "one\ntwo\n")
	r.Write("open.txt", "one\ntwo")
	r.Write("empty.txt", "")
	r.Write("a dir/new\nline.txt", "one\n")
	r.Write("long.txt", long)
	r.Write("picture.bin", "\x89\x00\n\n\n")
	r.Write("last.txt", "same\n")
	r.Write("twin.txt", "same\n")
	commit := r.Commit("start")
	r.Write("ended.txt", "changed in the tree, and not committed")
	repo, err := git.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.Lines(context.Background(), commit)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"ended.txt": 2, "open.txt": 2, "empty.txt": 0, "a dir/new\nline.txt": 1,
		"long.txt": 5000, "last.txt": 1, "twin.txt": 1}
	if !maps.Equal(got, want) {
		t.Errorf("lines = %v, want %v", got, want)
	}
}

func TestContentsReadsOnlyTheFilesWanted(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("b/last.ts", "two\nlines")
	r.Write("a.ts", "")
	r.Write("not.md", "left out")
	commit := r.Commit("start")
	r.Write("a.ts", "changed in the tree, and not committed")
	repo, err := git.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	read := func(want func(string) bool) error {
		return repo.Contents(context.Background(), commit, want, func(path string, text []byte) error {
			got[path] = string(text)
			return nil
		})
	}
	if err := read(func(string) bool { return false }); err != nil || len(got) > 0 {
		t.Errorf("wanting nothing read %v, %v", got, err)
	}
	if err := read(func(path string) bool { return strings.HasSuffix(path, ".ts") }); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"a.ts": "", "b/last.ts": "two\nlines"}; !maps.Equal(got, want) {
		t.Errorf("contents = %v, want %v", got, want)
	}
}
