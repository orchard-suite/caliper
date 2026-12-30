package read

import (
	"context"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/git"
)

// History reads who changed what, when, and what was renamed, from git
// alone, for a repository in any language.
var History = Reader{Name: "history", Version: 1, Past: true, Read: func(ctx context.Context, repo *git.Repo, commit string) (*facts.Map, error) {
	commits, err := repo.History(ctx, commit)
	if err != nil {
		return nil, err
	}
	m := facts.New()
	for _, c := range commits {
		change := facts.Change{Commit: c.ID, Author: c.Author, When: c.When}
		for _, t := range c.Touched {
			touch := facts.Touch{File: facts.File(t.Path)}
			if t.From != "" {
				touch.From = facts.File(t.From)
			}
			change.Files = append(change.Files, touch)
		}
		if err := m.AddChange(change); err != nil {
			return nil, err
		}
	}
	return m, nil
}}
