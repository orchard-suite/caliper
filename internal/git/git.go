// Package git asks git about a repository. It runs only git's plumbing
// commands, which answer the same whatever a person's own git settings are.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Repo is one git repository, read through any of its worktrees.
type Repo struct {
	dir    string   // this worktree's git directory
	common string   // the directory every worktree of the repository shares
	start  string   // the directory it was found from
	env    []string // what git's environment holds besides Env
	told   *told
}

// told is what git said of commits already asked about. A commit never
// changes, so it is asked of each once.
type told struct {
	lock    sync.Mutex
	commits map[string]bool // each by its full id
	blobs   map[string]func() ([]blob, error)
}

func (t *told) know(commit string) {
	t.lock.Lock()
	defer t.lock.Unlock()
	t.commits[commit] = true
}

// Open finds the repository a directory is in.
func Open(ctx context.Context, dir string) (*Repo, error) {
	out, err := run(ctx, nil, nil, "-C", dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	gitDir, common, found := strings.Cut(strings.TrimRight(string(out), "\r\n"), "\n")
	if !found {
		return nil, fmt.Errorf("git: %s has no git directory", dir)
	}
	return &Repo{dir: strings.TrimRight(gitDir, "\r"), common: common, start: dir,
		told: &told{commits: map[string]bool{}, blobs: map[string]func() ([]blob, error){}}}, nil
}

// Dir is the git directory of the worktree it was found through.
func (r *Repo) Dir() string { return r.dir }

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

// Origin is the address the clone was made from, as it was given, and
// nothing when the clone has none.
func (r *Repo) Origin(ctx context.Context) (string, error) {
	out, err := r.git(ctx, nil, "config", "--default", "", "--get", "remote.origin.url")
	return strings.TrimSpace(string(out)), err
}

// Commit answers the full id of the commit a revision names.
func (r *Repo) Commit(ctx context.Context, rev string) (string, error) {
	r.told.lock.Lock()
	known := r.told.commits[rev]
	r.told.lock.Unlock()
	if known {
		return rev, nil
	}
	out, err := r.git(ctx, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("git: %q names no commit here", rev)
	}
	id := strings.TrimSpace(string(out))
	r.told.know(id)
	return id, nil
}

// When is the time a commit was committed, which a rebase or a landing moves.
func (r *Repo) When(ctx context.Context, commit string) (time.Time, error) {
	out, err := r.git(ctx, nil, "rev-list", "--no-commit-header", "--max-count=1", "--format=%ct", "--end-of-options", commit)
	if err != nil {
		return time.Time{}, err
	}
	seconds, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("git: rev-list wrote %q as a time", out)
	}
	return time.Unix(seconds, 0).UTC(), nil
}

// Files are the paths of a commit's files. A symbolic link and a submodule
// are not files: the first is a second name for one, and the second is
// another repository.
func (r *Repo) Files(ctx context.Context, commit string) ([]string, error) {
	blobs, err := r.blobs(ctx, commit)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, b := range blobs {
		files = append(files, b.path)
	}
	return files, nil
}

// IDs are the ids of what a commit's files hold, by their paths. Two files
// that hold the same have one id.
func (r *Repo) IDs(ctx context.Context, commit string) (map[string]string, error) {
	blobs, err := r.blobs(ctx, commit)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]string, len(blobs))
	for _, b := range blobs {
		ids[b.path] = b.id
	}
	return ids, nil
}

// blob is one file of a commit, and the id of what it holds.
type blob struct{ path, id string }

// blobs are a commit's files, in the order of their paths. They are shared,
// so no caller changes them.
func (r *Repo) blobs(ctx context.Context, commit string) ([]blob, error) {
	r.told.lock.Lock()
	if !r.told.commits[commit] { // a name, which may come to mean another commit
		r.told.lock.Unlock()
		return r.listBlobs(ctx, commit)
	}
	list, asked := r.told.blobs[commit]
	if !asked {
		list = sync.OnceValues(func() ([]blob, error) { return r.listBlobs(ctx, commit) })
		r.told.blobs[commit] = list
	}
	r.told.lock.Unlock()
	return list()
}

func (r *Repo) listBlobs(ctx context.Context, commit string) ([]blob, error) {
	out, err := r.git(ctx, nil, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	var blobs []blob
	for _, entry := range fields(out) {
		about, path, found := strings.Cut(entry, "\t")
		words := strings.Fields(about) // the mode, the type, and the id
		if !found || len(words) != 3 {
			return nil, fmt.Errorf("git: ls-tree wrote %q", entry)
		}
		if strings.HasPrefix(words[0], "100") {
			blobs = append(blobs, blob{path, words[2]})
		}
	}
	return blobs, nil
}

// Read answers what a file held at a commit.
func (r *Repo) Read(ctx context.Context, commit, path string) ([]byte, error) {
	return r.git(ctx, nil, "cat-file", "blob", commit+":"+path)
}

// git runs one command on the repository. It runs in the git directory, so
// no file in the directory Caliper was started in changes the answer.
func (r *Repo) git(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	return run(ctx, r.env, stdin, r.args(args)...)
}

func (r *Repo) args(args []string) []string {
	return append([]string{"-C", r.dir, "--git-dir=" + r.dir, "--no-replace-objects"}, args...)
}

func run(ctx context.Context, env []string, stdin []byte, args ...string) ([]byte, error) {
	var stdout bytes.Buffer
	err := pipe(ctx, env, stdin, &stdout, args...)
	return stdout.Bytes(), err
}

// pipe runs git and hands what it prints to stdout as it comes. env adds to
// the environment git runs in.
func pipe(ctx context.Context, env []string, stdin []byte, stdout io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(Env(), env...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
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
