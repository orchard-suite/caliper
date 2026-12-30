package typescript

import (
	"slices"
	"testing"
)

func TestImports(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"every form": {`#!/usr/bin/env node
/// <reference path="globals.d.ts" />
import "./effect";
import one from "one";
import * as two from 'two';
import three, { a as b, type C, "odd name" as d } from "three";
import type { T } from "types";
import type from "type-named";
import from, { from as f } from "from-named";
import data from "./data.json" with { type: "json" };
import legacy = require("legacy");
export * from "star";
export * as ns from "star-as";
export { default as x, y } from "names";
export type { U } from "type-export";
type V = import("import-type").V;
const lazy = await import(/* chunk */ "lazy", { with: {} });
const plain = import(` + "`plain`" + `);
const old = require("old");
const all = [...require("spread")];
`, []string{"./globals.d.ts", "./effect", "one", "two", "three", "types", "type-named", "from-named", "./data.json", "legacy",
			"star", "star-as", "names", "type-export", "import-type", "lazy", "plain", "old", "spread"}},
		"each once": {`import a from "a"; import { b } from "a"`, []string{"a"}},
		"no import": {`
// import "comment"
/* import "block" */
const s = 'import "string"', t = "it's \" import 'x'";
export { s };
export type from = "union";
export const from2 = "x";
import.meta.resolve("meta");
loader.import("method"); loader.require("method");
import("a" + s); import(` + "`./${s}`" + `); require(s);
function require(x: string) {}
const o = { import: "key", from: "key" };
import N = Space.Name;
`, nil},
		"templates": {"const t = `import \"no\" ${`${import(\"yes\")} }`} import 'no'`; import 'after'", []string{"yes", "after"}},
		"regular expressions": {`
const a = /["'` + "`" + `]/g; import("one");
const b = x / 2 / import("two");
if (x) /[/"]/.test(y); import("three");
const c = (x) / y; const d = i++ / 2; const e = x! / 2; const f = 1. / 2; "
import("four");
return /"/;
import("five")`, []string{"one", "two", "three", "four", "five"}},
	} {
		if got := imports(c.text, false); !slices.Equal(got, c.want) {
			t.Errorf("%s: imports = %q, want %q", name, got, c.want)
		}
	}
}

func TestImportsAroundElements(t *testing.T) {
	t.Parallel()
	text := `
const a = <p title="a \" b='c'>Don't import "no" // from ` + "`here`" + ` /* {import("one")} <br/> it's</p>;
const b = cond && <><List<Item<"x">> of={() => <b>{import("two")}</b>} {...rest} /></>;
const c = x < y; const d = "> import 'no'";
const e = <T,>(x: T) => import("three");
const f = <T extends object>(x: T) => { return <i>'</i> };
type G = { call: <T>(x: T) => void }; // no tag closes this one
const h = (<svg:path xlink:href='#'></svg:path>);
import "four";
`
	if got, want := imports(text, true), []string{"one", "two", "three", "four"}; !slices.Equal(got, want) {
		t.Errorf("imports = %q, want %q", got, want)
	}
	// The same "<" in a .ts file is a cast.
	if got, want := imports(`const a = <T>b; import "c"`, false), []string{"c"}; !slices.Equal(got, want) {
		t.Errorf("imports = %q, want %q", got, want)
	}
}

// Text that is no program, or stops half way, still ends.
func FuzzImports(f *testing.F) {
	for _, text := range []string{"`${", "<a b='", "import(\"a\\", "/[", "<a><b>{`</a>", "`\\", "/*", "/// <reference path=''/>", "<a<b", "(((<T>(<T>(<T>({"} {
		f.Add(text)
	}
	f.Fuzz(func(_ *testing.T, text string) {
		imports(text, true)
		imports(text, false)
		plain([]byte(text))
	})
}
