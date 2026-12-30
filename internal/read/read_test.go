package read

import (
	"context"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/gittest"
)

const store = `package store

// Open opens the store.
func Open() {}

// TODO close it
func Close() {}
`

const app = `package app

import "store"

func Run() { store.Open() }
`

// scan is a made-up reader for these tests. It reads a file's directory as
// its unit, each func as a symbol, each import as a link, and each TODO as
// a finding. calls counts how often it truly read.
func scan(calls *int) Reader {
	return Reader{Name: "scan", Version: 1, Read: func(ctx context.Context, repo *git.Repo, commit string) (*facts.Map, error) {
		*calls++
		m := facts.New()
		files, err := repo.Files(ctx, commit)
		if err != nil {
			return nil, err
		}
		for _, p := range files {
			text, err := repo.Read(ctx, commit, p)
			if err != nil {
				return nil, err
			}
			file, unit := facts.File(p), facts.Unit("made-up", path.Dir(p))
			lines := strings.Split(string(text), "\n")
			errs := []error{
				m.AddPart(facts.Part{ID: unit, In: facts.Repository()}),
				m.AddPart(facts.Part{ID: file, In: unit}),
				m.AddMeasure(facts.Measure{Part: file, Kind: "funcs", Value: float64(strings.Count(string(text), "func ")), Reader: "scan"}),
			}
			for _, line := range lines {
				if name, found := strings.CutPrefix(line, "func "); found {
					name, _, _ = strings.Cut(name, "(")
					errs = append(errs, m.AddPart(facts.Part{ID: facts.SymbolIn(p, name), In: file}))
				}
				if to, found := strings.CutPrefix(line, "import "); found {
					errs = append(errs, m.AddLink(facts.Link{From: file, To: facts.Unit("made-up", strings.Trim(to, `"`)),
						Kind: facts.Imports, Sources: []facts.Source{{Provenance: facts.Declared, Reader: "scan"}}}))
				}
				if strings.Contains(line, "TODO") {
					errs = append(errs, m.AddFinding(facts.Finding{Part: file, Checker: "scan", Rule: "todo", Count: 1, Reader: "scan"}))
				}
			}
			for _, err := range errs {
				if err != nil {
					return nil, err
				}
			}
		}
		return m, nil
	}}
}

func open(t *testing.T, r *gittest.Repo) *Checkout {
	t.Helper()
	c, err := Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func at(t *testing.T, c *Checkout, rev string, readers ...Reader) *facts.Map {
	t.Helper()
	m, err := c.At(context.Background(), rev, readers...)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func carry(t *testing.T, c *Checkout, m *facts.Map, from, to string) *facts.Map {
	t.Helper()
	got, err := c.Carry(context.Background(), m, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return got.Kept
}

func text(t *testing.T, m *facts.Map) string {
	t.Helper()
	b, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func same(t *testing.T, what string, got, want *facts.Map) {
	t.Helper()
	if g, w := text(t, got), text(t, want); g != w {
		t.Errorf("%s:\n got %s\nwant %s", what, g, w)
	}
}

// brought adds what git cannot give: coverage and owners, which other tools
// leave in the tree.
func brought(t *testing.T, m *facts.Map, file string) {
	t.Helper()
	for _, err := range []error{
		m.AddCoverage(facts.Coverage{Part: facts.File(file), Ran: facts.LinesOf(4), Missed: facts.LinesOf(7), Reader: "coverage"}),
		m.AddOwner(facts.Owner{Part: facts.File(file), Owner: "team-store", Reader: "owners"}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// A file is renamed in a made-up repository, and every fact about it reads
// back the same under the file's new path.
func TestARenamedFileKeepsItsFacts(t *testing.T) {
	r := gittest.New(t)
	r.Write("store/store.src", store)
	r.Write("app/app.src", app)
	before := r.Commit("start")
	r.Move("store/store.src", "store/db.src")
	after := r.Commit("rename")

	calls := 0
	c := open(t, r)
	was, is := at(t, c, before, scan(&calls)), at(t, c, after, scan(&calls))
	brought(t, was, "store/store.src")
	brought(t, is, "store/db.src")
	if text(t, was) == text(t, is) {
		t.Fatal("the rename does not show, so this test proves nothing")
	}
	same(t, "facts carried over the rename", carry(t, c, was, before, after), is)
	same(t, "facts carried back", carry(t, c, is, after, before), was)

	if len(is.Coverage()) != 1 || len(is.Owners()) != 1 || len(is.Findings()) != 1 || len(is.Links()) != 1 || len(is.Measures()) != 2 {
		t.Errorf("the map lacks a kind of fact: %s", text(t, is))
	}
}

// Code that moves down its file keeps every name and every fact.
func TestLinesAddedAboveCodeChangeNoFact(t *testing.T) {
	r := gittest.New(t)
	r.Write("store/store.src", store)
	before := r.Commit("start")
	r.Write("store/store.src", strings.Repeat("// a comment\n", 40)+store)
	after := r.Commit("move the code down")
	calls := 0
	c := open(t, r)
	same(t, "facts after the code moved", at(t, c, after, scan(&calls)), at(t, c, before, scan(&calls)))
	if calls != 2 {
		t.Errorf("the reader read %d commits, want 2", calls)
	}
}

func TestDeletingTheCacheChangesNoAnswer(t *testing.T) {
	r := gittest.New(t)
	r.Write("store/store.src", store)
	r.Write("app/app.src", app)
	before := r.Commit("start")
	r.Move("store/store.src", "store/db.src")
	r.Commit("rename")
	r.Write("store/db.src", app)
	after := r.Commit("rewrite")

	calls := 0
	answer := func() string {
		c := open(t, r)
		m := at(t, c, before, scan(&calls))
		return text(t, m) + text(t, at(t, c, after, scan(&calls))) + text(t, carry(t, c, m, before, after))
	}
	fresh := answer()
	if kept := answer(); kept != fresh {
		t.Errorf("the cache answers otherwise:\n%s\n%s", kept, fresh)
	}
	if calls != 2 {
		t.Fatalf("the reader read %d times, want 2: the cache was not used", calls)
	}
	dir := CacheDir(open(t, r).repo)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 3 {
		t.Fatalf("the cache holds %d entries, %v, want two maps and the moves", len(entries), err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if again := answer(); again != fresh {
		t.Errorf("deleting the cache changed an answer:\n%s\n%s", again, fresh)
	}
	if calls != 4 {
		t.Errorf("the reader read %d times, want 4: the cache was not deleted", calls)
	}
	if status := r.Git("status", "--porcelain"); status != "" {
		t.Errorf("the cache shows in the checkout: %s", status)
	}
}

func TestANewerReaderIsNotAnsweredByAnOlderOnesCache(t *testing.T) {
	r := gittest.New(t)
	r.Write("store/store.src", store)
	r.Commit("start")
	calls := 0
	reader := scan(&calls)
	at(t, open(t, r), "HEAD", reader)
	reader.Version++
	at(t, open(t, r), "HEAD", reader)
	if calls != 2 {
		t.Errorf("the reader read %d times, want 2", calls)
	}
}

func TestAReaderThatNamesAPartNobodyHoldsIsRefused(t *testing.T) {
	r := gittest.New(t)
	r.Write("a", "x")
	r.Commit("start")
	lost := Reader{Name: "lost", Version: 1, Read: func(context.Context, *git.Repo, string) (*facts.Map, error) {
		m := facts.New()
		return m, m.AddMeasure(facts.Measure{Part: facts.File("b"), Kind: "lines", Value: 1, Reader: "lost"})
	}}
	if _, err := open(t, r).At(context.Background(), "HEAD", lost); err == nil || !strings.Contains(err.Error(), "file:b") {
		t.Errorf("err = %v", err)
	}
}

// A path may hold bytes that are not text, and the cache must keep them.
func TestMovesReadBackFromTheCache(t *testing.T) {
	m := git.Moves{Renamed: map[string]string{"a\xff": "b\xfe", "c": "d%"}, Gone: map[string]bool{"e:\xff": true}}
	kept, err := encodeMoves(m)
	if err != nil {
		t.Fatal(err)
	}
	back, err := decodeMoves(kept)
	if err != nil {
		t.Fatal(err)
	}
	if back.Renamed["a\xff"] != "b\xfe" || back.Renamed["c"] != "d%" || len(back.Renamed) != 2 || !back.Gone["e:\xff"] {
		t.Errorf("moves read back as %+q", []any{back.Renamed, back.Gone})
	}
}
