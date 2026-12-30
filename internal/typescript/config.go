package typescript

import (
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// object is a JSON object whose shape nobody promised: a repository may hold
// a config that is wrong, or a template of one, and it is read for what it
// does say.
type object map[string]any

func (o object) text(key string) string { t, _ := o[key].(string); return t }

func (o object) object(key string) object { in, _ := o[key].(map[string]any); return in }

// texts answers a list of strings, or one string as a list of it.
func texts(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, one := range v {
			if t, ok := one.(string); ok {
				out = append(out, t)
			}
		}
		return out
	}
	return nil
}

// parse reads JSON, with the comments and the last commas a tsconfig may
// have. Text that is no object answers nil.
func parse(text []byte) object {
	var o object
	if json.Unmarshal(text, &o) == nil {
		return o
	}
	if json.Unmarshal(plain(text), &o) != nil {
		return nil
	}
	return o
}

// plain blanks what JSON does not allow: comments, a comma before a closing
// bracket, and a byte order mark.
func plain(text []byte) []byte {
	out := slices.Clone(text)
	blank := func(from, to int) {
		for i := from; i < to; i++ {
			out[i] = ' '
		}
	}
	if strings.HasPrefix(string(text), "\ufeff") {
		blank(0, 3)
	}
	comma := -1
	s := scanner{text: string(text)}
	for s.at < len(s.text) {
		from := s.at
		switch c := s.text[s.at]; {
		case c <= ' ':
			s.at++
		case c == '"':
			s.quoted(c)
			comma = -1
		case c == '/' && (s.peek(1) == '/' || s.peek(1) == '*'):
			s.comment()
			blank(from, s.at)
		default:
			if (c == '}' || c == ']') && comma >= 0 {
				blank(comma, comma+1)
			}
			comma = -1
			if c == ',' {
				comma = s.at
			}
			s.at++
		}
	}
	return out
}

// members answers the patterns of the directories whose packages a manifest
// or a pnpm workspace file joins into one workspace.
func members(manifest object, pnpm []byte) []string {
	patterns := texts(manifest["workspaces"])
	patterns = append(patterns, texts(manifest.object("workspaces")["packages"])...)
	var file struct {
		Packages []string `yaml:"packages"`
	}
	if yaml.Unmarshal(pnpm, &file) == nil {
		patterns = append(patterns, file.Packages...)
	}
	return patterns
}

// joined says whether the patterns of a workspace take in a directory, named
// from the workspace's own. The last pattern that speaks of it decides, and
// one that starts with "!" leaves it out.
func joined(patterns []string, dir string) bool {
	in := false
	for _, p := range patterns {
		p, out := strings.CutPrefix(p, "!")
		if matches(strings.Split(path.Clean(p), "/"), strings.Split(dir, "/")) {
			in = !out
		}
	}
	return in
}

// matches holds a path to a pattern, part by part: "*" is within one part,
// and "**" is any number of them.
func matches(pattern, dir []string) bool {
	if len(pattern) == 0 {
		return len(dir) == 0
	}
	if pattern[0] == "**" {
		return matches(pattern[1:], dir) || len(dir) > 0 && matches(pattern, dir[1:])
	}
	if len(dir) == 0 {
		return false
	}
	ok, err := path.Match(pattern[0], dir[0])
	return ok && err == nil && matches(pattern[1:], dir[1:])
}

// settings is what a tsconfig says of where names lead.
type settings struct {
	base  string            // the directory a bare name may start from; empty for none
	paths map[string]target // by pattern
	refs  []string          // the configs it splits its files between
}

// target is where a pattern leads: the paths, and the directory they start
// from.
type target struct {
	from string
	to   []string
}

// settingsOf reads a tsconfig, after the ones it extends. seen stops two
// that extend each other.
func (r *repository) settingsOf(file string, seen map[string]bool) settings {
	s := settings{}
	config := parse(r.configs[file])
	if config == nil || seen[file] {
		return s
	}
	seen[file] = true
	dir := path.Dir(file)
	for _, name := range texts(config["extends"]) {
		if from, found := r.extended(dir, name); found {
			parent := r.settingsOf(from, seen)
			if parent.base != "" {
				s.base = parent.base
			}
			if parent.paths != nil {
				s.paths = parent.paths
			}
		}
	}
	options := config.object("compilerOptions")
	if base := options.text("baseUrl"); base != "" {
		s.base = path.Join(dir, ownDir(base))
	}
	if paths := options.object("paths"); paths != nil {
		from := s.base
		if from == "" {
			from = dir
		}
		s.paths = map[string]target{}
		for pattern, to := range paths {
			t := target{from: from}
			for _, one := range texts(to) {
				t.to = append(t.to, ownDir(one))
			}
			s.paths[pattern] = t
		}
	}
	refs, _ := config["references"].([]any)
	for _, ref := range refs {
		o, _ := ref.(map[string]any)
		if to := object(o).text("path"); to != "" {
			to = path.Join(dir, to)
			if path.Ext(to) != ".json" {
				to = path.Join(to, "tsconfig.json")
			}
			s.refs = append(s.refs, to)
		}
	}
	return s
}

// ownDir reads "${configDir}", a config's own directory.
func ownDir(p string) string { return strings.Replace(p, "${configDir}", ".", 1) }

// extended finds the config another extends: a path, or a file in one of
// the repository's own packages.
func (r *repository) extended(dir, name string) (string, bool) {
	at := path.Join(dir, name)
	if !strings.HasPrefix(name, ".") {
		pkg, sub := split(name)
		local := r.called(pkg, r.packOf(dir))
		if local == nil {
			return "", false
		}
		at = path.Join(local.dir, sub)
	}
	for _, file := range []string{at, at + ".json", path.Join(at, "tsconfig.json")} {
		if _, held := r.configs[file]; held {
			return file, true
		}
	}
	return "", false
}

// settingsFor answers the settings of the files in a directory: the nearest
// tsconfig's, then those of the configs it refers to, since a project often
// names its paths only there.
func (r *repository) settingsFor(dir string) []settings {
	if got, held := r.settings[dir]; held {
		return got
	}
	var got []settings
	for _, name := range []string{"tsconfig.json", "jsconfig.json"} {
		file := path.Join(dir, name)
		if _, held := r.configs[file]; !held {
			continue
		}
		own := r.settingsOf(file, map[string]bool{})
		got = append(got, own)
		for _, ref := range own.refs {
			// A reference to another directory is another project's.
			if path.Dir(ref) == dir {
				got = append(got, r.settingsOf(ref, map[string]bool{}))
			}
		}
		break
	}
	if got == nil && dir != "." {
		got = r.settingsFor(path.Dir(dir))
	}
	r.settings[dir] = got
	return got
}

// leads answers where a pattern map sends a name, best first, and whether
// any pattern but a lone "*" took it. An exact pattern wins, then the one
// with the longest start.
func leads[T any](patterns map[string]T, name string) (to T, star string, found bool) {
	if to, held := patterns[name]; held && !strings.Contains(name, "*") {
		return to, "", true
	}
	best := -1
	for _, pattern := range slices.Sorted(maps.Keys(patterns)) {
		start, end, wild := strings.Cut(pattern, "*")
		if wild && len(start) > best && len(name) >= len(start)+len(end) && strings.HasPrefix(name, start) && strings.HasSuffix(name, end) {
			best, to, star, found = len(start), patterns[pattern], name[len(start):len(name)-len(end)], true
		}
	}
	return to, star, found
}
