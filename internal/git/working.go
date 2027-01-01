package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Working is what a repository's working tree holds, as a commit on top of
// its HEAD that no branch names and the repository never gets.
type Working struct {
	// Repo reads the same repository, and the made-up commit too.
	Repo *Repo
	// Head is the commit the working tree is checked out at.
	Head string
	// Commit holds the working tree. It is Head when nothing was edited, and
	// the same edits on the same commit give the same id.
	Commit string

	scratch string
}

// Close removes what Working kept. The made-up commit cannot be read after.
func (w *Working) Close() error {
	if w.scratch == "" {
		return nil
	}
	return os.RemoveAll(w.scratch)
}

// Working reads the working tree as a commit would take it: every edit, each
// new file git does not ignore, and no file that is gone. It writes to a
// directory of its own, so the repository, its index included, stays as it
// is. Where there is no working tree, it answers HEAD.
func (r *Repo) Working(ctx context.Context) (_ *Working, err error) {
	out, err := r.git(ctx, nil, "rev-parse", "HEAD^{commit}", "HEAD^{tree}")
	head, was, found := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if err != nil || !found {
		return nil, errors.New("git: nothing is committed here yet")
	}
	r.told.know(head)
	clean := &Working{Repo: r, Head: head, Commit: head}
	top, held, err := r.Top(ctx)
	if err != nil || !held {
		return clean, err
	}
	scratch, err := os.MkdirTemp("", "caliper-")
	if err != nil {
		return nil, err
	}
	dirty := &Working{Head: head, scratch: scratch}
	defer func() {
		if err != nil || dirty.Commit == "" {
			err = errors.Join(err, dirty.Close())
		}
	}()
	if dirty.Repo, err = r.beside(scratch); err != nil {
		return nil, err
	}
	// No setting a person has may start a hook or a daemon, or write a part of
	// the index beside the real one.
	git := func(stdin []byte, args ...string) (string, error) {
		out, err := run(ctx, dirty.Repo.env, stdin, append([]string{"-C", top, "--git-dir=" + r.dir, "--work-tree=" + top,
			"--no-replace-objects", "-c", "core.hooksPath=" + scratch, "-c", "core.fsmonitor=false",
			"-c", "core.splitIndex=false", "-c", "i18n.commitEncoding=UTF-8"}, args...)...)
		return string(out), err
	}
	edited, err := git(nil, "ls-files", "-z", "--modified", "--deleted", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var paths bytes.Buffer
	for _, path := range fields([]byte(edited)) {
		// Another repository inside this one is no file of it.
		if !strings.HasSuffix(path, "/") {
			paths.WriteString(path + "\x00")
		}
	}
	if paths.Len() > 0 {
		if _, err := git(paths.Bytes(), "update-index", "--add", "--remove", "--replace", "-z", "--stdin"); err != nil {
			return nil, err
		}
	}
	tree, err := git(nil, "write-tree", "--missing-ok")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(tree) == was {
		return clean, nil
	}
	commit, err := git(nil, "commit-tree", strings.TrimSpace(tree), "-p", head)
	if err != nil {
		return nil, err
	}
	dirty.Commit = strings.TrimSpace(commit)
	r.told.know(dirty.Commit)
	return dirty, nil
}

// Top answers the directory the working tree starts at, and false when there
// is none here.
func (r *Repo) Top(ctx context.Context) (string, bool, error) {
	out, err := run(ctx, nil, nil, "-C", r.start, "rev-parse", "--is-inside-work-tree", "--show-toplevel")
	inside, top, _ := strings.Cut(strings.TrimRight(string(out), "\r\n"), "\n")
	if strings.TrimSpace(inside) == "false" {
		return "", false, nil
	}
	return top, err == nil, err
}

// Worktrees are the tops of the repository's worktrees that are checked out
// at a commit, edits or none.
func (r *Repo) Worktrees(ctx context.Context, commit string) ([]string, error) {
	out, err := r.git(ctx, nil, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var tops []string
	top := ""
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if at, is := strings.CutPrefix(line, "worktree "); is {
			top = at
		} else if line == "HEAD "+commit {
			tops = append(tops, top)
		}
	}
	return tops, nil
}

// beside answers the same repository with an index and new objects of its
// own in a directory. It reads the repository's objects, and adds none.
func (r *Repo) beside(dir string) (*Repo, error) {
	index, objects := filepath.Join(dir, "index"), filepath.Join(dir, "objects")
	if err := copyIndex(filepath.Join(r.dir, "index"), index); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(objects, "info"), 0o700); err != nil {
		return nil, err
	}
	theirs := filepath.ToSlash(filepath.Join(r.common, "objects")) + "\n"
	if err := os.WriteFile(filepath.Join(objects, "info", "alternates"), []byte(theirs), 0o600); err != nil {
		return nil, err
	}
	own := *r
	own.env = []string{"GIT_INDEX_FILE=" + index, "GIT_OBJECT_DIRECTORY=" + objects}
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		own.env = append(own.env, "GIT_"+who+"_NAME=working tree", "GIT_"+who+"_EMAIL=", "GIT_"+who+"_DATE=@0 +0000")
	}
	return &own, nil
}

// copyIndex copies git's index with its time, which is how git knows a file
// that was edited in the moment the index was written. A repository may have
// no index yet.
func copyIndex(from, to string) error {
	in, err := os.Open(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		return fmt.Errorf("git: copying the index: %w", err)
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}
