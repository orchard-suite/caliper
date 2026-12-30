package git

import (
	"context"
	"fmt"
	"strings"
)

// Note is what a git note says of one commit.
type Note struct {
	Commit string
	Text   []byte
}

// NearestNote is the note under a notes ref on a commit, or on the last of
// its ancestors that has one, and nil when none does.
func (r *Repo) NearestNote(ctx context.Context, ref, commit string) (*Note, error) {
	// A ref nobody fetched is no failure: nothing was kept here.
	held, err := r.git(ctx, nil, "for-each-ref", "--format=%(refname)", ref)
	if err != nil || strings.TrimSpace(string(held)) != ref {
		return nil, err
	}
	list, err := r.git(ctx, nil, "notes", "--ref="+ref, "list")
	if err != nil {
		return nil, err
	}
	notes := map[string]string{}
	for line := range strings.Lines(string(list)) {
		blob, on, found := strings.Cut(strings.TrimSpace(line), " ")
		if !found {
			return nil, fmt.Errorf("git: notes list wrote %q", line)
		}
		notes[on] = blob
	}
	history, err := r.git(ctx, nil, "rev-list", "--topo-order", commit)
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(string(history)) {
		on := strings.TrimSpace(line)
		if blob := notes[on]; blob != "" {
			text, err := r.git(ctx, nil, "cat-file", "blob", blob)
			return &Note{on, text}, err
		}
	}
	return nil, nil
}

// Tree is the id of everything a commit holds.
func (r *Repo) Tree(ctx context.Context, commit string) (string, error) {
	out, err := r.git(ctx, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", commit+"^{tree}")
	return strings.TrimSpace(string(out)), err
}

// MergeBase is the last commit two others share.
func (r *Repo) MergeBase(ctx context.Context, a, b string) (string, error) {
	out, err := r.git(ctx, nil, "merge-base", a, b)
	return strings.TrimSpace(string(out)), err
}
