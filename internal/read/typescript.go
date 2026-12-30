package read

import (
	"context"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/typescript"
)

// TypeScript reads the packages of a TypeScript or JavaScript repository,
// the files in each, what each file imports, and which files are tests. It reads the text alone:
// nothing is installed, built, or type checked.
var TypeScript = Reader{Name: typescript.Name, Version: 1, Owns: typescript.Source,
	Read: func(ctx context.Context, from *Source, commit string) (*facts.Map, error) {
		reading, files, err := typeScriptConfig(ctx, from, commit)
		if err != nil {
			return nil, err
		}
		found, err := parse(ctx, from, commit, typescript.Name, 1, typescript.Source, typescript.Imports)
		if err != nil {
			return nil, err
		}
		for file, names := range found {
			reading.Found(file, names)
		}
		return reading.Map(files)
	},
	Draft: func(ctx context.Context, from *Source, commit, file, name string) (*facts.Map, error) {
		reading, files, err := typeScriptConfig(ctx, from, commit)
		if err != nil {
			return nil, err
		}
		reading.Found(file, []string{name})
		return reading.Map(append(files, file))
	}}

// typeScriptConfig takes in the files that say where a name leads, and
// answers the paths of all.
func typeScriptConfig(ctx context.Context, from *Source, commit string) (*typescript.Reading, []string, error) {
	reading := typescript.NewReading()
	err := from.Contents(ctx, commit, typescript.Config, func(path string, text []byte) error {
		reading.Config(path, text)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	files, err := from.Files(ctx, commit)
	return reading, slices.Clone(files), err
}
