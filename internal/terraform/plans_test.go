package terraform

import (
	"fmt"
	"slices"
	"testing"
)

// record makes up a record of a root in the environment prod.
func record(t *testing.T, root, state, applied, rest string) Record {
	t.Helper()
	text := fmt.Sprintf(`{"version": 1, "root": %q, "environment": "prod", "applied_at": "2026-12-%sT08:00:00Z",
		"state": {"account": "acmestate", "container": "prod", "key": %q}%s}`, root, applied, state, rest)
	r, err := ReadRecord([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func ties(records ...Record) []string {
	name := func(e End) string {
		if e.Root != "" {
			return e.Root
		}
		return string(e.State)
	}
	var out []string
	for _, tie := range Resolve(records) {
		out = append(out, name(tie.From)+" > "+name(tie.To))
	}
	return out
}

func TestRecordsSayWhichRootReadsWhich(t *testing.T) {
	const (
		group  = `"type": "azuread_group", "names": {"display_name": "Shop Readers"%s}`
		makes  = `, "makes": [{` + group + `}]`
		reads  = `, "reads": [{` + group + `}]`
		remote = `, "reads": [{"type": "terraform_remote_state", "names": {"storage_account_name": "acmestate", "container_name": "prod", "key": "%s"}}]`
	)
	id := func(form, id string) string {
		if id != "" {
			id = `, "object_id": "` + id + `"`
		}
		return fmt.Sprintf(form, id)
	}
	for _, c := range []struct {
		name    string
		records []Record
		want    []string
	}{
		{"a link the apply saw", []Record{record(t, "a", "a", "01", `, "links": [{"root": "B/", "environment": "prod", "state": {"account": "acmestate", "container": "prod", "key": "b"}}]`)}, []string{"a > b"}},
		{"a link to a state with no record", []Record{record(t, "a", "a", "01", `, "links": [{"state": {"account": "acmestate", "container": "prod", "key": "b"}}]`)}, []string{"a > azurerm/acmestate/prod/b"}},
		{"the same, with its record at hand", []Record{record(t, "a", "a", "01", `, "links": [{"state": {"account": "acmestate", "container": "prod", "key": "b"}}]`), record(t, "root/b", "b", "01", "")}, []string{"a > root/b"}},
		{"a read of outputs", []Record{record(t, "a", "a", "01", fmt.Sprintf(remote, "b")), record(t, "root/b", "b", "01", "")}, []string{"a > root/b"}},
		{"the same id", []Record{record(t, "a", "a", "01", id(reads, "1")), record(t, "b", "b", "01", id(makes, "1"))}, []string{"a > b"}},
		{"a thing known by its id alone", []Record{record(t, "a", "a", "01", `, "reads": [{"type": "azurerm_dns_zone", "names": {"id": "/Subscriptions/0/Zone"}}]`), record(t, "b", "b", "01", `, "makes": [{"type": "azurerm_dns_zone", "names": {"id": "/subscriptions/0/zone"}}]`)}, []string{"a > b"}},
		{"one name, two ids", []Record{record(t, "a", "a", "01", id(reads, "1")), record(t, "b", "b", "01", id(makes, "2"))}, nil},
		{"the same name, in other letters", []Record{record(t, "a", "a", "01", id(reads, "")), record(t, "b", "b", "01", `, "makes": [{"type": "azuread_group", "names": {"display_name": "shop readers", "object_id": "2"}}]`)}, []string{"a > b"}},
		{"the same name of another type", []Record{record(t, "a", "a", "01", id(reads, "")), record(t, "b", "b", "01", `, "makes": [{"type": "azurerm_subnet", "names": {"display_name": "Shop Readers"}}]`)}, nil},
		{"things with no names", []Record{record(t, "a", "a", "01", `, "reads": [{"type": "x"}]`), record(t, "b", "b", "01", `, "makes": [{"type": "x"}]`)}, nil},
		{"a root's own things", []Record{record(t, "a", "a", "01", id(reads, "1")+id(makes, "1"))}, nil},
		{"a record a moved state left behind", []Record{record(t, "a", "new", "02", ""), record(t, "a", "old", "01", id(reads, "1")), record(t, "b", "b", "01", id(makes, "1"))}, nil},
		{"roots nobody named", []Record{record(t, "", "a", "01", id(reads, "1")), record(t, "", "b", "01", id(makes, "1"))}, []string{"azurerm/acmestate/prod/a > azurerm/acmestate/prod/b"}},
	} {
		if got := ties(c.records...); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		slices.Reverse(c.records)
		if got := ties(c.records...); !slices.Equal(got, c.want) {
			t.Errorf("%s, in another order: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestARecordThatCannotBeReadIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"not JSON":        "{",
		"no version":      `{"root": "a"}`,
		"a later version": `{"version": 2, "root": "a"}`,
		"of no root":      `{"version": 1, "state": {"account": "acmestate"}}`,
	} {
		if r, err := ReadRecord([]byte(text)); err == nil {
			t.Errorf("%s: read as %v", name, r)
		}
	}
	if _, err := ReadRecord([]byte(`{"version": 1, "root": "a", "later": {"field": 1}}`)); err != nil {
		t.Errorf("a field added later: %v", err)
	}
}
