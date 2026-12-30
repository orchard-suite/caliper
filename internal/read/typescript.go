package read

import (
	"context"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/typescript"
)

// TypeScript reads the packages of a TypeScript or JavaScript repository,
// the files in each, what each file imports, and which files are tests. It reads the text alone:
// nothing is installed, built, or type checked.
var TypeScript = Reader{Name: typescript.Name, Version: 1, Read: func(ctx context.Context, repo *git.Repo, commit string) (*facts.Map, error) {
	reading := typescript.NewReading()
	want := func(path string) bool { return typescript.Source(path) || typescript.Config(path) }
	err := repo.Contents(ctx, commit, want, func(path string, text []byte) error {
		reading.Add(path, text)
		return nil
	})
	if err != nil {
		return nil, err
	}
	files, err := repo.Files(ctx, commit)
	if err != nil {
		return nil, err
	}
	return reading.Map(files)
}}
