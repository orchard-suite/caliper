package read

import (
	"os"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/gittest"
)

// grown is a made-up repository with a rename, a branch, and two authors. It
// answers its first commits' tip and its last.
func grown(t *testing.T) (r *gittest.Repo, before, after string) {
	r = gittest.New(t)
	r.Write("store/store.src", store)
	r.Write("app/app.src", app)
	r.Commit("start")
	r.Write("store/store.src", store+"// more\n")
	r.Write("app/app.src", app+"// more\n")
	before = r.Commit("both")
	r.Git("checkout", "-q", "-b", "side")
	r.Move("store/store.src", "store/db.src")
	r.Commit("rename")
	r.Git("checkout", "-q", "main")
	r.Write("app/app.src", app)
	r.Git("add", "-A")
	r.Git("-c", "user.email=other@example.com", "commit", "-q", "-m", "app alone")
	r.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
	return r, before, r.Git("rev-parse", "HEAD")
}

func TestTheMapHoldsWhoChangedWhatAndWhatChangedTogether(t *testing.T) {
	r, _, _ := grown(t)
	m := at(t, open(t, r), "HEAD", History)
	db, main := facts.File("store/db.src"), facts.File("app/app.src")
	changes, authors, together, renames := map[facts.ID]int{}, map[facts.ID]map[string]bool{}, 0, 0
	for _, c := range m.Changes() {
		if c.When == 0 {
			t.Errorf("%s has no time", c.Commit)
		}
		if len(c.Files) == 2 {
			together++
		}
		for _, f := range c.Files {
			changes[f.File]++
			if authors[f.File] == nil {
				authors[f.File] = map[string]bool{}
			}
			authors[f.File][c.Author] = true
			if f.From == facts.File("store/store.src") && f.File == db {
				renames++
			}
		}
	}
	if changes[db] != 3 || changes[main] != 3 || len(changes) != 2 {
		t.Errorf("changes = %v, want 3 of each file", changes)
	}
	if len(authors[db]) != 1 || len(authors[main]) != 2 || !authors[main]["other@example.com"] {
		t.Errorf("authors = %v", authors)
	}
	if together != 2 || renames != 1 {
		t.Errorf("the files changed together %d times, want 2; renames %d, want 1", together, renames)
	}
}

func TestReadingTheSameHistoryTwiceGivesTheSameFacts(t *testing.T) {
	r, _, _ := grown(t)
	c := open(t, r)
	first := at(t, c, "HEAD", History)
	same(t, "read from the cache", at(t, c, "HEAD", History), first)
	if err := os.RemoveAll(CacheDir(c.repo)); err != nil {
		t.Fatal(err)
	}
	same(t, "read from git again", at(t, open(t, r), "HEAD", History), first)
}

// An older commit's history, carried to a newer one, says of its commits
// what the newer one's says.
func TestAnOlderHistoryCarriesOver(t *testing.T) {
	r, before, after := grown(t)
	c := open(t, r)
	was, is := carry(t, c, at(t, c, before, History), before, after), at(t, c, after, History)
	if len(was.Changes()) != 2 || len(is.Changes()) != 4 {
		t.Fatalf("%d changes and then %d, want 2 and 4", len(was.Changes()), len(is.Changes()))
	}
	if err := is.Merge(was); err != nil {
		t.Errorf("the two disagree: %v", err)
	}
	if text := text(t, was); strings.Contains(text, "store.src") {
		t.Errorf("a change kept the old name: %s", text)
	}
}
