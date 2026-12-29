package git

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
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
	blobs, err := r.blobs(ctx, commit)
	if err != nil {
		return nil, err
	}
	var ask strings.Builder
	for _, b := range blobs {
		ask.WriteString(b.id + "\n")
	}
	out, in := io.Pipe()
	go func() {
		in.CloseWithError(pipe(ctx, []byte(ask.String()), in, r.args([]string{"cat-file", "--batch", "--buffer"})...))
	}()
	defer out.Close()
	lines := map[string]int{}
	from := bufio.NewReaderSize(out, 1<<16)
	for _, b := range blobs {
		n, text, err := countBlob(from, b.id)
		if err != nil {
			return nil, fmt.Errorf("git: reading %q: %w", b.path, err)
		}
		if text {
			lines[b.path] = n
		}
	}
	return lines, nil
}

// countBlob reads one answer of cat-file --batch: a line with the id, the
// type, and the size, then that many bytes and a newline.
func countBlob(from *bufio.Reader, id string) (lines int, text bool, err error) {
	head, err := from.ReadString('\n')
	if err != nil {
		return 0, false, err
	}
	words := strings.Fields(head)
	if len(words) != 3 || words[0] != id || words[1] != "blob" {
		return 0, false, fmt.Errorf("cat-file wrote %q", head)
	}
	size, err := strconv.ParseInt(words[2], 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("cat-file wrote %q", head)
	}
	start, err := from.Peek(int(min(size, textStart)))
	if err != nil {
		return 0, false, err
	}
	c := lineCounter{}
	text = bytes.IndexByte(start, 0) < 0
	if _, err := io.CopyN(&c, from, size); err != nil {
		return 0, false, err
	}
	_, err = from.Discard(1)
	return c.lines(), text, err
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
