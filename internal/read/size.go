package read

import (
	"context"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/git"
)

// Size reads how many lines each text file holds, in any language. A file
// that is not text gets no measure.
var Size = Reader{Name: "size", Version: 1, Read: func(ctx context.Context, repo *git.Repo, commit string) (*facts.Map, error) {
	lines, err := repo.Lines(ctx, commit)
	if err != nil {
		return nil, err
	}
	m := facts.New()
	for path, n := range lines {
		if err := m.AddMeasure(facts.Measure{Part: facts.File(path), Kind: facts.KindLines, Value: float64(n), Reader: "size"}); err != nil {
			return nil, err
		}
	}
	return m, nil
}}
