package read

import (
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
)

// A judge takes a kept map only from a signer the repository allows, so a
// change cannot write the facts it is judged against.
func TestAGuardedCheckoutAsksWhoSignedAKeptMap(t *testing.T) {
	t.Parallel()
	r := acmeInfra(t)
	r.Commit("start")
	c := open(t, r)
	text := keep(t, r, c, folder(t, acmeRecords))
	m := at(t, c, "HEAD", Terraform)
	head := r.Git("rev-parse", "HEAD")
	lander, stranger := gittest.Key(t), gittest.Key(t)
	try := func(what, note, want string) {
		t.Helper()
		annotate(t, r, note)
		err := c.Guarded().Plans(t.Context(), m.Clone(), head, "")
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
		if err := c.Plans(t.Context(), m.Clone(), head, ""); err != nil {
			t.Errorf("%s: who only looks is refused: %v", what, err)
		}
	}
	good := text + gittest.Sign(t, lander, KeptRef, text)
	// This machine may trust keys of its own, so the clone says it trusts none.
	r.Git("config", "gpg.ssh.allowedSignersFile", "")
	try("with no list of signers", good, "set git's gpg.ssh.allowedSignersFile")
	r.Git("config", "gpg.ssh.allowedSignersFile", "signers")
	try("with a list a change could edit", good, "must be a whole path")
	r.Trust(lander)
	try("signed by the lander", good, "")
	try("signed by a stranger", text+gittest.Sign(t, stranger, KeptRef, text), "no allowed signer")
	try("signed for something else", text+gittest.Sign(t, lander, "git", text), "no allowed signer")
	try("signed by nobody", text, "nobody signed it")
	edited := strings.Replace(text, "github/acme/site", "github/acme/shop", 1)
	if edited == text {
		t.Fatal("the edit changed nothing")
	}
	try("edited after it was signed", edited+strings.TrimPrefix(good, text), "no allowed signer")

	annotate(t, r, good)
	sameLines(t, "the links a signed note gives", resolved(t, planned(t, c.Guarded(), "HEAD", "")), []string{directoryLink, networkLink, siteLink})
}
