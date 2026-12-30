package terraform

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Place is one root on a company's list, and its place in the order one
// change runs through them, from 1.
type Place struct {
	Root  string
	Place int
}

// ReadList reads a company's list of its Terraform roots, in order: YAML or
// JSON, each line naming its root by its name in the catalog, as
// "root: github/acme/infra/network". The list may be the whole file or sit
// anywhere in a larger one, also as text. A line that names no root keeps
// its place and orders nothing.
func ReadList(text []byte) ([]Place, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(text, &doc); err != nil {
		return nil, err
	}
	var found [][]Place
	walk(&doc, 0, func(l []Place) { found = append(found, l) })
	if len(found) == 0 {
		return nil, errors.New("it holds no list of roots")
	}
	for _, l := range found[1:] {
		if !slices.Equal(l, found[0]) {
			return nil, errors.New("it holds two lists of roots that differ")
		}
	}
	seen := map[string]bool{}
	for _, p := range found[0] {
		if seen[p.Root] {
			return nil, fmt.Errorf("it names %s twice, and a root has one place", p.Root)
		}
		seen[p.Root] = true
	}
	return found[0], nil
}

// walk hands over each list of roots in a document. Text inside it is read
// one level down, since a file may hold the list as text.
func walk(n *yaml.Node, inText int, found func([]Place)) {
	if n.Kind == yaml.SequenceNode {
		if l := places(n); len(l) > 0 {
			found(l)
			return
		}
	}
	if n.Kind == yaml.ScalarNode && inText == 0 && strings.Contains(n.Value, "root") {
		var doc yaml.Node
		if yaml.Unmarshal([]byte(n.Value), &doc) == nil {
			walk(&doc, inText+1, found)
		}
	}
	for _, c := range n.Content {
		walk(c, inText, found)
	}
}

func places(list *yaml.Node) []Place {
	var out []Place
	for i, line := range list.Content {
		var l struct {
			Root string `yaml:"root"`
		}
		if line.Kind != yaml.MappingNode || line.Decode(&l) != nil {
			return nil
		}
		// A root's name is a path; any other word is some other tool's root.
		if name := strings.ToLower(strings.Trim(strings.TrimSpace(l.Root), "/")); strings.Contains(name, "/") {
			out = append(out, Place{name, i + 1})
		}
	}
	return out
}
