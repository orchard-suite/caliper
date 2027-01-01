// Package facts is Caliper's map: what is known about one repository, as
// parts, links between them, and what was measured or found on each. Every
// fact has a name that lasts when the code moves, so the facts of two
// commits compare one by one. No name holds a line number.
package facts

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Grain is the size of a part. Each part belongs to one of a coarser grain.
type Grain string

// The four grains, coarsest first.
const (
	GrainRepository Grain = "repository"
	GrainUnit       Grain = "unit"
	GrainFile       Grain = "file"
	GrainSymbol     Grain = "symbol"
)

// rank orders the grains, coarsest first; an unknown grain is 0.
func (g Grain) rank() int {
	switch g {
	case GrainRepository:
		return 1
	case GrainUnit:
		return 2
	case GrainFile:
		return 3
	case GrainSymbol:
		return 4
	}
	return 0
}

// ID names a part. The zero ID names nothing.
type ID struct {
	grain Grain
	scope string // a unit's toolchain, or the file a symbol's name is local to
	name  string
}

// Repository names the repository a map is of. A map holds one, so its name
// is the same in every clone and at every commit.
func Repository() ID { return ID{grain: GrainRepository} }

// Unit names a package, a module, or a Terraform root by its path in its
// toolchain: Unit("go", "example.com/acme/store").
func Unit(toolchain, unitPath string) ID {
	return ID{grain: GrainUnit, scope: toolchain, name: unitPath}
}

// File names a file by its path from the repository's root, with slashes.
func File(filePath string) ID { return ID{grain: GrainFile, name: filePath} }

// Symbol names a symbol by the name an index gives it, which holds wherever
// the symbol is kept.
func Symbol(name string) ID { return ID{grain: GrainSymbol, name: name} }

// SymbolIn names a symbol whose name is unique only within its file. The
// name follows the file when the file is renamed.
func SymbolIn(filePath, name string) ID {
	return ID{grain: GrainSymbol, scope: filePath, name: name}
}

// Grain answers the part's size.
func (id ID) Grain() Grain { return id.grain }

// The toolchains a Terraform unit of the repository is named in.
const (
	// TerraformRoot holds the folders applied on their own, each by the name
	// the catalog gives it, such as "github/acme/infra/network". Where nothing
	// gives a name, a root has its folder's.
	TerraformRoot = "terraform-root"
	// TerraformModule holds the folders others call, by path here and by
	// address elsewhere.
	TerraformModule = "terraform"
)

// Path answers a file's path, a unit's path in its toolchain, or a symbol's
// name.
func (id ID) Path() string { return id.name }

// Label is the path or the name as text to print: it is always one line.
func (id ID) Label() string { return escape(id.name, "") }

// Toolchain answers the toolchain a unit's path is in, and nothing for any
// other part.
func (id ID) Toolchain() string {
	if id.grain == GrainUnit {
		return id.scope
	}
	return ""
}

// wide are the toolchains whose unit holds many directories. A package of
// npm is what gets published, and it may be a whole system.
var wide = map[string]bool{"npm": true}

// Wide says the part is a unit that holds many directories, so being in it
// together says little of two files. A language with such a unit imports
// files by name, so its reader knows each link between them.
func (id ID) Wide() bool { return id.grain == GrainUnit && wide[id.scope] }

// IsZero says the ID names nothing.
func (id ID) IsZero() bool { return id == ID{} }

func (id ID) check() error {
	bad := func(why string) error { return fmt.Errorf("facts: %s %q %s", id.grain, id.name, why) }
	switch id.grain {
	case GrainRepository:
		return nil
	case GrainUnit:
		if id.scope == "" {
			return bad("names no toolchain")
		}
	case GrainFile:
		if !cleanPath(id.name) {
			return bad("is not a path from the repository's root")
		}
	case GrainSymbol:
		if id.scope != "" && !cleanPath(id.scope) {
			return bad("is in a file that is not a path from the repository's root")
		}
	default:
		return fmt.Errorf("facts: a part has no grain")
	}
	if id.name == "" {
		return bad("has an empty name")
	}
	return nil
}

func cleanPath(p string) bool {
	return p != "" && p != "." && p == path.Clean(p) && p[0] != '/' && p != ".." && !strings.HasPrefix(p, "../")
}

// follow answers the part's name after files were renamed, and false when
// the file it is named by is gone.
func (id ID) follow(next func(string) (string, bool)) (ID, bool) {
	ok := true
	switch {
	case id.grain == GrainFile:
		id.name, ok = next(id.name)
	case id.grain == GrainSymbol && id.scope != "":
		id.scope, ok = next(id.scope)
	}
	return id, ok
}

// String is the ID as text: "repository", "unit:go:example.com/acme/store",
// "file:store/store.go", "symbol:store/store.go:Open", or "symbol::<name>"
// for a name that holds everywhere. ParseID reads it back exactly.
func (id ID) String() string {
	switch id.grain {
	case GrainRepository:
		return string(id.grain)
	case GrainFile:
		return string(id.grain) + ":" + escape(id.name, "")
	case GrainUnit, GrainSymbol:
		return string(id.grain) + ":" + escape(id.scope, ":") + ":" + escape(id.name, "")
	}
	return ""
}

// ParseID reads what String wrote.
func ParseID(text string) (ID, error) {
	grain, rest, _ := strings.Cut(text, ":")
	id := ID{grain: Grain(grain)}
	if id.grain == GrainUnit || id.grain == GrainSymbol {
		scope, name, found := strings.Cut(rest, ":")
		if !found {
			return ID{}, fmt.Errorf("facts: %q is not a part's name", text)
		}
		id.scope, rest = unescape(scope), name
	}
	id.name = unescape(rest)
	if err := id.check(); err != nil {
		return ID{}, err
	}
	if id.String() != text {
		return ID{}, fmt.Errorf("facts: %q is not a part's name", text)
	}
	return id, nil
}

// MarshalText writes the ID as String does.
func (id ID) MarshalText() ([]byte, error) { return []byte(id.String()), nil }

// UnmarshalText reads an ID; empty text is the zero ID.
func (id *ID) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*id = ID{}
		return nil
	}
	got, err := ParseID(string(text))
	*id = got
	return err
}

// escape writes a percent sign, a control character, a byte that is not
// UTF-8, and each character of also as %XX. Git allows any byte in a path
// but NUL and slash, and two paths must never share a name.
func escape(s, also string) string {
	if plain(s, also) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == '%' || r < ' ' || r == 0x7f || (r == utf8.RuneError && n == 1) || strings.ContainsRune(also, r) {
			fmt.Fprintf(&b, "%%%02X", s[i])
			i++
			continue
		}
		b.WriteString(s[i : i+n])
		i += n
	}
	return b.String()
}

// plain says escape would leave a text as it is, as it does nearly every one.
func plain(s, also string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c == '%' || c < ' ' || c >= 0x7f || strings.IndexByte(also, c) >= 0 {
			return false
		}
	}
	return true
}

// unescape reads what escape wrote. Text escape never writes is kept as it
// is; ParseID refuses it, since it does not write back the same.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+3 <= len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
