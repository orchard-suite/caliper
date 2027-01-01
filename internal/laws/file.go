// Package laws is the engine that answers which of a repository's own
// structure laws its code breaks. A law is data the repository keeps: the
// parts it names, what it says, the decision, escape, or correction it comes
// from, and how to fix a break. The engine works on a map and the text of
// the law file alone, runs no git, and prints nothing.
package laws

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Path is where a repository keeps its laws. The folder is the one only the
// repository's owners change, and other tools' laws may sit beside this file.
const Path = "laws/caliper.yaml"

// Rule is what a law holds its parts to.
type Rule string

// The rules, each as the law file spells it.
const (
	// UsesOnly parts use themselves, what the rule names, and nothing else.
	UsesOnly Rule = "uses-only"
	// NeverUses parts use nothing the rule names.
	NeverUses Rule = "never-uses"
	// UsedOnlyBy parts are used by themselves and what the rule names.
	UsedOnlyBy Rule = "used-only-by"
	// Layers are parts in order, the top first. None uses one above it.
	Layers Rule = "layers"
	// NoCycles says no module of the parts uses itself through others of them.
	NoCycles Rule = "no-cycles"
	// NothingNew says the checkers it names find nothing they did not find
	// before. It is the one rule about what was found, and not about links.
	NothingNew Rule = "nothing-new-from"
)

// Origin is what a law comes from.
type Origin string

// The three things a law may come from.
const (
	Decision   Origin = "decision"
	Escape     Origin = "escape"
	Correction Origin = "correction"
)

// Law is one structure law.
type Law struct {
	Name string
	// Says is what the law means, in one sentence.
	Says string
	// Origin and Source are where it comes from, such as a decision and the
	// name of its record.
	Origin Origin
	Source string
	// Owner is who rules when a law and a task disagree.
	Owner string
	// Fix is how to end a break.
	Fix  string
	Rule Rule
	// Parts names what the law is about, and Others what the rule says of it.
	// Layers and NoCycles have no Others, and NothingNew has neither.
	Parts, Others []string
	// Order names the parts of each layer, the top first, for Layers alone.
	Order [][]string
	// Checkers are the linters and scanners NothingNew holds, each by the name
	// it gives itself in the findings file it writes.
	Checkers []string
	// Ceiling is the most breaks the law may have, and nil when it names none.
	Ceiling *int
}

// File is a repository's laws, in the order it keeps them.
type File struct {
	Laws  []Law
	parts map[string][]pattern
}

// lineLimit is the most characters one line of a law holds, so a break and
// its fix always fit in an answer.
const lineLimit = 300

// names is one name, or a list of them.
type names []string

func (n *names) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*n = names{node.Value}
		return nil
	}
	return node.Decode((*[]string)(n))
}

// anOwner is who rules on the laws of a file that does not say.
const anOwner = "the repository's owner"

// fileText is the law file as it is written.
type fileText struct {
	Owner string           `yaml:"owner"`
	Parts map[string]names `yaml:"parts"`
	Laws  []lawText        `yaml:"laws"`
}

type lawText struct {
	Name string `yaml:"name"`
	Says string `yaml:"says"`
	From struct {
		Decision   string `yaml:"decision"`
		Escape     string `yaml:"escape"`
		Correction string `yaml:"correction"`
	} `yaml:"from"`
	Fix        string  `yaml:"fix"`
	Part       names   `yaml:"part"`
	UsesOnly   names   `yaml:"uses-only"`
	NeverUses  names   `yaml:"never-uses"`
	UsedOnlyBy names   `yaml:"used-only-by"`
	Layers     []names `yaml:"layers"`
	NoCycles   names   `yaml:"no-cycles"`
	NothingNew names   `yaml:"nothing-new-from"`
	Ceiling    *int    `yaml:"ceiling"`
}

// unknown is how the YAML library says a key is not one it was told of. It
// names a type of this package, which means nothing to who wrote the file.
var unknown = regexp.MustCompile(`field (\S+) not found in type \S+`)

// Parse reads a law file. It refuses the whole file when one law is wrong,
// and says everything that is wrong at once: a law that is passed over
// guards nothing, and nobody would know.
func Parse(text []byte) (*File, error) {
	from := yaml.NewDecoder(bytes.NewReader(text))
	from.KnownFields(true)
	var read fileText
	if err := from.Decode(&read); err != nil && !errors.Is(err, io.EOF) {
		return nil, errors.New(unknown.ReplaceAllString(err.Error(), "$1 is no key here"))
	}
	if err := from.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, errors.New("it holds more than one YAML document")
	}
	if len(read.Laws) == 0 {
		return nil, errors.New("it holds no law")
	}
	f := &File{parts: map[string][]pattern{}}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(read.Parts)) {
		if err := f.addPart(name, read.Parts[name]); err != nil {
			errs = append(errs, fmt.Errorf("the part %q %w", name, err))
		}
	}
	owner := cmp.Or(strings.TrimSpace(read.Owner), anOwner)
	if err := oneLine(owner); err != nil {
		errs = append(errs, fmt.Errorf("the file has %w in owner", err))
	}
	seen := map[string]bool{}
	for i, l := range read.Laws {
		called := fmt.Sprintf("the law %q", l.Name)
		if l.Name == "" {
			called = fmt.Sprintf("law %d", i+1)
		}
		law, wrong := l.law(read.Parts)
		if l.Name != "" && seen[l.Name] {
			wrong = append(wrong, errors.New("has the name of another law"))
		}
		seen[l.Name] = true
		for _, err := range wrong {
			errs = append(errs, fmt.Errorf("%s %w", called, err))
		}
		law.Owner = owner
		f.Laws = append(f.Laws, law)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return f, nil
}

// word is what a part or a law may be called.
var word = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var errWord = errors.New("needs a name of small letters and digits, with a dash between words")

func (f *File) addPart(name string, texts names) error {
	if !word.MatchString(name) {
		return errWord
	}
	if len(texts) == 0 {
		return errors.New("names no code")
	}
	for _, text := range texts {
		p, err := parsePattern(text)
		if err != nil {
			return fmt.Errorf("names %q, which %w", text, err)
		}
		f.parts[name] = append(f.parts[name], p)
	}
	return nil
}

// oneLine says why a text is no line of an answer.
func oneLine(text string) error {
	switch {
	case strings.ContainsFunc(strings.TrimSpace(text), func(r rune) bool { return r < ' ' || r == 0x7f }):
		return errors.New("more than one line")
	case utf8.RuneCountInString(text) > lineLimit:
		return fmt.Errorf("more than %d characters", lineLimit)
	}
	return nil
}

// law checks what is written and answers it as a law, with all that is wrong.
func (l lawText) law(parts map[string]names) (Law, []error) {
	law := Law{Name: l.Name, Says: l.Says, Fix: l.Fix, Ceiling: l.Ceiling}
	var wrong []error
	bad := func(format string, args ...any) { wrong = append(wrong, fmt.Errorf(format, args...)) }
	if !word.MatchString(l.Name) {
		wrong = append(wrong, errWord)
	}
	line := func(key, text, missing string) {
		if strings.TrimSpace(text) == "" {
			bad("%s", missing)
		} else if err := oneLine(text); err != nil {
			bad("has %w in %s", err, key)
		}
	}
	if l.Ceiling != nil && *l.Ceiling < 0 {
		bad("has a ceiling under 0")
	}
	line("says", l.Says, "does not say what it means: give says, in one sentence")
	line("fix", l.Fix, "does not say how to fix a break: give fix")

	for _, from := range []struct {
		origin Origin
		source string
	}{{Decision, l.From.Decision}, {Escape, l.From.Escape}, {Correction, l.From.Correction}} {
		switch {
		case strings.TrimSpace(from.source) == "":
		case law.Origin != "":
			bad("names two sources: keep the %s or the %s", law.Origin, from.origin)
		default:
			law.Origin, law.Source = from.origin, strings.TrimSpace(from.source)
		}
	}
	line("from", law.Source, "has no source: give from, with the decision, the escape, or the correction it comes from")
	law.Says, law.Fix = strings.TrimSpace(l.Says), strings.TrimSpace(l.Fix)

	var rules []string
	rule := func(r Rule, given bool, parts, others names) {
		if given {
			rules = append(rules, string(r))
			law.Rule, law.Parts, law.Others = r, parts, others
		}
	}
	rule(UsesOnly, len(l.UsesOnly) > 0, l.Part, l.UsesOnly)
	rule(NeverUses, len(l.NeverUses) > 0, l.Part, l.NeverUses)
	rule(UsedOnlyBy, len(l.UsedOnlyBy) > 0, l.Part, l.UsedOnlyBy)
	rule(NoCycles, len(l.NoCycles) > 0, l.NoCycles, nil)
	rule(Layers, len(l.Layers) > 0, nil, nil)
	rule(NothingNew, len(l.NothingNew) > 0, nil, nil)
	if law.Rule == Layers {
		for _, layer := range l.Layers {
			if len(layer) == 0 {
				bad("has a layer that names no part")
			}
			law.Order = append(law.Order, layer)
			law.Parts = append(law.Parts, layer...)
		}
		if len(l.Layers) == 1 {
			bad("has one layer, and an order takes two")
		}
	}
	if law.Rule == NothingNew {
		law.Checkers = l.NothingNew
		for _, err := range checkersWrong(law.Checkers) {
			bad("%w", err)
		}
	}
	needsPart := law.Rule == UsesOnly || law.Rule == NeverUses || law.Rule == UsedOnlyBy
	switch {
	case len(rules) == 0:
		bad("holds its parts to nothing: give %s, %s, %s, %s, %s, or %s", UsesOnly, NeverUses, UsedOnlyBy, Layers, NoCycles, NothingNew)
	case len(rules) > 1:
		bad("has %s, and a law holds one rule", strings.Join(rules, " and "))
	case needsPart && len(l.Part) == 0:
		bad("does not say which part it is about: give part")
	case law.Rule == NothingNew && len(l.Part) > 0:
		bad("gives part, and %s holds the whole repository", law.Rule)
	case !needsPart && len(l.Part) > 0:
		bad("gives part, and %s names its parts itself", law.Rule)
	}
	named := map[string]bool{}
	for _, name := range slices.Concat(law.Parts, law.Others) {
		if _, held := parts[name]; !held && !named[name] {
			bad("names %q, which is not under parts", name)
		}
		if named[name] {
			bad("names %q twice", name)
		}
		named[name] = true
	}
	return law, wrong
}

// checkersWrong says why some names are not checkers a law may hold.
func checkersWrong(checkers []string) (wrong []error) {
	seen := map[string]bool{}
	for _, name := range checkers {
		switch err := oneLine(name); {
		case strings.TrimSpace(name) == "":
			wrong = append(wrong, errors.New("names a checker with no name"))
		case err != nil:
			wrong = append(wrong, fmt.Errorf("has %w in the name of a checker", err))
		case ours(name):
			// The AI reviewer's findings go by such a name, and no model's review
			// gates a change. The gate's own findings would hold themselves.
			wrong = append(wrong, fmt.Errorf("names %q, and no law may hold what Caliper itself or its reviewer finds", name))
		case seen[name]:
			wrong = append(wrong, fmt.Errorf("names %q twice", name))
		}
		seen[name] = true
	}
	return wrong
}

// ours says a checker is Caliper, or one of its own: its first word is caliper.
func ours(checker string) bool {
	words := strings.FieldsFunc(checker, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return len(words) > 0 && strings.EqualFold(words[0], "caliper")
}

// Checkers are the ones some law holds, in the order of their names. A file
// that is nil has none.
func (f *File) Checkers() []string {
	if f == nil {
		return nil
	}
	var out []string
	for _, l := range f.Laws {
		out = append(out, l.Checkers...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Structure answers the laws about links alone, for who asks what an import
// does: no import makes a checker find anything.
func (f *File) Structure() *File {
	if f == nil {
		return nil
	}
	return &File{slices.DeleteFunc(slices.Clone(f.Laws), func(l Law) bool { return l.Rule == NothingNew }), f.parts}
}
