package read

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// sourceLimit is the most bytes a file of a laid out tree holds. A larger one
// is data or a bundle, which no one reads for flaws.
const sourceLimit = 1 << 20

// Tree answers the text of each wanted file at a commit, by its path. What
// is no text is left out.
func (c *Checkout) Tree(ctx context.Context, rev string, want func(path string) bool) (map[string]string, error) {
	commit, err := c.repo.Commit(ctx, rev)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	return files, c.repo.Contents(ctx, commit, want, func(path string, text []byte) error {
		keepSource(files, path, text)
		return nil
	})
}

// Folder answers the text of each wanted file in a directory, as Tree does.
func Folder(dir string, want func(path string) bool) (map[string]string, error) {
	files := map[string]string{}
	root := os.DirFS(dir)
	return files, fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() || !want(path) {
			return err
		}
		text, err := fs.ReadFile(root, path)
		keepSource(files, path, text)
		return err
	})
}

func keepSource(files map[string]string, path string, text []byte) {
	if len(text) <= sourceLimit && bytes.IndexByte(text, 0) < 0 {
		files[path] = string(text)
	}
}

// LayTree writes files into a directory of their own, which must not be
// there yet. A tree somebody wrote in may not be what it was.
func LayTree(dir string, files map[string]string) error {
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is there already: lay the cases out in a new directory", dir)
	}
	for path, text := range files {
		if !filepath.IsLocal(filepath.FromSlash(path)) {
			return fmt.Errorf("%q leads out of the tree", path)
		}
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Left answers what each checker left about a case: the text of each file in
// a directory with an ending, by its name without it. However large one is, it
// is read: one passed over would be a score over less than it says.
func Left(dir, ending string) (map[string]string, error) {
	names, err := os.ReadDir(dir)
	left := map[string]string{}
	for _, each := range names {
		name, held := strings.CutSuffix(each.Name(), ending)
		if !held || err != nil {
			continue
		}
		var text []byte
		text, err = os.ReadFile(filepath.Join(dir, each.Name()))
		left[name] = string(text)
	}
	return left, err
}
