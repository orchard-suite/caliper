package read

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/typescript"
)

// TypeScript reads the packages of a TypeScript or JavaScript repository,
// the files in each, what each file imports, and which files are tests. It reads the text alone:
// nothing is installed, built, or type checked.
var TypeScript = Reader{Name: typescript.Name, Version: 1, Owns: typescript.Source,
	Read: func(ctx context.Context, repo *git.Repo, commit string) (*facts.Map, error) {
		reading, files, err := typeScriptText(ctx, repo, commit, func(path string) bool {
			return typescript.Source(path) || typescript.Config(path)
		})
		if err != nil {
			return nil, err
		}
		return reading.Map(files)
	},
	Draft: func(ctx context.Context, repo *git.Repo, commit, file, name string) (*facts.Map, error) {
		reading, files, err := typeScriptText(ctx, repo, commit, typescript.Config)
		if err != nil {
			return nil, err
		}
		// A name in JSON quotes is a string of the language too.
		quoted, err := json.Marshal(name)
		if err != nil {
			return nil, err
		}
		reading.Add(file, slices.Concat([]byte("import "), quoted, []byte(";\n")))
		return reading.Map(append(files, file))
	}}

// typeScriptText takes in the files wanted, and answers the paths of all.
func typeScriptText(ctx context.Context, repo *git.Repo, commit string, want func(string) bool) (*typescript.Reading, []string, error) {
	reading := typescript.NewReading()
	err := repo.Contents(ctx, commit, want, func(path string, text []byte) error {
		reading.Add(path, text)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	files, err := repo.Files(ctx, commit)
	return reading, slices.Clone(files), err
}
