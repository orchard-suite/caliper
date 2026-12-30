package git

import (
	"context"
	"strings"
)

// Message is what a commit says of itself.
type Message struct {
	Commit string
	Text   string
}

// Messages are the commits that lead to a tip and not to start, oldest
// first, whose messages hold a text. start is empty for all of history.
func (r *Repo) Messages(ctx context.Context, tip, start, holds string) ([]Message, error) {
	args := []string{"rev-list", "--topo-order", "--reverse", "--no-commit-header", "--encoding=UTF-8",
		"--format=%H%x00%B%x00", "--fixed-strings", "--grep=" + holds, tip}
	if start != "" {
		args = append(args, "^"+start)
	}
	out, err := r.git(ctx, nil, args...)
	if err != nil {
		return nil, err
	}
	var all []Message
	for rest := string(out); ; {
		id, after, found := strings.Cut(rest, "\x00")
		if !found {
			return all, nil
		}
		text, next, _ := strings.Cut(after, "\x00")
		all = append(all, Message{strings.TrimSpace(id), text})
		rest = next
	}
}

// Differ are the paths that do not hold the same at two commits, in order. A
// file that moved gives both of its paths, and one that is gone gives the one
// it had.
func (r *Repo) Differ(ctx context.Context, from, to string) ([]string, error) {
	out, err := r.git(ctx, nil, "diff-tree", "-r", "-z", "--name-only", "--no-renames", "--no-relative", "--no-ext-diff", from, to)
	return fields(out), err
}
