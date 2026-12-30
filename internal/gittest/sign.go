package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Key makes a key pair for signing, and answers its file.
func Key(t testing.TB) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "a key", "-f", file).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	return file
}

// Sign answers a key's signature of a text, in a namespace.
func Sign(t testing.TB, key, namespace, text string) string {
	t.Helper()
	cmd := exec.Command("ssh-keygen", "-Y", "sign", "-f", key, "-n", namespace)
	cmd.Stdin = strings.NewReader(text)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// Trust has the clone trust the keys given, as git keeps such a list.
func (r *Repo) Trust(keys ...string) {
	r.t.Helper()
	var list strings.Builder
	for _, k := range keys {
		public, err := os.ReadFile(k + ".pub")
		if err != nil {
			r.t.Fatal(err)
		}
		list.WriteString("a-lander,another-name " + string(public))
	}
	file := filepath.Join(r.t.TempDir(), "signers")
	if err := os.WriteFile(file, []byte(list.String()), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.Git("config", "gpg.ssh.allowedSignersFile", file)
}
