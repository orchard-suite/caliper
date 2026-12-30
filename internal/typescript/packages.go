package typescript

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Toolchain is where a package's name is its path. A third-party package is
// a unit of it too, and belongs to no part.
const Toolchain = "npm"

// pack is one package the repository holds.
type pack struct {
	dir      string // "." for the root
	name     string // what its manifest calls it, and empty for none
	id       facts.ID
	manifest object
	needs    map[string]string // what it depends on, with the version it asks for
	mates    map[string]*pack  // the packages of its workspace, by name
}

// repository is what the files say of the packages and of where a name
// leads.
type repository struct {
	files    map[string]bool
	configs  map[string][]byte
	packs    map[string]*pack // by directory
	named    map[string]*pack // the ones a name anywhere in the repository means
	settings map[string][]settings
}

func newRepository(files []string, configs map[string][]byte) *repository {
	r := &repository{files: make(map[string]bool, len(files)), configs: configs,
		packs: map[string]*pack{}, named: map[string]*pack{}, settings: map[string][]settings{}}
	for _, f := range files {
		r.files[f] = true
	}
	r.addPacks()
	return r
}

// addPacks finds the packages. A package is a directory with a manifest that
// has a name, that a workspace joins, or that no other package holds; any
// other manifest only sets options for the package it is in.
//
// A package at the top, or in a workspace at the top, goes by its own name,
// since that is how others import it. One that sits inside another and that
// its workspace does not join, such as an example or a test's fixture, goes
// by its directory: it often borrows a real package's name.
func (r *repository) addPacks() {
	var dirs []string
	manifests := map[string]object{}
	for file, text := range r.configs {
		if path.Base(file) != "package.json" {
			continue
		}
		if m := parse(text); m != nil {
			dirs = append(dirs, path.Dir(file))
			manifests[path.Dir(file)] = m
		}
	}
	// The ones above come first, and the same order every time.
	slices.SortFunc(dirs, func(a, b string) int { return cmp.Or(cmp.Compare(depth(a), depth(b)), cmp.Compare(a, b)) })
	spaces := map[string][]string{} // the patterns of each workspace, by its directory
	for file, text := range r.configs {
		if dir := path.Dir(file); path.Base(file) == "pnpm-workspace.yaml" {
			spaces[dir] = members(manifests[dir], text)
		}
	}
	for _, dir := range dirs {
		if _, held := spaces[dir]; !held {
			if patterns := members(manifests[dir], nil); patterns != nil {
				spaces[dir] = patterns
			}
		}
	}
	main := map[string]bool{} // the directories whose packages go by name
	mates := map[string]map[string]*pack{}
	for dir := range spaces {
		mates[dir] = map[string]*pack{}
		main[dir] = manifests[dir] == nil && !within(manifests, dir)
	}
	for _, dir := range dirs {
		m := manifests[dir]
		space, member := spaceOf(spaces, dir)
		p := &pack{dir: dir, name: m.text("name"), manifest: m, needs: map[string]string{}, mates: mates[space]}
		for _, key := range []string{"peerDependencies", "optionalDependencies", "devDependencies", "dependencies"} {
			for name, version := range m.object(key) {
				p.needs[name], _ = version.(string)
			}
		}
		main[dir] = r.packOf(dir) == nil || member && main[space]
		if p.name == "" && !main[dir] && !member {
			continue
		}
		p.id = facts.Unit(Toolchain, dir)
		if dir != "." {
			p.id = facts.Unit(Toolchain, "./"+dir)
		}
		if validName(p.name) {
			if p.mates != nil && p.mates[p.name] == nil {
				p.mates[p.name] = p
			}
			if main[dir] && r.named[p.name] == nil {
				p.id = facts.Unit(Toolchain, p.name)
				r.named[p.name] = p
			}
		}
		r.packs[dir] = p
	}
}

// spaceOf answers the directory of the workspace a package is in, and
// whether that is one above it. A package that is a workspace is in its own,
// unless the one above joins it.
func spaceOf(spaces map[string][]string, dir string) (string, bool) {
	for up := dir; up != "."; {
		up = path.Dir(up)
		if patterns, held := spaces[up]; held {
			if joined(patterns, strings.TrimPrefix(dir, up+"/")) {
				return up, true
			}
			break
		}
	}
	return dir, false
}

// within says whether a manifest sits in a directory above.
func within(manifests map[string]object, dir string) bool {
	for dir != "." {
		dir = path.Dir(dir)
		if manifests[dir] != nil {
			return true
		}
	}
	return false
}

// called answers the package of the repository that a name means to another:
// one in its own workspace, itself, or one that goes by that name.
func (r *repository) called(name string, own *pack) *pack {
	if own != nil {
		if mate := own.mates[name]; mate != nil {
			return mate
		}
		if own.name == name {
			return own
		}
	}
	return r.named[name]
}

func depth(dir string) int {
	if dir == "." {
		return 0
	}
	return strings.Count(dir, "/") + 1
}

// packOf answers the package a file or a directory is in, and nil for none.
func (r *repository) packOf(p string) *pack {
	for {
		if held := r.packs[p]; held != nil {
			return held
		}
		if p == "." {
			return nil
		}
		p = path.Dir(p)
	}
}

// split parts the name of what is imported into the package and the path in
// it: "@acme/ui/button" is "@acme/ui" and "button".
func split(name string) (pkg, sub string) {
	pkg, sub, _ = strings.Cut(name, "/")
	if strings.HasPrefix(name, "@") {
		var second string
		second, sub, _ = strings.Cut(sub, "/")
		pkg += "/" + second
	}
	return pkg, sub
}

// validName says whether a package may have the name. An alias a bundler
// knows, such as "@/store" or "~/store", is not one.
func validName(name string) bool {
	word := func(w string) bool {
		if w == "" || w[0] == '.' {
			return false
		}
		return strings.IndexFunc(w, func(c rune) bool {
			return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.')
		}) < 0
	}
	if scoped, found := strings.CutPrefix(name, "@"); found {
		scope, rest, _ := strings.Cut(scoped, "/")
		return word(scope) && word(rest)
	}
	return word(name)
}
