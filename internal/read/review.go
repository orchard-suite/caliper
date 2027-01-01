package read

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/orchard-suite/caliper/internal/facts"
)

// reviewFile is where the last review made in a clone is kept, in SARIF. It
// sits in the git directory, so every worktree shares it and no commit can hold
// it. It is beside the cache and not in it: nothing can work it out again.
func (c *Checkout) reviewFile() string {
	return filepath.Join(c.repo.CommonDir(), "caliper", "review.sarif")
}

// Review answers what the last review made in this clone left, and nothing
// when none was made.
func (c *Checkout) Review() ([]byte, error) {
	text, err := os.ReadFile(c.reviewFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return text, err
}

// KeepReview puts a review in the place of the last one. A reader sees the
// whole of one of them.
func (c *Checkout) KeepReview(text []byte) error {
	return WriteWhole(c.reviewFile(), text)
}

// WriteWhole writes a file in one act, and the directory it is in.
func WriteWhole(file string, text []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	part, err := os.CreateTemp(dir, filepath.Base(file)+".")
	if err != nil {
		return err
	}
	_, err = part.Write(text)
	err = errors.Join(err, part.Close())
	if err == nil {
		err = os.Rename(part.Name(), file)
	}
	if err != nil {
		return errors.Join(err, os.Remove(part.Name()))
	}
	return nil
}

// LastKept answers what was kept of a commit's checkers with the last landing
// at or before it.
func (c *Checkout) LastKept(ctx context.Context, commit string) (*facts.Map, error) {
	return c.landed(ctx, commit)
}

// Next answers where each file of one commit is at another, and false for one
// that is gone.
func (c *Checkout) Next(ctx context.Context, from, to string) (func(path string) (string, bool), error) {
	moves, err := c.moves(ctx, from, to)
	return moves.Next, err
}

// Within answers a path as the repository names it. A tool may write a whole
// one, which starts at the top of this worktree.
func (c *Checkout) Within(ctx context.Context) (func(path string) string, error) {
	top, _, err := c.repo.Top(ctx)
	return func(path string) string {
		if at, held := within([]string{top}, path); whole(filepath.ToSlash(path)) && held {
			return at
		}
		return filepath.ToSlash(filepath.Clean(path))
	}, err
}
