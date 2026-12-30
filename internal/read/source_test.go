package read

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
)

// A file is parsed when what it holds is new, in a commit or in an edit, and
// what it says never outlives what it held.
func TestOnlyFilesThatChangedAreParsed(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	for path, text := range map[string]string{"a.src": "a", "b.src": "b", "c.src": "c", "same.other": "a"} {
		r.Write(path, text)
	}
	r.Commit("start")
	var parsed atomic.Int32
	read := func(want int32, says ...string) {
		t.Helper()
		parsed.Store(0)
		w, err := open(t, r).Working(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		said, err := parse(t.Context(), w.source(), w.Commit, "a test", 1, func(string) bool { return true },
			func(_ string, text []byte) string { parsed.Add(1); return string(text) })
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for path, one := range said {
			got = append(got, path+"="+one)
		}
		if slices.Sort(got); !slices.Equal(got, says) || parsed.Load() != want {
			t.Errorf("%d files are parsed, want %d; they say %v, want %v", parsed.Load(), want, got, says)
		}
	}
	read(4, "a.src=a", "b.src=b", "c.src=c", "same.other=a")
	read(0, "a.src=a", "b.src=b", "c.src=c", "same.other=a")
	r.Write("b.src", "x")
	read(1, "a.src=a", "b.src=x", "c.src=c", "same.other=a")
	r.Move("a.src", "z.src")
	read(0, "b.src=x", "c.src=c", "same.other=a", "z.src=a")
	r.Write("b.src", "b")
	r.Commit("back")
	read(1, "b.src=b", "c.src=c", "same.other=a", "z.src=a")
}
