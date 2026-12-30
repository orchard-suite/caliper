package typescript

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
)

// Every ending a file may have when an import leaves it out, best first. One
// that ends in .d.ts only says what a file next to it holds.
var (
	code      = []string{".ts", ".tsx", ".mts", ".cts"}
	otherwise = []string{".js", ".jsx", ".mjs", ".cjs", ".json", ".d.ts", ".d.mts", ".d.cts"}
)

// written maps the ending of a built file to the ones it is written in: a
// TypeScript file is imported by the name it will have once built.
var written = map[string][]string{
	".js":  {".ts", ".tsx"},
	".jsx": {".tsx"},
	".mjs": {".mts"},
	".cjs": {".cts"},
}

// nodeModules are the modules Node itself brings. A name such as "fs" means
// one of them wherever the package does not say it depends on another "fs".
var nodeModules = map[string]bool{}

func init() {
	for _, name := range strings.Fields(`assert async_hooks buffer child_process cluster console constants crypto
		dgram diagnostics_channel dns domain events fs http http2 https inspector module net os path perf_hooks
		process punycode querystring readline repl stream string_decoder sys timers tls trace_events tty url util
		v8 vm wasi worker_threads zlib`) {
		nodeModules[name] = true
	}
}

var scheme = regexp.MustCompile(`^([a-z][a-z0-9+.-]*):(.+)$`)

// resolve answers the part a file's import names: a file of the repository,
// one of its packages when the file is not known, such as a built one, or a
// package it does not hold. It answers nothing when the name leads to a file
// the commit does not hold.
func (r *repository) resolve(from, name string) (facts.ID, bool) {
	dir := path.Dir(from)
	// A bundler may take a loader before the name and options after it.
	if i := strings.LastIndexByte(name, '!'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.IndexByte(name, '?'); i >= 0 {
		name = name[:i]
	}
	if name == "" {
		return facts.ID{}, false
	}
	if name == "." || name == ".." || strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") {
		return r.file(path.Join(dir, name))
	}
	return r.bare(dir, name, 0)
}

// bare resolves a name that is no path from the file. hops stops a package
// whose own names lead in a circle.
func (r *repository) bare(dir, name string, hops int) (facts.ID, bool) {
	own := r.packOf(dir)
	id, aliased := r.byPaths(dir, name)
	if !id.IsZero() {
		return id, true
	}
	switch name[0] {
	case '#':
		if own == nil || hops > 4 {
			return facts.ID{}, false
		}
		to, star, _ := leads(own.manifest.object("imports"), name)
		for _, one := range destinations(to, star) {
			if strings.HasPrefix(one, "./") {
				if id, found := r.file(path.Join(own.dir, one)); found {
					return id, true
				}
			} else if one != "" {
				return r.bare(dir, one, hops+1)
			}
		}
		return facts.ID{}, false
	case '/': // from the root a server gives the package's files
		root := "."
		if own != nil {
			root = own.dir
		}
		return r.file(path.Join(root, name))
	}
	if m := scheme.FindStringSubmatch(name); m != nil {
		return r.schemed(m[1], m[2])
	}
	pkg, sub := split(name)
	if !validName(pkg) {
		return facts.ID{}, false
	}
	version, needed := "", false
	if own != nil {
		version, needed = own.needs[pkg]
	}
	switch how, rest, _ := strings.Cut(version, ":"); {
	case !needed:
	case how == "file" || how == "link" || how == "portal":
		if local := r.packs[path.Join(own.dir, rest)]; local != nil {
			return r.entry(local, sub)
		}
	case how == "npm": // another package under this name
		pkg, _ = split(rest)
		if at := strings.LastIndexByte(rest, '@'); at > 0 {
			pkg = rest[:at]
		}
	}
	if local := r.called(pkg, own); local != nil {
		return r.entry(local, sub)
	}
	switch {
	case !needed && pkg == "bun":
		return facts.Unit("bun", name), true
	case !needed && nodeModules[pkg]:
		return facts.Unit("node", name), true
	case !needed && aliased:
		return facts.ID{}, false
	}
	return facts.Unit(Toolchain, pkg), true
}

// schemed resolves a name such as "node:fs", which says itself where it is
// from. What a runtime brings is a unit of that runtime, so it is never
// taken for a third-party package.
func (r *repository) schemed(from, rest string) (facts.ID, bool) {
	switch from {
	case "file", "data", "blob":
		return facts.ID{}, false
	case "npm", "jsr":
		pkg, _ := split(strings.TrimPrefix(rest, "/"))
		if at := strings.LastIndexByte(pkg, '@'); at > 0 {
			pkg = pkg[:at]
		}
		if !validName(pkg) {
			return facts.ID{}, false
		}
		return facts.Unit(from, pkg), true
	}
	return facts.Unit(from, strings.TrimPrefix(rest, "//")), true
}

// byPaths resolves a name through the paths of the nearest tsconfig. Its
// second answer says a pattern took the name, whether or not a file is
// there, so the name is likely no package's.
func (r *repository) byPaths(dir, name string) (facts.ID, bool) {
	aliased := false
	for _, s := range r.settingsFor(dir) {
		if to, star, found := leads(s.paths, name); found {
			for _, one := range to.to {
				if id, held := r.file(path.Join(to.from, strings.Replace(one, "*", star, 1))); held {
					return id, true
				}
			}
			aliased = aliased || star != name
		}
		if s.base != "" {
			if id, held := r.file(path.Join(s.base, name)); held {
				return id, true
			}
		}
	}
	return facts.ID{}, aliased
}

// entry answers the file a package of the repository gives for a path in it,
// or the package itself when that file is not in the commit, as a built one
// is not.
func (r *repository) entry(p *pack, sub string) (facts.ID, bool) {
	var tries []string
	if exports, held := p.manifest["exports"]; held {
		keys, _ := exports.(map[string]any)
		if keys == nil || !slices.ContainsFunc(sortedKeys(keys), func(k string) bool { return strings.HasPrefix(k, ".") }) {
			keys = map[string]any{".": exports}
		}
		key := "."
		if sub != "" {
			key = "./" + sub
		}
		to, star, _ := leads(keys, key)
		tries = destinations(to, star)
	} else if sub != "" {
		tries = []string{sub}
	} else {
		for _, key := range []string{"source", "types", "typings", "module", "main"} {
			if to := p.manifest.text(key); to != "" {
				tries = append(tries, to)
			}
		}
		tries = append(tries, "index")
	}
	for _, one := range tries {
		if id, found := r.file(path.Join(p.dir, one)); found {
			return id, true
		}
	}
	return p.id, true
}

// destinations answers every path a value of exports or imports may lead to.
// Which one holds turns on who asks, so all are answered, the source and the
// code before the types.
func destinations(v any, star string) []string {
	switch v := v.(type) {
	case string:
		return []string{strings.ReplaceAll(v, "*", star)}
	case []any:
		var out []string
		for _, one := range v {
			out = append(out, destinations(one, star)...)
		}
		return out
	case map[string]any:
		var out []string
		first := []string{"source", "development", "import", "module", "default", "require"}
		for _, key := range first {
			out = append(out, destinations(v[key], star)...)
		}
		for _, key := range sortedKeys(v) {
			if !slices.Contains(first, key) {
				out = append(out, destinations(v[key], star)...)
			}
		}
		return out
	}
	return nil
}

// file finds the file a path means, with or without its ending. A directory
// means its package's own entry, or its index.
func (r *repository) file(p string) (facts.ID, bool) {
	held := func(p string) bool { return r.files[p] }
	ext := path.Ext(p)
	for _, as := range written[ext] {
		if q := strings.TrimSuffix(p, ext) + as; held(q) {
			return facts.File(q), true
		}
	}
	for _, end := range code {
		if held(p + end) {
			return facts.File(p + end), true
		}
	}
	if held(p) {
		return facts.File(p), true
	}
	for _, end := range otherwise {
		if held(p + end) {
			return facts.File(p + end), true
		}
	}
	if built := map[string]string{".js": ".d.ts", ".jsx": ".d.ts", ".mjs": ".d.mts", ".cjs": ".d.cts"}[ext]; built != "" {
		if q := strings.TrimSuffix(p, ext) + built; held(q) {
			return facts.File(q), true
		}
	}
	if inner := r.packs[p]; inner != nil && p != "." {
		if id, _ := r.entry(inner, ""); id.Grain() == facts.GrainFile {
			return id, true
		}
	}
	for _, end := range slices.Concat(code, otherwise) {
		if q := path.Join(p, "index"+end); held(q) {
			return facts.File(q), true
		}
	}
	return facts.ID{}, false
}
