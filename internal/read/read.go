// Package read fills the map of a repository at a commit. It puts the
// repository and its files there, asks each reader for its facts, and
// carries facts from one commit to another through git's renames.
package read

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/orchard-suite/caliper/internal/cache"
	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/git"
)

// Reader measures one kind of thing about a repository and never judges it.
// What it answers must follow from the commit, and from what Given says,
// since the answer is cached under those: a reader of anything git does not hold, such as a
// file a test run left in the tree, is not one of these, and its facts join
// the map through Merge.
type Reader struct {
	Name string
	// Version goes up when the reader would answer the same commit another
	// way, so an answer an older one cached is never used.
	Version int
	// Given is what the answer follows from besides the commit, such as where
	// the repository is hosted, and nil when that is nothing. It is part of
	// what the answer is cached under.
	Given func(ctx context.Context, from *Source) (string, error)
	// Past says the answer is of the commits before too. What nobody
	// committed yet is no change, so for a working tree such a reader is asked
	// about HEAD, and its facts are carried over.
	Past bool
	// Read answers the reader's own facts. They may name the repository and
	// its files without adding them.
	Read func(ctx context.Context, from *Source, commit string) (*facts.Map, error)
	// Owns and Draft are for a reader of a language. Owns says a path is a
	// file of its code, whether or not one is there.
	Owns func(path string) bool
	// Draft answers what the reader would say of a file of its own that
	// imports one name, before anyone writes it: the unit the file is in,
	// whether it is a test, and a link to what the name leads to. There is no
	// link when the name leads nowhere.
	Draft func(ctx context.Context, from *Source, commit, file, name string) (*facts.Map, error)
}

// Checkout is a repository to read, with its cache.
type Checkout struct {
	repo  *git.Repo
	cache *cache.Cache
	// head and edits are set where this reads a working tree with edits: the
	// commit it is checked out at, and the made-up one that holds the edits.
	head, edits string
	// guarded says a kept map counts only when an allowed signer signed it.
	guarded bool
}

// Open finds the repository a directory is in. Its cache sits in its git
// directory: every worktree shares it, no commit can hold it, and it goes
// when the clone goes.
func Open(ctx context.Context, dir string) (*Checkout, error) {
	repo, err := git.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	return &Checkout{repo: repo, cache: cache.At(CacheDir(repo))}, nil
}

func (c *Checkout) source() *Source { return &Source{c.repo, c.cache} }

// CacheDir is where a repository's cache is. Deleting it changes no answer.
func CacheDir(repo *git.Repo) string { return filepath.Join(repo.CommonDir(), "caliper", "cache") }

// Commit answers the full id of the commit a revision names.
func (c *Checkout) Commit(ctx context.Context, rev string) (string, error) {
	return c.repo.Commit(ctx, rev)
}

// When answers the time of a commit, which git keeps to the second.
func (c *Checkout) When(ctx context.Context, commit string) (time.Time, error) {
	return c.repo.When(ctx, commit)
}

// Guarded answers the same checkout, for a judge: it refuses a map kept with
// a landing that no allowed signer signed. Else a change could write the
// facts it is judged against.
func (c *Checkout) Guarded() *Checkout {
	own := *c
	own.guarded = true
	return &own
}

// LandsOn answers the commit a change is judged against: the last one it
// shares with the branch it lands on. onto names that branch, and is empty
// for the main one of the remote it was cloned from. A commit that is on the
// branch already has landed, and is judged against the one before it.
func (c *Checkout) LandsOn(ctx context.Context, commit, onto string) (string, error) {
	branch := onto
	if branch == "" {
		for _, ref := range []string{"HEAD", "main", "master"} {
			if _, err := c.repo.Commit(ctx, "refs/remotes/origin/"+ref); err == nil {
				branch = "refs/remotes/origin/" + ref
				break
			}
		}
	}
	if branch == "" {
		return "", errors.New("this clone knows no main branch of origin, so name the branch the change lands on with onto")
	}
	tip, err := c.repo.Commit(ctx, branch)
	if err != nil {
		return "", err
	}
	base, err := c.repo.MergeBase(ctx, tip, commit)
	if err != nil {
		return "", fmt.Errorf("the change shares no commit with %s in this clone; if it is shallow, fetch its history", branch)
	}
	if base != commit {
		return base, nil
	}
	if base, err = c.repo.Commit(ctx, commit+"^"); err != nil {
		return "", fmt.Errorf("this clone holds no commit before %.12s; if it is shallow, fetch its history", commit)
	}
	return base, nil
}

// Working is a repository's working tree, ready to read.
type Working struct {
	*Checkout
	// Commit names it: HEAD when nothing was edited, and a commit only this
	// Checkout can read when something was.
	Commit string
	// Head is the commit it is checked out at.
	Head string
	// Edited says it holds something HEAD does not.
	Edited bool
	// Close must be called when nothing more is read.
	Close func() error
}

// Working reads the working tree as a commit would take it: every edit and
// each new file git does not ignore. The repository is not touched. Where
// there is no working tree, it answers HEAD.
func (c *Checkout) Working(ctx context.Context) (*Working, error) {
	w, err := c.repo.Working(ctx)
	if err != nil {
		return nil, err
	}
	now := *c
	now.repo = w.Repo
	edited := w.Commit != w.Head
	if edited {
		now.head, now.edits = w.Head, w.Commit
	}
	return &Working{&now, w.Commit, w.Head, edited, w.Close}, nil
}

// Shallow says the clone's history is cut off, so its older changes are not
// on any map read from it.
func (c *Checkout) Shallow() (bool, error) {
	boundary, err := c.repo.Boundary()
	return boundary != "", err
}

// At is the map of the commit a revision names, with each reader's facts.
func (c *Checkout) At(ctx context.Context, rev string, readers ...Reader) (*facts.Map, error) {
	commit, err := c.repo.Commit(ctx, rev)
	if err != nil {
		return nil, err
	}
	// No reader knows of another, so they all read at once. What one says that
	// another does not is settled as their maps join, in the order given.
	got, errs := make([]*facts.Map, len(readers)), make([]error, len(readers))
	var reading sync.WaitGroup
	for i, r := range readers {
		reading.Go(func() { got[i], errs[i] = c.ask(ctx, r, commit) })
	}
	m, err := c.files(ctx, commit)
	reading.Wait()
	if err != nil {
		return nil, err
	}
	for i, r := range readers {
		if errs[i] != nil {
			return nil, fmt.Errorf("the %s reader: %w", r.Name, errs[i])
		}
		if err := m.Merge(got[i]); err != nil {
			return nil, fmt.Errorf("the %s reader: %w", r.Name, err)
		}
	}
	if err := m.Check(); err != nil {
		return nil, err
	}
	return m, nil
}

// Draft answers what a file would add to the map of a commit once it imports
// a name, and nothing when no reader knows the file's language.
func (c *Checkout) Draft(ctx context.Context, commit, file, name string) (*facts.Map, error) {
	for _, r := range Code {
		if r.Owns(file) {
			m, err := r.Draft(ctx, c.source(), commit, file, name)
			if err != nil {
				return nil, fmt.Errorf("the %s reader: %w", r.Name, err)
			}
			return m, nil
		}
	}
	return nil, nil
}

// ask answers one reader's own facts of a commit.
func (c *Checkout) ask(ctx context.Context, r Reader, commit string) (*facts.Map, error) {
	if r.Past && c.edits != "" && commit == c.edits {
		m, err := c.ask(ctx, r, c.head)
		if err != nil {
			return nil, err
		}
		carried, err := c.Carry(ctx, m, c.head, commit)
		if err != nil {
			return nil, err
		}
		return carried.Kept, nil
	}
	key := []string{"reader", r.Name, strconv.Itoa(r.Version), commit}
	if r.Given != nil {
		given, err := r.Given(ctx, c.source())
		if err != nil {
			return nil, err
		}
		key = append(key, given)
	}
	return cached(c, key, facts.Decode, (*facts.Map).Encode,
		func() (*facts.Map, error) { return r.Read(ctx, c.source(), commit) })
}

// files is the map every reader adds to: the repository and its files.
func (c *Checkout) files(ctx context.Context, commit string) (*facts.Map, error) {
	paths, err := c.repo.Files(ctx, commit)
	if err != nil {
		return nil, err
	}
	m := facts.New()
	if err := m.AddPart(facts.Part{ID: facts.Repository()}); err != nil {
		return nil, err
	}
	for _, p := range paths {
		if err := m.AddPart(facts.Part{ID: facts.File(p), In: facts.Repository()}); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// Carry answers a map of one commit under the names its files have at
// another, so its facts compare by name with the facts found there. What went
// with a file that is gone is kept apart.
func (c *Checkout) Carry(ctx context.Context, m *facts.Map, from, to string) (*facts.Carried, error) {
	moves, err := c.moves(ctx, from, to)
	if err != nil {
		return nil, err
	}
	return m.Follow(moves.Next)
}

func (c *Checkout) moves(ctx context.Context, from, to string) (git.Moves, error) {
	from, err := c.repo.Commit(ctx, from)
	if err != nil {
		return git.Moves{}, err
	}
	if to, err = c.repo.Commit(ctx, to); err != nil {
		return git.Moves{}, err
	}
	return cached(c, []string{"moves", strconv.Itoa(movesVersion), from, to},
		decodeMoves, encodeMoves,
		func() (git.Moves, error) { return c.repo.Moves(ctx, from, to) })
}

// cached answers from the cache, or works the answer out and keeps it. The
// key must hold everything the answer follows from; where the clone's
// history is cut off is added to it here. An entry that does not read back
// is worked out again. What follows from edits is never kept here: the next
// edit would leave it behind.
func cached[T any](c *Checkout, key []string, decode func([]byte) (T, error), encode func(T) ([]byte, error), work func() (T, error)) (T, error) {
	var none T
	if c.edits != "" && slices.Contains(key, c.edits) {
		return work()
	}
	boundary, err := c.repo.Boundary()
	if err != nil {
		return none, err
	}
	name := cache.Key(append(key, strconv.Itoa(facts.Format), boundary)...)
	if text, held := c.cache.Get(name); held {
		if got, err := decode(text); err == nil {
			return got, nil
		}
	}
	got, err := work()
	if err != nil {
		return none, err
	}
	text, err := encode(got)
	if err != nil {
		return none, err
	}
	c.cache.Put(name, text)
	return got, nil
}

// movesVersion goes up when the same two commits would be followed another
// way.
const movesVersion = 2

// movesText is git.Moves as it is kept, with each path as a part's name: a
// path may hold bytes JSON cannot.
type movesText struct {
	Renamed map[facts.ID]facts.ID `json:"renamed"`
	Gone    []facts.ID            `json:"gone"`
}

func encodeMoves(m git.Moves) ([]byte, error) {
	t := movesText{Renamed: map[facts.ID]facts.ID{}}
	for from, to := range m.Renamed {
		t.Renamed[facts.File(from)] = facts.File(to)
	}
	for path := range m.Gone {
		t.Gone = append(t.Gone, facts.File(path))
	}
	return json.Marshal(t)
}

func decodeMoves(text []byte) (git.Moves, error) {
	var t movesText
	m := git.Moves{Renamed: map[string]string{}, Gone: map[string]bool{}}
	if err := json.Unmarshal(text, &t); err != nil {
		return m, err
	}
	for from, to := range t.Renamed {
		m.Renamed[from.Path()] = to.Path()
	}
	for _, id := range t.Gone {
		m.Gone[id.Path()] = true
	}
	return m, nil
}

// Text answers what a file held at a commit, and false when the commit has
// no such file.
func (c *Checkout) Text(ctx context.Context, commit, path string) ([]byte, bool, error) {
	paths, err := c.repo.Files(ctx, commit)
	if err != nil || !slices.Contains(paths, path) {
		return nil, false, err
	}
	text, err := c.repo.Read(ctx, commit, path)
	return text, err == nil, err
}
