package cli

import (
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// catalogFile is the part of orrery.yaml the code answers for.
type catalogFile struct {
	Program string `yaml:"program"`
	Domains []struct {
		ID string `yaml:"id"`
	} `yaml:"domains"`
	Features []struct {
		ID       string              `yaml:"id"`
		Domain   string              `yaml:"domain"`
		Surfaces map[string][]string `yaml:"surfaces"`
	} `yaml:"features"`
}

func readCatalogFile(t *testing.T) catalogFile {
	t.Helper()
	text, err := os.ReadFile("../../orrery.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var f catalogFile
	if err := yaml.Unmarshal(text, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTheCatalogFileNamesTheProgramAndItsDomains(t *testing.T) {
	f := readCatalogFile(t)
	if f.Program != "caliper" {
		t.Errorf("program = %q", f.Program)
	}
	var got []string
	for _, d := range f.Domains {
		got = append(got, d.ID)
	}
	want := []string{"structure", "history", "readers", "laws", "pictures", "architect", "reviewer", "publishing", "setup"}
	if !slices.Equal(got, want) {
		t.Errorf("domains = %v, want %v", got, want)
	}
	for _, ft := range f.Features {
		if !slices.Contains(got, ft.Domain) {
			t.Errorf("feature %s is in domain %q, which the file does not list", ft.ID, ft.Domain)
		}
	}
}

// Every command and every agent's tool belongs to exactly one feature, and
// no feature names one the program lacks.
func TestEveryDoorBelongsToOneFeature(t *testing.T) {
	doors := map[string][]string{}
	for _, c := range commands() {
		doors["commands"] = append(doors["commands"], "caliper "+c.name)
		if c.tool != "" {
			doors["tools"] = append(doors["tools"], toolName(c.name))
		}
	}
	for kind, names := range doors {
		owners := map[string][]string{}
		for _, ft := range readCatalogFile(t).Features {
			for _, name := range ft.Surfaces[kind] {
				owners[name] = append(owners[name], ft.ID)
			}
		}
		for _, name := range names {
			if len(owners[name]) != 1 {
				t.Errorf("%q is in features %v, want exactly one", name, owners[name])
			}
			delete(owners, name)
		}
		for name, features := range owners {
			t.Errorf("features %v name %q, which the program lacks", features, name)
		}
	}
}
