package read

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/gittest"
)

// key makes a key pair for signing, and answers its file.
func key(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "a key", "-f", file).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	return file
}

func sign(t *testing.T, key, namespace, text string) string {
	t.Helper()
	cmd := exec.Command("ssh-keygen", "-Y", "sign", "-f", key, "-n", namespace)
	cmd.Stdin = strings.NewReader(text)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// trust has a clone trust the keys given, as git keeps such a list.
func trust(t *testing.T, r *gittest.Repo, keys ...string) {
	t.Helper()
	var list strings.Builder
	for _, k := range keys {
		public, err := os.ReadFile(k + ".pub")
		if err != nil {
			t.Fatal(err)
		}
		list.WriteString("a-lander,another-name " + string(public))
	}
	file := filepath.Join(t.TempDir(), "signers")
	if err := os.WriteFile(file, []byte(list.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	r.Git("config", "gpg.ssh.allowedSignersFile", file)
}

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
	lander, stranger := key(t), key(t)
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
	good := text + sign(t, lander, KeptRef, text)
	// This machine may trust keys of its own, so the clone says it trusts none.
	r.Git("config", "gpg.ssh.allowedSignersFile", "")
	try("with no list of signers", good, "set git's gpg.ssh.allowedSignersFile")
	r.Git("config", "gpg.ssh.allowedSignersFile", "signers")
	try("with a list a change could edit", good, "must be a whole path")
	trust(t, r, lander)
	try("signed by the lander", good, "")
	try("signed by a stranger", text+sign(t, stranger, KeptRef, text), "no allowed signer")
	try("signed for something else", text+sign(t, lander, "git", text), "no allowed signer")
	try("signed by nobody", text, "nobody signed it")
	edited := strings.Replace(text, "github/acme/site", "github/acme/shop", 1)
	if edited == text {
		t.Fatal("the edit changed nothing")
	}
	try("edited after it was signed", edited+strings.TrimPrefix(good, text), "no allowed signer")

	annotate(t, r, good)
	sameLines(t, "the links a signed note gives", resolved(t, planned(t, c.Guarded(), "HEAD", "")), []string{directoryLink, networkLink, siteLink})
}
