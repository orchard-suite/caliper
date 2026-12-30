package read

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/gittest"
)

// infraFile is a made-up infra.yaml whose Terraform sits in the folder
// terraform beside it.
const infraFile = `version: 1
vars:
  repo: github/acme/infra
  name: ${var.repo}/network
config:
  terraform:
    build_context: "."
    base_vars: terraform/config/base.tfvars
    state:
      account: acmestate
  orrery:
    service: ${var.name}
environments:
  test: { state_container: network-test }
  prod: { state_container: network }
`

// acmeInfra is a made-up repository: a root the infra tool applies, a root
// that only keeps a state, a shared module, and what they use from elsewhere.
func acmeInfra(t *testing.T) *gittest.Repo {
	t.Helper()
	r := gittest.New(t)
	r.Git("remote", "add", "origin", "git@github.com:Acme/infra.git")
	r.Write("network/infra.yaml", infraFile)
	r.Write("network/terraform/config/base.tfvars", "region = \"north\"\n")
	r.Write("network/terraform/main.tf", `terraform {
  required_providers {
    azurerm = {
      source  = "HashiCorp/azurerm"
      version = "~> 9.0"
    }
  }
  backend "azurerm" {}
}
module "tags" {
  source = "../../modules/tags"
}
module "names" {
  source = "git::https://user:not-a-secret@git.example.com/acme/shared.git//names?ref=v1.2.0"
}
`)
	r.Write("apps/Shop/main.tf", `terraform {
  backend "s3" {
    bucket = "acme-state"
    key    = "shop.tfstate"
  }
}
data "terraform_remote_state" "network" {
  backend = "azurerm"
  config = {
    storage_account_name = "acmestate"
    container_name       = "network"
    key                  = "terraform.tfstate"
  }
}
data "terraform_remote_state" "dns" {
  backend = "s3"
  config  = { bucket = "acme-state", key = "dns.tfstate", region = var.region }
}
data "terraform_remote_state" "worked_out" {
  backend = "s3"
  config  = { bucket = "acme-state", key = "${var.name}.tfstate" }
}
module "cdn" {
  source  = "acme/cdn/aws"
  version = "3.0.0"
}
`)
	r.Write("apps/Shop/more.tf.json", `{"module": {"tags": {"source": "../../modules/tags"}}}`)
	r.Write("modules/tags/main.tf", "variable \"name\" {}\n")
	r.Write("modules/tags/README.md", "Tags.\n")
	r.Write("apps/Shop/.terraform/modules/cdn/main.tf", "module \"copied\" {\n  source = \"./copy\"\n}\n")
	return r
}

func units(m *facts.Map) []string {
	var out []string
	for _, p := range m.Parts() {
		if p.ID.Grain() == facts.GrainUnit {
			where := "here"
			if p.In.IsZero() {
				where = "elsewhere"
			}
			out = append(out, where+" "+strings.TrimPrefix(p.Name(), "unit:"))
		}
	}
	slices.Sort(out)
	return out
}

func links(m *facts.Map) []string {
	var out []string
	for _, l := range m.Links() {
		out = append(out, strings.TrimPrefix(l.From.String(), "file:")+" "+string(l.Kind)+" "+strings.TrimPrefix(l.To.String(), "unit:"))
	}
	return out
}

func sameLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %s\nwant %s", what, strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

func TestTerraformRootsModulesAndLinksAreOnTheMap(t *testing.T) {
	t.Parallel()
	r := acmeInfra(t)
	r.Commit("start")
	m := at(t, open(t, r), "HEAD", Terraform)

	sameLines(t, "units", units(m), []string{
		"elsewhere terraform-provider:hashicorp/azurerm",
		"elsewhere terraform-state:s3/acme-state/dns.tfstate",
		"elsewhere terraform:acme/cdn/aws",
		"elsewhere terraform:git.example.com/acme/shared//names",
		"here terraform-root:github/acme/infra/apps/shop",
		"here terraform-root:github/acme/infra/network",
		"here terraform:./modules/tags",
	})
	sameLines(t, "links", links(m), []string{
		"apps/Shop/main.tf imports terraform:acme/cdn/aws",
		"apps/Shop/main.tf reads terraform-root:github/acme/infra/network",
		"apps/Shop/main.tf reads terraform-state:s3/acme-state/dns.tfstate",
		"apps/Shop/more.tf.json imports terraform:./modules/tags",
		"network/terraform/main.tf imports terraform-provider:hashicorp/azurerm",
		"network/terraform/main.tf imports terraform:./modules/tags",
		"network/terraform/main.tf imports terraform:git.example.com/acme/shared//names",
	})
	for _, l := range m.Links() {
		if !slices.Equal(l.Sources, []facts.Source{{Provenance: facts.Declared, Reader: "terraform"}}) {
			t.Errorf("the link %s comes from %v", l.Name(), l.Sources)
		}
	}
	for file, want := range map[string]facts.ID{
		"network/terraform/config/base.tfvars": facts.Unit(TerraformRoot, "github/acme/infra/network"),
		"modules/tags/main.tf":                 facts.Unit(TerraformModule, "./modules/tags"),
		"modules/tags/README.md":               facts.Repository(),
		"network/infra.yaml":                   facts.Repository(),
	} {
		if p, _ := m.Part(facts.File(file)); p.In != want {
			t.Errorf("%s belongs to %s, want %s", file, p.In, want)
		}
	}
	if s := text(t, m); strings.Contains(s, "not-a-secret") || strings.Contains(s, "v1.2.0") {
		t.Errorf("the map holds a sign-in or a version: %s", s)
	}
}

// A root has the catalog's name for it, however little the code says.
func TestATerraformRootIsNamedAsTheCatalogNamesIt(t *testing.T) {
	t.Parallel()
	const backend = "terraform {\n  backend \"s3\" {}\n}\n"
	bare := strings.NewReplacer("    service: ${var.name}\n", "    service: \"\"\n").Replace(infraFile)
	for _, c := range []struct {
		name, origin string
		files        map[string]string
		want         []string
	}{
		{"the infra.yaml names no service", "https://gitlab.example.com/acme/infra.git",
			map[string]string{"network/infra.yaml": bare, "network/terraform/main.tf": backend},
			[]string{"gitlab/acme/infra/network"}},
		{"the infra.yaml sits at the top", "https://github.com/acme/infra",
			map[string]string{"infra.yaml": bare, "terraform/main.tf": backend},
			[]string{"github/acme/infra"}},
		{"the service is another repository's", "https://github.com/acme/fork",
			map[string]string{"network/infra.yaml": infraFile, "network/terraform/main.tf": backend},
			[]string{"github/acme/fork/network"}},
		{"the variables say which of two folders it applies", "https://github.com/acme/infra",
			map[string]string{"network/infra.yaml": infraFile, "network/terraform/main.tf": backend, "network/old/main.tf": backend},
			[]string{"github/acme/infra/network", "github/acme/infra/network/old"}},
		{"no backend, and an infra.yaml that applies it", "https://github.com/acme/infra",
			map[string]string{"network/infra.yaml": infraFile, "network/terraform/main.tf": "module \"a\" {\n  source = \"./a\"\n}\n", "network/terraform/a/main.tf": ""},
			[]string{"github/acme/infra/network"}},
		{"an infra.yaml of another tool", "https://github.com/acme/infra",
			map[string]string{"infra.yaml": "id: infra\nserve: [a]\n", "a/main.tf": backend, "b/main.tf": backend},
			[]string{"github/acme/infra/a", "github/acme/infra/b"}},
		{"one root beside its modules", "https://github.com/acme/infra",
			map[string]string{"infrastructure/live/main.tf": backend, "infrastructure/modules/a/main.tf": ""},
			[]string{"github/acme/infra/infrastructure"}},
		{"a clone from no forge, with a service", "",
			map[string]string{"network/infra.yaml": infraFile, "network/terraform/main.tf": backend},
			[]string{"github/acme/infra/network"}},
		{"a clone from no forge, with none", "/srv/copies/infra",
			map[string]string{"a/main.tf": backend},
			[]string{"./a"}},
		{"two that claim one name", "https://github.com/acme/infra",
			map[string]string{"a/infra.yaml": infraFile, "a/terraform/main.tf": backend, "b/infra.yaml": infraFile, "b/terraform/main.tf": backend},
			[]string{"./b/terraform", "github/acme/infra/network"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := gittest.New(t)
			if c.origin != "" {
				r.Git("remote", "add", "origin", c.origin)
			}
			for file, text := range c.files {
				r.Write(file, text)
			}
			r.Commit("start")
			var got []string
			for _, p := range at(t, open(t, r), "HEAD", Terraform).Parts() {
				if p.ID.Toolchain() == TerraformRoot {
					got = append(got, p.ID.Path())
				}
			}
			sameLines(t, "roots", got, c.want)
		})
	}
}

// Where a repository is hosted is no part of a commit, so an answer cached
// under one address is not given for another.
func TestAMovedRepositoryNamesItsRootsAgain(t *testing.T) {
	t.Parallel()
	r := acmeInfra(t)
	r.Commit("start")
	at(t, open(t, r), "HEAD", Terraform)
	r.Git("remote", "set-url", "origin", "https://github.com/acme/platform.git")
	m := at(t, open(t, r), "HEAD", Terraform)
	if _, held := m.Part(facts.Unit(TerraformRoot, "github/acme/platform/apps/shop")); !held {
		t.Errorf("the roots are still %v", units(m))
	}
}

func TestTerraformThatDoesNotParseIsSaidAndTheRestIsRead(t *testing.T) {
	t.Parallel()
	r := acmeInfra(t)
	r.Write("network/terraform/broken.tf", "module \"tags\" {\n")
	r.Write("network/terraform/odd.tf", "module \"odd\" {\n  source = var.where\n}\n")
	r.Write("apps/infra.yaml", "version: [\n")
	r.Commit("start")
	m := at(t, open(t, r), "HEAD", Terraform)
	var got []string
	for _, f := range m.Findings() {
		got = append(got, f.Part.Path()+" "+f.Checker+" "+f.Rule)
	}
	sameLines(t, "findings", got, []string{
		"apps/infra.yaml terraform unread",
		"network/terraform/broken.tf terraform unread",
		"network/terraform/odd.tf terraform unread",
	})
	if len(m.Links()) != 7 {
		t.Errorf("the links are %v", links(m))
	}
}

func TestARepositoryWithNoTerraformGetsNothing(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Write("infra.yaml", infraFile)
	r.Write("a.txt", "x")
	r.Commit("start")
	if m := at(t, open(t, r), "HEAD", Terraform); len(m.Parts()) != 3 {
		t.Errorf("the map holds %s", text(t, m))
	}
}

func TestTheCompanysListOrdersItsRoots(t *testing.T) {
	t.Parallel()
	r := acmeInfra(t)
	r.Commit("start")
	c := open(t, r)
	file := filepath.Join(t.TempDir(), "roots.yaml")
	order := func(list string) []string {
		t.Helper()
		if err := os.WriteFile(file, []byte(list), 0o644); err != nil {
			t.Fatal(err)
		}
		m := at(t, c, "HEAD", Terraform)
		if err := RootOrder(m, file); err != nil {
			t.Fatal(err)
		}
		got := make([]string, 4)
		for _, f := range m.Measures() {
			if f.Kind == facts.KindOrder {
				got[int(f.Value)] = f.Part.Path()
			}
		}
		return got
	}
	const list = "- root: github/acme/infra/network\n  central: true\n- root: github/acme/elsewhere\n- root: github/acme/infra/apps/shop\n"
	want := []string{"", "github/acme/infra/network", "", "github/acme/infra/apps/shop"}
	sameLines(t, "the order", order(list), want)
	// The list is read each time: a new order needs no new commit.
	sameLines(t, "the order turned around", order("- root: github/acme/infra/apps/shop\n- root: github/acme/infra/network\n"),
		[]string{"", "github/acme/infra/apps/shop", "github/acme/infra/network", ""})

	m := at(t, c, "HEAD", Terraform)
	if err := RootOrder(m, ""); err != nil || len(m.Measures()) != 0 {
		t.Errorf("with no list there is an order: %v, %v", m.Measures(), err)
	}
	if err := RootOrder(m, file+".gone"); err == nil {
		t.Error("a list that is not there is not said")
	}
}
