package laws

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
)

// pattern is one line of what a part is made of. One that starts with "./"
// is a file or a directory of the repository, by its path from the root. Any
// other is a package, by its name in its toolchain, whether the repository
// holds it or only uses it.
type pattern struct {
	text string
	// here says it is a path.
	here bool
	// toolchain narrows a package to one toolchain, and is empty for any.
	toolchain string
	// name is the path or the package, and empty for every package.
	name string
	// under takes in everything below the name too.
	under bool
}

// everything is the ending that takes in what is below a name.
const everything = "/..."

func parsePattern(text string) (pattern, error) {
	p := pattern{text: text}
	rest := text
	if unit, found := strings.CutPrefix(text, string(facts.GrainUnit)+":"); found {
		var named bool
		if p.toolchain, rest, named = strings.Cut(unit, ":"); !named || p.toolchain == "" {
			return p, errors.New("names no toolchain: write unit:<toolchain>:<package>")
		}
		if rest == "..." {
			p.under = true
			return p, nil
		}
	} else if text == "." || strings.HasPrefix(text, "./") {
		p.here = true
	}
	rest, p.under = strings.CutSuffix(rest, everything)
	p.name = rest
	switch {
	case strings.TrimSpace(rest) != rest || rest == "" || rest == "...":
		return p, errors.New("names no code: write ./... for the whole repository")
	case strings.Contains(rest, "*"):
		return p, fmt.Errorf("has a star: end it with %s to take in what is below it", everything)
	case !p.here && (rest[0] == '/' || rest == ".." || strings.HasPrefix(rest, "../")):
		return p, errors.New("is no path from the repository's root: start it with ./")
	case p.here:
		p.name = path.Clean(rest)
		if p.name == ".." || strings.HasPrefix(p.name, "../") {
			return p, errors.New("is outside the repository")
		}
		if clean := "./" + p.name; p.name != "." && rest != clean {
			return p, fmt.Errorf("is not written plainly: write %s", clean)
		}
	}
	return p, nil
}

// path says a file's path is one the pattern names. A directory with no
// ending is the files right in it, as a package is.
func (p pattern) path(file string) bool {
	return p.here && (file == p.name || path.Dir(file) == p.name || p.under && below(file, p.name))
}

// unit says a unit is one the pattern names.
func (p pattern) unit(id facts.ID) bool {
	if p.here || id.Grain() != facts.GrainUnit || id.Toolchain() == history.Directory || p.toolchain != "" && p.toolchain != id.Toolchain() {
		return false
	}
	return id.Path() == p.name || p.under && (p.name == "" || below(id.Path(), p.name))
}

func below(name, dir string) bool { return dir == "." || strings.HasPrefix(name, dir+"/") }
