package laws

import (
	"testing"

	"github.com/orchard-suite/caliper/internal/facts"
)

// A bond is said just where an import could break the law, so each is held
// to what Judge answers once that import is there.
func TestALawBindsWhatCouldBreakIt(t *testing.T) {
	const names = `web: ./web/..., mail: ./mail, store: ./store, driver: github.com/lib/pq, all: ./...`
	mail, test, driver := facts.File("mail/mail.go"), facts.File("store/store_test.go"), facts.Unit("go", "github.com/lib/pq")
	for _, c := range []struct {
		rule               string
		id                 facts.ID
		uses, users, named bool
		breaks             string // an import that breaks the law through the bond
	}{
		{"part: mail, uses-only: store", mail, true, false, true, "mail/mail.go > github.com/lib/pq"},
		{"part: web, uses-only: mail", mail, false, false, false, ""},
		{"part: mail, never-uses: store", mail, true, false, true, "mail/mail.go > acme/store"},
		{"part: web, never-uses: mail", mail, false, true, true, "web/web.go > acme/mail"},
		{"part: all, never-uses: mail", mail, false, true, true, "web/web.go > acme/mail"},
		{"part: mail, used-only-by: web", mail, false, true, true, "store/store.go > acme/mail"},
		{"part: driver, used-only-by: store", mail, true, false, false, "mail/mail.go > github.com/lib/pq"},
		{"part: driver, used-only-by: mail", mail, false, false, false, ""},
		{"part: driver, used-only-by: store", driver, false, true, true, "mail/mail.go > github.com/lib/pq"},
		{"layers: [web, mail, store]", mail, true, true, true, "mail/mail.go > acme/web"},
		{"layers: [mail, store]", mail, false, true, true, "store/store.go > acme/mail"},
		{"layers: [web, mail]", mail, true, false, true, "mail/mail.go > acme/web"},
		{"layers: [web, store]", mail, false, false, false, ""},
		{"part: store, never-uses: web", test, false, false, false, ""},
	} {
		f, err := Parse([]byte("parts: {" + names + "}\nlaws:\n- {name: a-law, says: A., from: {decision: B}, fix: C., " + c.rule + "}\n"))
		if err != nil {
			t.Fatal(err)
		}
		var got Bond
		if bonds := f.Bonds(world(t), []facts.ID{c.id}); len(bonds) > 0 {
			got = bonds[0]
		}
		if got.Uses != c.uses || got.Users != c.users || got.Named != c.named {
			t.Errorf("%s binds %s as %+v", c.rule, c.id, got)
		}
		if c.breaks != "" {
			if breaks, _ := judged(t, world(t, c.breaks), names, c.rule); len(breaks) != 1 {
				t.Errorf("%s is not broken by %s", c.rule, c.breaks)
			}
		}
	}
}
