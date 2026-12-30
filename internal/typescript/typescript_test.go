package typescript

import (
	"slices"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

// linksOf reads a made-up repository and answers each link as "from > to".
func linksOf(t *testing.T, files map[string]string) (*facts.Map, []string) {
	t.Helper()
	reading := NewReading()
	for path, text := range files {
		if Source(path) {
			reading.Found(path, Imports(path, []byte(text)))
		} else if Config(path) {
			reading.Config(path, []byte(text))
		}
	}
	m, err := reading.Map(sortedKeys(files))
	if err != nil {
		t.Fatal(err)
	}
	var links []string
	for _, l := range m.Links() {
		links = append(links, l.From.Path()+" > "+l.To.String())
	}
	return m, links
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestPackagesAndTheirFiles(t *testing.T) {
	t.Parallel()
	m, _ := linksOf(t, map[string]string{
		"package.json":                      `{"name": "acme", "workspaces": ["packages/*", "!packages/old"]}`,
		"build.ts":                          ``,
		"packages/ui/package.json":          `{"name": "@acme/ui"}`,
		"packages/ui/src/button.tsx":        ``,
		"packages/ui/src/esm/package.json":  `{"type": "module"}`,
		"packages/ui/src/esm/a.js":          ``,
		"packages/ui/notes.md":              ``,
		"packages/bare/package.json":        `{}`,
		"packages/bare/a.ts":                ``,
		"packages/old/package.json":         `{"name": "react"}`,
		"packages/old/a.ts":                 ``,
		"packages/ui/test/one/package.json": `{"name": "react"}`,
		"packages/ui/test/one/a.ts":         ``,
		"packages/ui/test/bad/package.json": `{{name}}`,
		"packages/ui/test/bad/a.ts":         ``,
		"packages/ui/node_modules/x/a.js":   ``,
	})
	var got []string
	for _, p := range m.Parts() {
		got = append(got, p.ID.String()+" in "+p.In.String())
	}
	same(t, got,
		"unit:npm:acme in repository",
		"unit:npm:@acme/ui in repository",
		"unit:npm:./packages/bare in repository",
		"unit:npm:./packages/old in repository",
		"unit:npm:./packages/ui/test/one in repository",
		"file:build.ts in unit:npm:acme",
		"file:packages/ui/src/button.tsx in unit:npm:@acme/ui",
		"file:packages/ui/src/esm/a.js in unit:npm:@acme/ui",
		"file:packages/ui/test/bad/a.ts in unit:npm:@acme/ui",
		"file:packages/bare/a.ts in unit:npm:./packages/bare",
		"file:packages/old/a.ts in unit:npm:./packages/old",
		"file:packages/ui/test/one/a.ts in unit:npm:./packages/ui/test/one",
	)
}

func TestImportsOfFiles(t *testing.T) {
	t.Parallel()
	_, links := linksOf(t, map[string]string{
		"src/a.ts": `import "./b"; import "./b.js"; import "./c.js"; import "./dir"; import "."; import "./style.css";
import "./logo.svg?raw"; import "loader!./text.txt"; import "../../out"; import "./gone"; import "./a"; import "./typed.js"; import "./theme.css"`,
		"src/b.ts": ``, "src/c.js": ``, "src/dir/index.tsx": ``, "src/index.ts": ``, "src/style.css": ``,
		"src/logo.svg": ``, "src/text.txt": ``, "src/typed.d.ts": ``, "src/theme.css.ts": ``,
	})
	same(t, links,
		"src/a.ts > file:src/b.ts", "src/a.ts > file:src/c.js", "src/a.ts > file:src/dir/index.tsx",
		"src/a.ts > file:src/index.ts", "src/a.ts > file:src/style.css", "src/a.ts > file:src/logo.svg",
		"src/a.ts > file:src/text.txt", "src/a.ts > file:src/typed.d.ts", "src/a.ts > file:src/theme.css.ts")
}

func TestImportsOfPackages(t *testing.T) {
	t.Parallel()
	m, links := linksOf(t, map[string]string{
		"pnpm-workspace.yaml":   "packages:\n  - 'apps/**'\n  - packages/*\n",
		"package.json":          `{}`,
		"apps/web/package.json": `{"name": "web", "imports": {"#db": {"default": "./db.ts"}, "#log": "pino"}, "dependencies": {"events": "3", "old": "npm:@scope/real@^2", "near": "link:../../near"}}`,
		"apps/web/db.ts":        ``,
		"apps/web/a.ts": `import "react-dom/client"; import "@scope/lib/x"; import "node:fs/promises"; import "fs"; import "bun:test"; import "bun";
import "events"; import "old"; import "near"; import "#db"; import "#log"; import "#gone"; import "web"; import "npm:chalk@5/x"; import "~/no"; import "@/no"; import "data:text/javascript,1"`,
		"apps/web/b.ts":               `import "@acme/ui"; import "@acme/ui/icons/x"; import "@acme/ui/hidden"; import "@acme/plain"; import "@acme/plain/sub"; import "@acme/built"`,
		"near/package.json":           `{"name": "near"}`,
		"near/index.ts":               ``,
		"packages/ui/package.json":    `{"name": "@acme/ui", "exports": {".": {"types": "./dist/index.d.ts", "import": "./src/index.ts"}, "./icons/*": "./src/icons/*.tsx"}}`,
		"packages/ui/src/index.ts":    ``,
		"packages/ui/src/icons/x.tsx": ``,
		"packages/ui/hidden.ts":       ``,
		"packages/plain/package.json": `{"name": "@acme/plain", "main": "lib/main"}`,
		"packages/plain/lib/main.js":  ``,
		"packages/plain/sub.ts":       ``,
		"packages/built/package.json": `{"name": "@acme/built", "main": "dist/index.js"}`,
	})
	same(t, links,
		"apps/web/a.ts > unit:npm:react-dom", "apps/web/a.ts > unit:npm:@scope/lib", "apps/web/a.ts > unit:node:fs/promises",
		"apps/web/a.ts > unit:node:fs", "apps/web/a.ts > unit:bun:test", "apps/web/a.ts > unit:bun:bun", "apps/web/a.ts > unit:npm:events",
		"apps/web/a.ts > unit:npm:@scope/real", "apps/web/a.ts > file:near/index.ts", "apps/web/a.ts > file:apps/web/db.ts",
		"apps/web/a.ts > unit:npm:pino", "apps/web/a.ts > unit:npm:chalk",
		"apps/web/b.ts > file:packages/ui/src/index.ts", "apps/web/b.ts > file:packages/ui/src/icons/x.tsx", "apps/web/b.ts > unit:npm:@acme/ui",
		"apps/web/b.ts > file:packages/plain/lib/main.js", "apps/web/b.ts > file:packages/plain/sub.ts", "apps/web/b.ts > unit:npm:@acme/built")
	for id, in := range map[facts.ID]facts.ID{facts.Unit("npm", "react-dom"): {}, facts.Unit("node", "fs"): {}, facts.Unit("npm", "@acme/ui"): facts.Repository()} {
		if p, held := m.Part(id); !held || p.In != in {
			t.Errorf("%s: on the map %v, in %q", id, held, p.In)
		}
	}
}

// An example with a workspace of its own finds its own packages, and takes
// no name from the repository's.
func TestAWorkspaceInsideAPackage(t *testing.T) {
	t.Parallel()
	_, links := linksOf(t, map[string]string{
		"package.json":             `{"name": "tool"}`,
		"a.ts":                     `import "ui"`,
		"example/package.json":     `{"name": "example", "workspaces": {"packages": ["*"]}}`,
		"example/ui/package.json":  `{"name": "ui"}`,
		"example/ui/index.ts":      ``,
		"example/app/package.json": `{"name": "app"}`,
		"example/app/b.ts":         `import "ui"; import "tool"`,
		"index.ts":                 ``,
	})
	same(t, links, "a.ts > unit:npm:ui", "example/app/b.ts > file:example/ui/index.ts", "example/app/b.ts > file:index.ts")
}

func TestPathsOfATsconfig(t *testing.T) {
	t.Parallel()
	_, links := linksOf(t, map[string]string{
		"tsconfig.base.json": `{ // shared
  "compilerOptions": { "paths": { "@lib/*": ["./lib/*"], }, }, /* the last commas are allowed */
}`,
		"app/tsconfig.json":     `{"files": [], "references": [{"path": "./tsconfig.app.json"}]}`,
		"app/tsconfig.app.json": `{"extends": "./tsconfig.own", "compilerOptions": {"paths": {"@/*": ["./src/*"], "exact": ["./src/exact.ts"], "gen/*": ["./gen/*"]}}}`,
		"app/tsconfig.own.json": `{}`,
		"app/src/a.ts":          `import "@/b"; import "exact"; import "gen/x"; import "react"`,
		"app/src/b.ts":          ``,
		"app/src/exact.ts":      ``,
		"site/tsconfig.json":    `{"extends": ["../tsconfig.base.json"], "compilerOptions": {"baseUrl": "src"}}`,
		"site/src/a.ts":         `import "@lib/c"; import "parts/d"; import "react/jsx-runtime"`,
		"site/src/parts/d.ts":   ``,
		"lib/c.ts":              ``,
		"loop/tsconfig.json":    `{"extends": "./tsconfig.json"}`,
		"loop/a.ts":             `import "react"`,
	})
	same(t, links, "app/src/a.ts > file:app/src/b.ts", "app/src/a.ts > file:app/src/exact.ts", "app/src/a.ts > unit:npm:react",
		"site/src/a.ts > file:lib/c.ts", "site/src/a.ts > file:site/src/parts/d.ts", "site/src/a.ts > unit:npm:react",
		"loop/a.ts > unit:npm:react")
}

func TestTestFiles(t *testing.T) {
	t.Parallel()
	m, _ := linksOf(t, map[string]string{
		"a.test.ts": ``, "b.spec.tsx": ``, "c_test.mts": ``, "src/__tests__/d.js": ``, "test/e.ts": ``, "app/tests/f.cjs": ``,
		"test.ts": ``, "latest.ts": ``, "src/contest.ts": ``, "testing/g.ts": ``, "src/spec.ts": ``,
	})
	var got []string
	for _, f := range m.Measures() {
		if f.Kind == facts.KindTest && f.Value == 1 {
			got = append(got, f.Part.Path())
		}
	}
	same(t, got, "a.test.ts", "b.spec.tsx", "c_test.mts", "src/__tests__/d.js", "test/e.ts", "app/tests/f.cjs")
}
