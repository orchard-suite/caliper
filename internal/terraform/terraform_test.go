package terraform

import (
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestAModuleHasOneNameHoweverItIsReached(t *testing.T) {
	const net = "example.com/acme/modules//net"
	for source, want := range map[string]string{
		"git::https://example.com/acme/modules.git//net?ref=v1":         net,
		"git::ssh://git@example.com:2222/acme/modules.git//net":         net,
		"git@example.com:acme/modules.git//net":                         net,
		"git::https://user:word@Example.com/acme/modules//net/?depth=1": net,
		"example.com/acme/modules//net":                                 net,
		"github.com/acme/modules":                                       "github.com/acme/modules",
		"acme/net/azurerm":                                              "acme/net/azurerm",
		"registry.terraform.io/acme/net/azurerm//modules/a":             "acme/net/azurerm//modules/a",
		"registry.example.com/acme/net/azurerm":                         "registry.example.com/acme/net/azurerm",
		"s3::https://s3.example.com/acme/net.zip":                       "s3.example.com/acme/net.zip",
		"./a":           "./live/shop/a",
		"../../modules": "./modules",
		"../..":         ".",
		"../../../far":  "../far",
	} {
		if got := Module("live/shop", source); got != want {
			t.Errorf("%s is named %s, want %s", source, got, want)
		}
	}
}

func TestAProviderHasTerraformsOwnName(t *testing.T) {
	for _, c := range [][3]string{
		{"azapi", "Azure/azapi", "azure/azapi"},
		{"aws", "", "hashicorp/aws"},
		{"aws", "aws", "hashicorp/aws"},
		{"x", "registry.terraform.io/acme/x", "acme/x"},
		{"x", "registry.example.com/acme/x", "registry.example.com/acme/x"},
	} {
		if got := Provider(c[0], c[1]); got != c[2] {
			t.Errorf("%v is named %s", c, got)
		}
	}
}

func TestStateIsNamedByWhatFindsIt(t *testing.T) {
	for _, c := range []struct{ code, want string }{
		{`backend "s3" { bucket = "b", key = "k" }`, ""}, // no HCL: one line holds one value
		{"backend \"s3\" {\n bucket = \"b\"\n key = \"k\"\n region = \"r\"\n }", "s3/b/k"},
		{"backend \"s3\" {\n bucket = \"b\"\n }", ""},
		{"backend \"gcs\" {\n bucket = \"b\"\n prefix = \"p\"\n }", "gcs/b/p"},
		{"backend \"local\" {}", "local/live/terraform.tfstate"},
		{"backend \"http\" {\n address = \"https://user:word@example.com/state?token=word\"\n }", "http/example.com/state"},
		{"backend \"pg\" {\n conn_str = \"postgres://user:word@example.com\"\n }", ""},
		{"backend \"remote\" {\n organization = \"acme\"\n workspaces {\n  name = \"shop\"\n }\n }", "remote/app.terraform.io/acme/shop"},
		{"cloud {\n organization = \"acme\"\n workspaces {\n  name = \"shop\"\n }\n }", "remote/app.terraform.io/acme/shop"},
	} {
		f := Read("live", map[string][]byte{"live/main.tf": []byte("terraform {\n " + c.code + "\n}\n")})
		if string(f.State) != c.want || !f.KeepsState {
			t.Errorf("%s keeps %q (%v), want %q", c.code, f.State, f.KeepsState, c.want)
		}
	}
}

func TestAProviderIsUsedWhetherOrNotItIsRequired(t *testing.T) {
	f := Read("live", map[string][]byte{
		"live/a.tf": []byte("data \"dns_a_record_set\" \"x\" {}\ndata \"terraform_remote_state\" \"x\" {}\nresource \"terraform_data\" \"x\" {}\n" +
			"resource \"shop_cart\" \"x\" {}\nresource \"google_thing\" \"x\" {\n  provider = beta.north\n}\n"),
		"live/b.tf":      []byte("terraform {\n  required_providers {\n    shop = { source = \"acme/shop\" }\n  }\n}\nprovider \"http\" {}\n"),
		"live/c.tf.json": []byte(`{"resource": {"tls_key": {"x": {}}, "google_other": {"x": {"provider": "beta.south"}}}}`),
	})
	slices.SortFunc(f.Providers, func(a, b Use) int { return strings.Compare(a.Name, b.Name) })
	want := []Use{{"live/b.tf", "acme/shop"}, {"live/a.tf", "hashicorp/beta"}, {"live/a.tf", "hashicorp/dns"}, {"live/b.tf", "hashicorp/http"}, {"live/c.tf.json", "hashicorp/tls"}}
	if !slices.Equal(f.Providers, want) {
		t.Errorf("providers are %v, want %v", f.Providers, want)
	}
}

func TestAnOverrideFileWins(t *testing.T) {
	f := Read("live", map[string][]byte{
		"live/a_override.tf": []byte("module \"net\" {\n  source = \"./new\"\n}\n"),
		"live/main.tf":       []byte("module \"net\" {\n  source = \"./old\"\n}\n"),
	})
	if want := []Use{{"live/a_override.tf", "./live/new"}}; !slices.Equal(f.Modules, want) {
		t.Errorf("modules are %v, want %v", f.Modules, want)
	}
}

func TestTheListIsReadWhereverAFileHoldsIt(t *testing.T) {
	want := []Place{{"github/acme/a", 1}, {"github/acme/b", 3}}
	const list = "- root: github/acme/a\n  central: true\n- projects: all\n- root: GitHub/acme/b/\n"
	for name, text := range map[string]string{
		"the whole file": list,
		"JSON":           `[{"root":"github/acme/a"},{"note":"x"},{"root":"github/acme/b"}]`,
		"under a key":    "roots:\n  " + strings.ReplaceAll(list, "\n", "\n  "),
		"as text, twice": "x: &r |\n  " + strings.ReplaceAll(list, "\n", "\n  ") + "\njobs:\n  a: {env: {ROOTS: *r}}\n  b: {root: /srv}\n",
	} {
		got, err := ReadList([]byte(text))
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: read %v, %v", name, got, err)
		}
	}
	for name, text := range map[string]string{
		"no list":            "a: b\n",
		"an empty file":      "",
		"two that differ":    "a: [{root: x/a}]\nb: [{root: x/b}]\n",
		"a root named twice": "[{root: x/a}, {root: x/a}]",
		"not YAML":           "a: [",
	} {
		if got, err := ReadList([]byte(text)); err == nil {
			t.Errorf("%s: read %v and no error", name, got)
		}
	}
}

// The package can hold no sign-in and run no plan: it reaches no process, no
// network, no file, and no variable of its environment.
func TestThePackageReachesNothingOutsideItsInput(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	may := []string{"encoding/json", "errors", "fmt", "maps", "net/url", "path", "regexp", "slices", "strings", "time",
		"github.com/hashicorp/hcl/v2", "github.com/hashicorp/hcl/v2/hclsyntax", "github.com/hashicorp/hcl/v2/json",
		"github.com/zclconf/go-cty/cty", "gopkg.in/yaml.v3"}
	for name, f := range pkgs["terraform"].Files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, i := range f.Imports {
			if p, _ := strconv.Unquote(i.Path.Value); !slices.Contains(may, p) {
				t.Errorf("%s imports %s", name, p)
			}
		}
	}
}
