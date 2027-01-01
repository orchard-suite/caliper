// Package checkers is the engine that says which free checkers fit a
// repository, and which have reported. It tells what fits from the names of
// the files on a map. It runs no checker, ships no rule, and judges nothing.
package checkers

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Answer is the checkers of one repository.
type Answer struct {
	// Ran names every checker that has reported, on the list or not, as each
	// names itself.
	Ran []string
	// Fit holds those of the list that fit: the ones of the languages with the
	// most files first, and the wide ones last.
	Fit []Fit
}

// Fit is a checker that fits a repository.
type Fit struct {
	Checker
	// For names the languages and files that made it fit, and nothing when it
	// fits any repository.
	For []string
	// Ran says it has reported.
	Ran bool
}

// Of answers which checkers fit the repository on a map.
func Of(m *facts.Map) Answer {
	var a Answer
	for _, f := range m.Measures() {
		if name, ran := strings.CutPrefix(f.Kind, facts.KindRan); ran && name != facts.Reviewer {
			a.Ran = append(a.Ran, name)
		}
	}
	var files []string
	for _, p := range m.Parts() {
		if p.ID.Grain() == facts.GrainFile && !vendored(p.ID.Path()) {
			files = append(files, p.ID.Path())
		}
	}
	if len(files) == 0 {
		return a
	}
	spoken := map[string]int{}
	for language, patterns := range languages {
		if n := len(named(files, patterns)); n > 0 {
			spoken[language] = n
		}
	}
	size := map[string]int{}
	for _, c := range list {
		f := Fit{Checker: c, Ran: slices.Contains(a.Ran, c.Driver)}
		for _, language := range c.Languages {
			if n := spoken[language]; n > 0 {
				f.For = append(f.For, language)
				size[c.Name] += n
			}
		}
		slices.SortStableFunc(f.For, func(a, b string) int { return cmp.Compare(spoken[b], spoken[a]) })
		found := named(files, c.Files)
		size[c.Name] += len(found)
		names := map[string]bool{}
		for _, file := range found {
			names[path.Base(file)] = true
		}
		f.For = append(f.For, slices.Sorted(maps.Keys(names))...)
		if len(f.For) > 0 || len(c.Languages)+len(c.Files) == 0 {
			a.Fit = append(a.Fit, f)
		}
	}
	weight := func(f Fit) int {
		if f.Wide {
			return -1
		}
		return size[f.Name]
	}
	slices.SortStableFunc(a.Fit, func(a, b Fit) int { return cmp.Compare(weight(b), weight(a)) })
	return a
}

// vendored says a file is somebody else's, or made up for a test, by the
// folders the readers leave alone.
func vendored(file string) bool {
	folders := strings.Split(path.Dir(file), "/")
	return slices.ContainsFunc(folders, func(name string) bool {
		return name == "node_modules" || name == "vendor" || name == "testdata"
	})
}

// Code says a file is code of the repository's own, by its name.
func Code(file string) bool {
	if vendored(file) {
		return false
	}
	for _, patterns := range languages {
		if len(named([]string{file}, patterns)) > 0 {
			return true
		}
	}
	return false
}

// named answers the files one of the patterns names.
func named(files, patterns []string) (found []string) {
	for _, file := range files {
		if slices.ContainsFunc(patterns, func(pattern string) bool {
			name := file
			if !strings.Contains(pattern, "/") {
				name = path.Base(file)
			}
			held, _ := path.Match(pattern, name) // a test holds every pattern to be one
			return held
		}) {
			found = append(found, file)
		}
	}
	return found
}
