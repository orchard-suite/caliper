package git

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// textStart is how much of a file git itself looks at to tell text from
// anything else: a NUL there means it is not text.
const textStart = 8000

// Lines counts the lines of each text file at a commit, by its path. A file
// that is not text has no lines and is left out. The files are read as git
// writes them, so a large repository is never held in memory.
func (r *Repo) Lines(ctx context.Context, commit string) (map[string]int, error) {
	lines := map[string]int{}
	every := func(string) bool { return true }
	err := r.each(ctx, commit, every, func(path string, size int64, from *bufio.Reader) error {
		start, err := from.Peek(int(min(size, textStart)))
		if err != nil {
			return err
		}
		text := bytes.IndexByte(start, 0) < 0
		c := lineCounter{}
		if _, err := io.CopyN(&c, from, size); err != nil {
			return err
		}
		if text {
			lines[path] = c.lines()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return lines, nil
}

// Contents hands each file at a commit whose path is wanted to a function,
// in the order of their paths. One git answers them all, so thousands of
// files cost little more than one. The text is the function's to keep.
func (r *Repo) Contents(ctx context.Context, commit string, want func(path string) bool, each func(path string, text []byte) error) error {
	return r.each(ctx, commit, want, func(path string, size int64, from *bufio.Reader) error {
		text := make([]byte, size)
		if _, err := io.ReadFull(from, text); err != nil {
			return err
		}
		return each(path, text)
	})
}

// each reads the wanted files of a commit in one run of cat-file. take must
// read exactly size bytes.
func (r *Repo) each(ctx context.Context, commit string, want func(path string) bool, take func(path string, size int64, from *bufio.Reader) error) error {
	blobs, err := r.blobs(ctx, commit)
	if err != nil {
		return err
	}
	blobs = slices.DeleteFunc(slices.Clone(blobs), func(b blob) bool { return !want(b.path) })
	if len(blobs) == 0 {
		return nil
	}
	var ask strings.Builder
	for _, b := range blobs {
		ask.WriteString(b.id + "\n")
	}
	out, in := io.Pipe()
	go func() {
		in.CloseWithError(pipe(ctx, r.env, []byte(ask.String()), in, r.args([]string{"cat-file", "--batch", "--buffer"})...))
	}()
	defer out.Close()
	from := bufio.NewReaderSize(out, 1<<16)
	for _, b := range blobs {
		size, err := blobHead(from, b.id)
		if err == nil {
			err = take(b.path, size, from)
		}
		if err == nil {
			_, err = from.Discard(1) // the newline after it
		}
		if err != nil {
			return fmt.Errorf("git: reading %q: %w", b.path, err)
		}
	}
	return nil
}

// blobHead reads the line that starts one answer of cat-file --batch: the
// id, the type, and the size, which is how many bytes come next.
func blobHead(from *bufio.Reader, id string) (int64, error) {
	head, err := from.ReadString('\n')
	if err != nil {
		return 0, err
	}
	words := strings.Fields(head)
	if len(words) != 3 || words[0] != id || words[1] != "blob" {
		return 0, fmt.Errorf("cat-file wrote %q", head)
	}
	size, err := strconv.ParseInt(words[2], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("cat-file wrote %q", head)
	}
	return size, nil
}

// lineCounter counts the lines written to it. A last line with no newline
// is a line.
type lineCounter struct {
	newlines int
	open     bool // the last byte was not a newline
}

func (c *lineCounter) Write(p []byte) (int, error) {
	if len(p) > 0 {
		c.newlines += bytes.Count(p, []byte("\n"))
		c.open = p[len(p)-1] != '\n'
	}
	return len(p), nil
}

func (c *lineCounter) lines() int {
	if c.open {
		return c.newlines + 1
	}
	return c.newlines
}
