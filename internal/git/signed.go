package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// signersKey is git's own setting for the file of the keys it trusts. It is
// kept beside the repository and never in a commit.
const signersKey = "gpg.ssh.allowedSignersFile"

// Signed says whether a key git was told to trust made an SSH signature of a
// text, in a namespace. It answers nil only then.
func (r *Repo) Signed(ctx context.Context, text, signature []byte, namespace string) error {
	out, err := r.git(ctx, nil, "config", "--default", "", "--type=path", "--get", signersKey)
	if err != nil {
		return err
	}
	signers := strings.TrimSpace(string(out))
	switch {
	case signers == "":
		return fmt.Errorf("nothing says whose signature to trust: set git's %s to a file of allowed signers", signersKey)
	case !filepath.IsAbs(signers):
		return fmt.Errorf("git's %s must be a whole path, outside what a change can edit, and is %q", signersKey, signers)
	case len(signature) == 0:
		return errors.New("nobody signed it")
	}
	if _, err := os.Stat(signers); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "caliper-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "signature")
	if err := os.WriteFile(file, signature, 0o600); err != nil {
		return err
	}
	names, err := sshKeygen(ctx, nil, "-Y", "find-principals", "-s", file, "-f", signers)
	if errors.Is(err, exec.ErrNotFound) {
		return err
	}
	for name := range strings.Lines(string(names)) {
		// One entry of the file may give its key several names.
		name, _, _ = strings.Cut(strings.TrimSpace(name), ",")
		if _, err := sshKeygen(ctx, text, "-Y", "verify", "-f", signers, "-I", name, "-n", namespace, "-s", file); err == nil {
			return nil
		}
	}
	return errors.New("no allowed signer signed it as it stands")
}

func sshKeygen(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ssh-keygen", args...)
	cmd.Stdin = bytes.NewReader(stdin)
	return cmd.Output()
}
