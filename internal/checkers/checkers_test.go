package checkers

import (
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

// holding is a map of a repository that holds some files.
func holding(t *testing.T, files ...string) *facts.Map {
	t.Helper()
	m := facts.New()
	for _, f := range files {
		if err := m.AddPart(facts.Part{ID: facts.File(f), In: facts.Repository()}); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

// told is each checker that fits, with what made it fit.
func told(a Answer) (all []string) {
	for _, f := range a.Fit {
		text := f.Name + ": " + strings.Join(f.For, ", ")
		if f.Ran {
			text += " ran"
		}
		all = append(all, text)
	}
	return all
}

func TestCheckersFitWhatARepositoryHolds(t *testing.T) {
	for what, c := range map[string]struct{ files, want []string }{
		"nothing":                     {nil, nil},
		"a language no checker reads": {[]string{"a.zorp"}, []string{"gitleaks: "}},
		"the biggest language first": {
			[]string{"a.go", "web/a.js", "web/b.ts", "web/c.tsx", "go.mod", "web/package-lock.json", "tools/go.mod"},
			[]string{"oxlint: TypeScript, JavaScript", "ESLint: TypeScript, JavaScript", "golangci-lint: Go", "Opengrep: TypeScript, Go, JavaScript",
				"OSV-Scanner: go.mod, package-lock.json", "gitleaks: "},
		},
		"each of the rest": {
			[]string{"a.cs", "b.cs", "c.cs", "a.py", "b.py", "a.rs", "infra/main.tf"},
			[]string{".NET analyzers: C#", "Ruff: Python", "Bandit: Python", "clippy: Rust", "tflint: Terraform", "Checkov: Terraform",
				"Opengrep: C#, Python, Rust, Terraform", "gitleaks: "},
		},
		"files that are no language": {
			[]string{"app/Dockerfile", "Dockerfile", ".github/workflows/ci.yml", "docs/ci.yml"},
			[]string{"hadolint: Dockerfile", "zizmor: ci.yml", "gitleaks: "},
		},
		"somebody else's code": {
			[]string{"a.go", "vendor/x/a.rs", "web/node_modules/x/a.js", "web/node_modules/x/yarn.lock", "testdata/a.py"},
			[]string{"golangci-lint: Go", "Opengrep: Go", "gitleaks: "},
		},
	} {
		if got := told(Of(holding(t, c.files...))); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n%q\nwant\n%q", what, got, c.want)
		}
	}
}

func TestACheckerThatReportedIsMarked(t *testing.T) {
	m := holding(t, "a.py", "b.py", "a.go")
	for _, name := range []string{"ruff", "acme-lint"} {
		if err := m.AddMeasure(facts.Measure{Part: facts.Repository(), Kind: facts.KindRan + name, Value: 1, Reader: "findings"}); err != nil {
			t.Fatal(err)
		}
	}
	a := Of(m)
	if want := []string{"acme-lint", "ruff"}; !slices.Equal(a.Ran, want) {
		t.Errorf("ran: %q, want %q", a.Ran, want)
	}
	want := []string{"Ruff: Python ran", "Bandit: Python", "golangci-lint: Go", "Opengrep: Python, Go", "gitleaks: "}
	if got := told(a); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestEveryEntryIsWhole(t *testing.T) {
	names, drivers := map[string]bool{}, map[string]bool{}
	patterns := []string{}
	for _, c := range list {
		for field, text := range map[string]string{"name": c.Name, "what it finds": c.Finds, "license": c.License,
			"home": c.Home, "command": c.Command, "driver": c.Driver} {
			if text == "" || strings.Contains(text, "\n") {
				t.Errorf("%s: its %s is %q", c.Name, field, text)
			}
		}
		if names[c.Name] || drivers[c.Driver] {
			t.Errorf("%s is on the list twice", c.Name)
		}
		names[c.Name], drivers[c.Driver] = true, true
		if !strings.HasPrefix(c.Home, "https://") || !strings.Contains(c.Command+c.Needs, "out/") {
			t.Errorf("%s: its home is %q, and its command %q writes nothing under out/", c.Name, c.Home, c.Command)
		}
		for _, language := range c.Languages {
			if languages[language] == nil {
				t.Errorf("%s reads %s, which no pattern tells", c.Name, language)
			}
		}
		patterns = append(patterns, c.Files...)
	}
	for _, held := range languages {
		patterns = append(patterns, held...)
	}
	for _, p := range patterns {
		if _, err := path.Match(p, ""); err != nil {
			t.Errorf("%q is no pattern", p)
		}
	}
	if !names["Opengrep"] {
		t.Error("Opengrep is not on the list")
	}
}
