package laws

import (
	"errors"
	"fmt"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Scope is code named in the words a law names its parts in, by something
// that is no law.
type Scope struct{ patterns []pattern }

// ParseScope reads the names. None at all is a scope that holds nothing.
func ParseScope(names []string) (*Scope, error) {
	s := &Scope{}
	var errs []error
	for _, name := range names {
		p, err := parsePattern(name)
		if err != nil {
			errs = append(errs, fmt.Errorf("%q %w", name, err))
		}
		s.patterns = append(s.patterns, p)
	}
	return s, errors.Join(errs...)
}

// Holds says a file is in the scope, by its path or by the unit it is in.
func (s *Scope) Holds(file string, unit facts.ID) bool {
	return slices.ContainsFunc(s.patterns, func(p pattern) bool { return p.path(file) || p.unit(unit) })
}

// Doubts are the names the code on a map has no answer for.
func (s *Scope) Doubts(m *facts.Map) (doubts []Doubt) {
	c := codeOf(m)
	for _, p := range s.patterns {
		if why := c.doubt(p, false); why != "" {
			doubts = append(doubts, Doubt{Code: p.text, Why: why})
		}
	}
	return doubts
}
