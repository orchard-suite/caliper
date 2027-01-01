package read

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/gittest"
)

// The records the infra tool would leave for the repository acmeInfra makes,
// and for others of the same company. In them, shop looks up a group that
// another repository makes, and reads a state its code works out from a
// variable; a site elsewhere looks up a subnet that network makes; and two
// roots elsewhere read each other. Network's own record does not name it.
var acmeRecords = map[string]string{
	"prod/shop.links.json": `{"version": 1, "root": "github/acme/infra/apps/shop", "environment": "prod", "applied_at": "2026-12-02T08:00:00Z",
		"state": {"account": "acmestate", "container": "shop", "key": "terraform.tfstate"},
		"reads": [{"type": "azuread_group", "names": {"display_name": "shop-readers"}},
			{"type": "terraform_remote_state", "names": {"storage_account_name": "acmestate", "container_name": "network", "key": "terraform.tfstate"}}]}`,
	"prod/links.json": `{"version": 1, "environment": "prod", "applied_at": "2026-12-02T08:00:00Z",
		"state": {"account": "acmestate", "container": "network", "key": "terraform.tfstate"},
		"makes": [{"type": "azurerm_subnet", "names": {"name": "web", "virtual_network_name": "hub"}}]}`,
	"far/directory.links.json": `{"version": 1, "root": "github/acme/directory", "environment": "prod", "applied_at": "2026-12-02T08:00:00Z",
		"state": {"account": "acmefar", "container": "directory", "key": "terraform.tfstate"},
		"makes": [{"type": "azuread_group", "names": {"display_name": "shop-readers", "object_id": "1111"}}],
		"links": [{"root": "github/acme/site", "environment": "prod"}]}`,
	"far/site.links.json": `{"version": 1, "root": "github/acme/site", "environment": "prod", "applied_at": "2026-12-02T08:00:00Z",
		"state": {"account": "acmefar", "container": "site", "key": "terraform.tfstate"},
		"reads": [{"type": "azurerm_subnet", "names": {"name": "web", "virtual_network_name": "hub"}}]}`,
	"far/apply.json": "not a record of links",
}

const (
	directoryLink = "unit:terraform-root:github/acme/infra/apps/shop reads terraform-root:github/acme/directory"
	networkLink   = "unit:terraform-root:github/acme/infra/apps/shop reads terraform-root:github/acme/infra/network"
	siteLink      = "unit:terraform-root:github/acme/site reads terraform-root:github/acme/infra/network"
)

// folder writes files to a folder outside every repository.
func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// planned is the map of a commit's Terraform with its resolved links on it.
func planned(t *testing.T, c *Checkout, rev, folder string) *facts.Map {
	t.Helper()
	m := at(t, c, rev, Terraform)
	commit, err := c.Commit(context.Background(), rev)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Plans(context.Background(), m, commit, folder); err != nil {
		t.Fatal(err)
	}
	if err := m.Check(); err != nil {
		t.Fatal(err)
	}
	return m
}

// resolved lists the links a plan made, and holds each to its marks.
func resolved(t *testing.T, m *facts.Map) []string {
	t.Helper()
	all := links(m)
	var out []string
	for i, l := range m.Links() {
		if l.Sources[0].Provenance == facts.Resolved {
			if len(l.Sources) != 1 || l.Sources[0].Reader != "plans" {
				t.Errorf("%s is from %v", all[i], l.Sources)
			}
			out = append(out, all[i])
		}
	}
	return out
}

// keep lands what Keep answers at HEAD, as whoever lands would, and answers it.
func keep(t *testing.T, r *gittest.Repo, c *Checkout, folder string) string {
	t.Helper()
	text, _, err := c.Keep(context.Background(), at(t, c, "HEAD", Terraform), Brought{Plans: folder})
	if err != nil {
		t.Fatal(err)
	}
	if len(text) > 0 {
		annotate(t, r, string(text)+"-----BEGIN SSH SIGNATURE-----\nmade up\n-----END SSH SIGNATURE-----\n")
	}
	return string(text)
}

func annotate(t *testing.T, r *gittest.Repo, text string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "note")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	r.Git("notes", "--ref", KeptRef, "add", "-f", "-C", r.Git("hash-object", "-w", file), "HEAD")
}

func TestLinksAPlanResolvedAreOnTheMap(t *testing.T) {
	t.Parallel()
	r := acmeInfra(t)
	r.Commit("start")
	c := open(t, r)
	m := planned(t, c, "HEAD", folder(t, acmeRecords))
	sameLines(t, "resolved links", resolved(t, m), []string{directoryLink, networkLink, siteLink})
	declared := "apps/Shop/main.tf reads terraform-root:github/acme/infra/network"
	if all := strings.Join(links(m), "\n"); !strings.Contains(all, declared) {
		t.Errorf("the link the code declares is gone:\n%s", all)
	}
	for root, want := range map[string]bool{"github/acme/infra/network": true, "github/acme/directory": false, "github/acme/site": false} {
		if got := holds(m, facts.Unit(TerraformRoot, root)); got != want {
			t.Errorf("the repository holds %s: %v, want %v", root, got, want)
		}
	}
}

func TestLinksAreKeptWithEachLanding(t *testing.T) {
	t.Parallel()
	r := acmeInfra(t)
	before := r.Commit("start")
	c := open(t, r)
	all := []string{directoryLink, networkLink, siteLink}

	r.Write("a", "x")
	first := r.Commit("land")
	records := folder(t, acmeRecords)
	if text := keep(t, r, c, records); !strings.HasPrefix(text, "caliper kept map v1\ntree "+r.Git("rev-parse", "HEAD^{tree}")+"\n") {
		t.Errorf("kept %q", text)
	}
	if again := keep(t, r, c, records); again != "" {
		t.Errorf("the same links are kept twice: %q", again)
	}
	r.Write("a", "y")
	second := r.Commit("land with no records at hand")
	if text := keep(t, r, c, ""); text != "" {
		t.Errorf("with no records there is something to keep: %q", text)
	}
	r.Write("a", "z")
	third := r.Commit("land after a link went away")
	fewer := map[string]string{"links.json": acmeRecords["prod/shop.links.json"]}
	if text := keep(t, r, c, folder(t, fewer)); text == "" {
		t.Error("links that changed are not kept")
	}

	// The records are gone, and another clone never had them.
	clone := gittest.New(t)
	clone.Git("fetch", "-q", r.Dir, "main", KeptRef+":"+KeptRef)
	clone.Git("reset", "-q", "--hard", "FETCH_HEAD")
	clone.Git("remote", "add", "origin", "https://github.com/acme/infra")
	for _, from := range []*Checkout{c, open(t, clone)} {
		sameLines(t, "before anything was kept", resolved(t, planned(t, from, before, "")), nil)
		sameLines(t, "the first landing", resolved(t, planned(t, from, first, "")), all)
		sameLines(t, "the one after it", resolved(t, planned(t, from, second, "")), all)
		sameLines(t, "the last", resolved(t, planned(t, from, third, "")), []string{networkLink})
	}
	// Records say how things are now, and nothing of a landing long past.
	sameLines(t, "the first landing, with records", resolved(t, planned(t, c, first, folder(t, fewer))), all)
	sameLines(t, "now, with records", resolved(t, planned(t, c, third, records)), all)

	// An edit is read on top of the last landing. A link goes when no root
	// here is an end of it any more.
	clone.Git("rm", "-q", "-r", "apps")
	w, err := open(t, clone).Working(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	sameLines(t, "with a root removed", resolved(t, planned(t, w.Checkout, w.Commit, "")), []string{networkLink})
	clone.Git("rm", "-q", "-r", "network")
	if w, err = open(t, clone).Working(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	sameLines(t, "with both removed", resolved(t, planned(t, w.Checkout, w.Commit, "")), nil)
}

func TestRecordsAndNotesThatDoNotReadAreSaid(t *testing.T) {
	t.Parallel()
	r := acmeInfra(t)
	r.Commit("start")
	c, ctx := open(t, r), context.Background()
	refused := func(what, folder, want string) {
		t.Helper()
		m := at(t, c, "HEAD", Terraform)
		head, err := c.Commit(ctx, "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Plans(ctx, m, head, folder); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want it to say %q", what, err, want)
		}
	}
	refused("a folder that is not there", filepath.Join(t.TempDir(), "gone"), "gone")
	refused("a folder with no record", folder(t, map[string]string{"apply.json": "{}"}), "holds no file")
	refused("a record of a later version", folder(t, map[string]string{"b.links.json": `{"version": 2}`}), "b.links.json: it is a record of version 2")

	text := keep(t, r, c, folder(t, acmeRecords))
	r.Write("a", "x")
	r.Commit("another tree")
	annotate(t, r, text)
	refused("a note of another commit", "", "kept for another commit")
	annotate(t, r, strings.Replace(text, "map v1", "map v9", 1))
	refused("a note of a later format", "", "does not know its format")
	if keep(t, r, c, folder(t, acmeRecords)) == "" {
		t.Error("a note that does not read is not replaced")
	}
	planned(t, c, "HEAD", "")
}
