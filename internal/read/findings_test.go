package read

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/gittest"
)

// run1 is a findings file of one run: a checker, its results, and what else
// the run says.
func run1(checker, results, more string) string {
	return fmt.Sprintf(`{"version": "2.1.0", "runs": [{"tool": {"driver": {"name": %q, "rules": [{"id": "first"}, {"id": "second"}]},
		"extensions": [{"name": "plug", "guid": "g1", "rules": [{"id": "plugged"}]}]}%s, "results": [%s]}]}`, checker, more, results)
}

// in is a result of a rule in a file, on a line.
func in(rule, uri string, line int) string {
	return fmt.Sprintf(`{"ruleId": %q, "message": {"text": "on line %d"}, "locations": [{"physicalLocation":
		{"artifactLocation": {"uri": %q}, "region": {"startLine": %d}}}]}`, rule, line, uri, line)
}

// foundIn lists the findings on a map, and which checkers looked.
func foundIn(t *testing.T, m *facts.Map) []string {
	t.Helper()
	var out []string
	for _, f := range m.Measures() {
		if name, ran := strings.CutPrefix(f.Kind, facts.KindRan); ran {
			out = append(out, name+" ran")
		}
	}
	for _, f := range m.Findings() {
		if f.Reader != "findings" {
			t.Errorf("%s is from %s", f.Name(), f.Reader)
		}
		out = append(out, fmt.Sprintf("%s %s %s x%d", f.Part, f.Checker, f.Rule, f.Count))
	}
	return out
}

// checkedAt is the map of a commit with what checkers found on it.
func checkedAt(t *testing.T, c *Checkout, rev, from string) *facts.Map {
	t.Helper()
	m := at(t, c, rev)
	commit, err := c.Commit(context.Background(), rev)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Findings(context.Background(), m, commit, from); err != nil {
		t.Fatal(err)
	}
	if err := m.Check(); err != nil {
		t.Fatal(err)
	}
	return m
}

func web(t *testing.T) *gittest.Repo {
	r := gittest.New(t)
	for _, file := range []string{"a.js", "web/a.js", "web/b c.js", "c#/x.cs", "go.mod"} {
		r.Write(file, "one of "+file+"\n")
	}
	r.Commit("start")
	return r
}

func TestEachFindingSitsOnItsPart(t *testing.T) {
	t.Parallel()
	r := web(t)
	c := open(t, r)
	here := "file://" + filepath.ToSlash(r.Dir)
	if !strings.HasPrefix(filepath.ToSlash(r.Dir), "/") {
		here = "file:///" + filepath.ToSlash(r.Dir)
	}
	based := func(uri, base string) string {
		return fmt.Sprintf(`{"ruleId": "r", "message": {"text": "m"}, "locations": [{"physicalLocation": {"artifactLocation": {"uri": %q, "uriBaseId": %q}}}]}`, uri, base)
	}
	bases := func(pairs string) string { return `, "originalUriBaseIds": {` + pairs + `}` }
	const a, root = "file:web/a.js lint r x1", "repository lint r x1"
	for name, c2 := range map[string]struct{ text, want string }{
		"a path from the root":                {run1("lint", in("r", "web/a.js", 1), ""), a},
		"a path with a dot":                   {run1("lint", in("r", "./web/a.js", 1), ""), a},
		"a path with a backslash":             {run1("lint", in("r", `web\a.js`, 1), ""), a},
		"a whole path":                        {run1("lint", in("r", here+"/web/a.js", 1), ""), a},
		"a whole path that is no URI":         {run1("lint", in("r", filepath.ToSlash(r.Dir)+"/web/a.js", 1), ""), a},
		"an escaped space":                    {run1("lint", in("r", "web/b%20c.js", 1), ""), "file:web/b c.js lint r x1"},
		"an escaped hash":                     {run1("lint", in("r", "c%23/x.cs", 1), ""), "file:c#/x.cs lint r x1"},
		"a byte order mark":                   {"\ufeff" + run1("lint", in("r", "web/a.js", 1), ""), a},
		"a base nobody explains":              {run1("lint", based("web/a.js", "%SRCROOT%"), ""), a},
		"a base below the root":               {run1("lint", based("a.js", "WEB"), bases(`"WEB": {"uri": "`+here+`/web/"}`)), a},
		"a base on another machine":           {run1("lint", based("web/a.js", "%SRCROOT%"), bases(`"%SRCROOT%": {"uri": "file:///build/src/"}`)), a},
		"a base on a base":                    {run1("lint", based("a.js", "WEB"), bases(`"WEB": {"uri": "web/", "uriBaseId": "TOP"}, "TOP": {"uri": "file:///build/src/"}`)), a},
		"bases in a ring":                     {run1("lint", based("a.js", "A"), bases(`"A": {"uri": "", "uriBaseId": "B"}, "B": {"uri": "", "uriBaseId": "A"}`)), "file:a.js lint r x1"},
		"a file below a base and not there":   {run1("lint", based("go.mod", "WEB"), bases(`"WEB": {"uri": "`+here+`/web/"}`)), root},
		"a file by its place in the list":     {run1("lint", `{"ruleId": "r", "message": {"text": "m"}, "locations": [{"physicalLocation": {"artifactLocation": {"index": 1}}}]}`, `, "artifacts": [{"location": {"uri": "a.js"}}, {"location": {"uri": "web/a.js"}}]`), a},
		"a file the commit does not hold":     {run1("lint", in("r", "web/made.js", 1), ""), root},
		"a file outside the tree":             {run1("lint", in("r", "file:///usr/include/a.js", 1), ""), root},
		"a path that climbs out":              {run1("lint", in("r", "../a.js", 1), ""), root},
		"no file":                             {run1("lint", in("r", "https://example.com/web/a.js", 1), ""), root},
		"no place":                            {run1("lint", `{"ruleId": "r", "message": {"text": "m"}}`, ""), root},
		"a rule by its place in the list":     {run1("lint", `{"ruleIndex": 1, "message": {"text": "m"}}`, ""), "repository lint second x1"},
		"a rule of a plugin":                  {run1("lint", `{"rule": {"index": 0, "toolComponent": {"guid": "g1"}}, "message": {"text": "m"}}`, ""), "repository lint plugged x1"},
		"no rule":                             {run1("lint", `{"message": {"text": "m"}}`, ""), "repository lint (no rule) x1"},
		"a rule with a path and a tab in it":  {run1("lint", in("no/var\tuse", "a.js", 1), ""), "file:a.js lint no/var\tuse x1"},
		"two on different lines":              {run1("lint", in("r", "a.js", 1)+","+in("r", "a.js", 9), ""), "file:a.js lint r x2"},
		"two with no line, one run":           {run1("lint", based("a.js", "")+","+based("a.js", ""), ""), "file:a.js lint r x2"},
		"what passed":                         {run1("lint", `{"ruleId": "r", "kind": "pass", "message": {"text": "m"}}`, ""), ""},
		"what was there only in an older run": {run1("lint", `{"ruleId": "r", "baselineState": "absent", "message": {"text": "m"}}`, ""), ""},
		"what the code says to keep quiet":    {run1("lint", `{"ruleId": "r", "suppressions": [{"kind": "inSource"}], "message": {"text": "m"}}`, ""), ""},
		"a suppression turned down":           {run1("lint", `{"ruleId": "r", "suppressions": [{"kind": "external", "status": "rejected"}], "message": {"text": "m"}}`, ""), root},
		"nothing":                             {run1("lint", "", ""), ""},
	} {
		want := []string{"lint ran"}
		if c2.want != "" {
			want = append(want, c2.want)
		}
		sameLines(t, name, foundIn(t, checkedAt(t, c, "HEAD", filepath.Join(folder(t, map[string]string{"x.sarif": c2.text}), "x.sarif"))), want)
	}
	// A run with no list of results only describes its checker.
	sameLines(t, "no results", foundIn(t, checkedAt(t, c, "HEAD", folder(t, map[string]string{
		"x.sarif": `{"version": "2.1.0", "runs": [{"tool": {"driver": {"name": "lint"}}}]}`}))), nil)
}

func TestTwoRunsOfOneCheckerFindOneThingOnce(t *testing.T) {
	t.Parallel()
	c := open(t, web(t))
	both := in("r", "a.js", 1) + "," + in("r", "a.js", 2)
	got := foundIn(t, checkedAt(t, c, "HEAD", folder(t, map[string]string{
		"linux.sarif":        run1("lint", both, ""),
		"deep/mac.SARIF":     run1("lint", both+","+in("r", "a.js", 3), ""),
		"deep/js.sarif.json": run1("scan", in("r", "a.js", 1), ""),
		"deep/other.json":    "not one of them",
	})))
	sameLines(t, "findings", got, []string{"lint ran", "scan ran", "file:a.js lint r x3", "file:a.js scan r x1"})
}

func TestAFindingKeepsItsNameWhenTheCodeMoves(t *testing.T) {
	t.Parallel()
	r := web(t)
	r.Write(".gitignore", "out/\n")
	body := strings.Repeat("a line of the file that moves\n", 20)
	r.Write("web/old.js", body)
	first := r.Commit("land")
	c, ctx := open(t, r), context.Background()
	keep := func(from Brought) string {
		t.Helper()
		text, _, err := c.Keep(ctx, at(t, c, "HEAD"), from)
		if err != nil {
			t.Fatal(err)
		}
		if len(text) > 0 {
			annotate(t, r, string(text))
		}
		return string(text)
	}
	// The path starts at the top of the tree, wherever this runs.
	r.Write("out/lint.sarif", run1("lint", in("r", "web/old.js", 7)+","+in("r", "web/a.js", 1), ""))
	text := keep(Brought{Findings: "out/lint.sarif"})
	if text == "" || strings.Contains(text, "on line") || strings.Contains(text, "startLine") {
		t.Errorf("kept %q", text)
	}
	was := []string{"lint ran", "file:web/a.js lint r x1", "file:web/old.js lint r x1"}
	is := []string{"lint ran", "file:web/new.js lint r x1"}
	sameLines(t, "HEAD, with no file brought", foundIn(t, checkedAt(t, c, first, "")), was)

	// The file moves, its lines shift, and another file goes.
	r.Git("mv", "web/old.js", "web/new.js")
	r.Write("web/new.js", "// a new first line\n"+body)
	r.Git("rm", "-q", "web/a.js")
	w, err := c.Working(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sameLines(t, "edits, with no file brought", foundIn(t, checkedAt(t, w.Checkout, w.Commit, "")), is)
	r.Write("out/lint.sarif", run1("lint", in("r", "web/new.js", 8)+","+in("new", "web/new.js", 1), ""))
	sameLines(t, "edits, checked again", foundIn(t, checkedAt(t, w.Checkout, w.Commit, "out")), []string{"lint ran", "file:web/new.js lint new x1", "file:web/new.js lint r x1"})
	// What was found in the edits is not said of the HEAD they are on.
	sameLines(t, "HEAD under edits", foundIn(t, checkedAt(t, w.Checkout, w.Head, "out")), was)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	second := r.Commit("move")
	r.Write("out/lint.sarif", run1("lint", in("r", "web/new.js", 8), ""))
	m := checkedAt(t, c, second, "out")
	sameLines(t, "the next commit", foundIn(t, m), is)
	carried, err := c.Carry(ctx, checkedAt(t, c, first, ""), first, second)
	if err != nil {
		t.Fatal(err)
	}
	sameLines(t, "the first under the names of the next", foundIn(t, carried.Kept), is)
	if again := keep(Brought{Findings: "out"}); again != "" {
		t.Errorf("the same findings under a new name are kept twice: %q", again)
	}
	sameLines(t, "the first commit, with a file brought", foundIn(t, checkedAt(t, c, first, "out")), was)

	// Mended: the checker still looked. With no file brought, that stands.
	r.Write("out/lint.sarif", run1("lint", "", ""))
	if keep(Brought{Findings: "out"}) == "" {
		t.Error("findings that were mended are not kept as gone")
	}
	sameLines(t, "mended", foundIn(t, checkedAt(t, c, second, "")), []string{"lint ran"})
}

func TestALandingKeepsWhatItDoesNotBring(t *testing.T) {
	t.Parallel()
	r := acmeInfra(t)
	r.Commit("start")
	c, ctx := open(t, r), context.Background()
	lint := folder(t, map[string]string{"x.sarif": run1("lint", in("r", "network/terraform/main.tf", 1), "")})
	all := []string{directoryLink, networkLink, siteLink}
	for i, from := range []Brought{{Findings: lint}, {Plans: folder(t, acmeRecords)}, {Findings: lint}} {
		text, now, err := c.Keep(ctx, at(t, c, "HEAD", Terraform), from)
		if err != nil {
			t.Fatal(err)
		}
		if (len(text) > 0) != (i < 2) {
			t.Errorf("landing %d keeps %q", i, text)
		}
		if len(text) > 0 {
			annotate(t, r, string(text))
		}
		sameLines(t, "findings", foundIn(t, now), []string{"lint ran", "file:network/terraform/main.tf lint r x1"})
		if i > 0 {
			sameLines(t, "links", resolved(t, planned(t, c, "HEAD", "")), all)
		}
	}
}

func TestAFindingsFileThatDoesNotTellAllIsRefused(t *testing.T) {
	t.Parallel()
	c := open(t, web(t))
	ctx := context.Background()
	m := at(t, c, "HEAD")
	head, err := c.Commit(ctx, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for want, files := range map[string]map[string]string{
		"holds no file":          {"lint.json": "{}"},
		"b.sarif: it is not":     {"b.sarif": "lint: 3 problems"},
		`version "1.0.0"`:        {"b.sarif": `{"version": "1.0.0"}`},
		"does not name":          {"b.sarif": run1("", "", "")},
		"lint says its run fail": {"b.sarif": run1("lint", "", `, "invocations": [{"executionSuccessful": false}]`)},
		"in another file":        {"b.sarif": run1("lint", "", `, "externalPropertyFileReferences": {"results": [{"location": {"uri": "r.json"}}]}`)},
	} {
		if err := c.Findings(ctx, m, head, folder(t, files)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want it to say %q", err, want)
		}
	}
	if err := c.Findings(ctx, m, head, "gone.sarif"); !os.IsNotExist(err) {
		t.Errorf("a file that is not there: %v", err)
	}
}
