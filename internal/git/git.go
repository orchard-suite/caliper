// Package git asks git about a repository. It runs only git's plumbing
// commands, which answer the same whatever a person's own git settings are.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Repo is one git repository, read through any of its worktrees.
type Repo struct {
	dir    string // this worktree's git directory
	common string // the directory every worktree of the repository shares
}

// Open finds the repository a directory is in.
func Open(ctx context.Context, dir string) (*Repo, error) {
	out, err := run(ctx, nil, "-C", dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	gitDir, common, found := strings.Cut(strings.TrimRight(string(out), "\r\n"), "\n")
	if !found {
		return nil, fmt.Errorf("git: %s has no git directory", dir)
	}
	return &Repo{dir: strings.TrimRight(gitDir, "\r"), common: common}, nil
}

// CommonDir is the git directory every worktree of the repository shares.
func (r *Repo) CommonDir() string { return r.common }

// Boundary says where the clone's history was cut off: nothing in a full
// clone. An answer read from history holds only for its boundary, since a
// deeper fetch can change it.
func (r *Repo) Boundary() (string, error) {
	text, err := os.ReadFile(filepath.Join(r.common, "shallow"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(text), err
}

// Commit answers the full id of the commit a revision names.
func (r *Repo) Commit(ctx context.Context, rev string) (string, error) {
	out, err := r.git(ctx, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("git: %q names no commit here", rev)
	}
	return strings.TrimSpace(string(out)), nil
}

// Files are the paths of a commit's files. A symbolic link and a submodule
// are not files: the first is a second name for one, and the second is
// another repository.
func (r *Repo) Files(ctx context.Context, commit string) ([]string, error) {
	out, err := r.git(ctx, nil, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range fields(out) {
		mode, _, _ := strings.Cut(entry, " ")
		_, path, found := strings.Cut(entry, "\t")
		if !found {
			return nil, fmt.Errorf("git: ls-tree wrote %q", entry)
		}
		if strings.HasPrefix(mode, "100") {
			files = append(files, path)
		}
	}
	return files, nil
}

// Read answers what a file held at a commit.
func (r *Repo) Read(ctx context.Context, commit, path string) ([]byte, error) {
	return r.git(ctx, nil, "cat-file", "blob", commit+":"+path)
}

// git runs one command on the repository. It runs in the git directory, so
// no file in the directory Caliper was started in changes the answer.
func (r *Repo) git(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	return run(ctx, stdin, append([]string{"-C", r.dir, "--git-dir=" + r.dir, "--no-replace-objects"}, args...)...)
}

func run(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = Env()
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// ownVars are the variables that point git at one repository.
var ownVars = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_NAMESPACE",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_SHALLOW_FILE", "GIT_GRAFT_FILE",
}

// Env is the environment git runs in: this process's, less the variables
// that point git at one repository. A git hook sets those to its own, and
// they would send a question about one repository to another.
func Env() []string {
	env := slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains(ownVars, name)
	})
	return append(env, "LC_ALL=C")
}

// fields splits output that ends each field with a NUL.
func fields(out []byte) []string {
	if len(out) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}
