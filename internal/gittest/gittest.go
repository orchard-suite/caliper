// Package gittest makes up small repositories for tests.
package gittest

import (
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/git"
)

// Repo is a made-up repository in a test's own directory.
type Repo struct {
	Dir string
	t   testing.TB
}

// New makes an empty repository.
func New(t testing.TB) *Repo {
	t.Helper()
	r := &Repo{Dir: t.TempDir(), t: t}
	r.Git("init", "-q", "-b", "main")
	return r
}

// Git runs git on the repository and answers what it printed.
func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{
		"-c", "user.name=a user", "-c", "user.email=user@example.com",
		"-c", "commit.gpgsign=false", "-c", "core.autocrlf=false", "-c", "core.excludesFile=",
		// Upkeep git starts on its own runs on after the test, in a directory that is going.
		"-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "protocol.file.allow=always",
	}, args...)...)
	cmd.Dir = r.Dir
	cmd.Env = git.Env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// Write writes a file.
func (r *Repo) Write(path, text string) {
	r.t.Helper()
	full := filepath.Join(r.Dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// Copy writes the Go code of a directory, with its go.mod and its laws, as it
// stands. The test reads each file itself, so an edit to one runs it again.
func (r *Repo) Copy(dir string) {
	r.t.Helper()
	root := os.DirFS(dir)
	if err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && name != "." && (strings.HasPrefix(name, ".") || name == "dist"):
			return fs.SkipDir
		case path.Ext(name) == ".go" || name == "go.mod" || name == "go.sum" || path.Dir(name) == "laws":
			text, err := fs.ReadFile(root, name)
			r.Write(name, string(text))
			return err
		}
		return nil
	}); err != nil {
		r.t.Fatal(err)
	}
}

// Move renames a file.
func (r *Repo) Move(from, to string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(r.Dir, filepath.FromSlash(to))), 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.Git("mv", from, to)
}

// Commit commits everything in the directory and answers the commit's id.
func (r *Repo) Commit(message string) string {
	r.t.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "--allow-empty", "-m", message)
	return r.Git("rev-parse", "HEAD")
}
