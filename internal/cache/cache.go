// Package cache keeps answers on disk so they need not be worked out twice.
// Nothing depends on it: an entry that is missing, damaged, or cannot be
// written means the answer is worked out again.
package cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// keep is how long an entry nobody read stays.
const keep = 14 * 24 * time.Hour

// Cache is one directory of answers.
type Cache struct {
	dir   string
	sweep sync.Once
}

// At is the cache in a directory, which need not exist.
func At(dir string) *Cache { return &Cache{dir: dir} }

// Key names an answer by everything that decides it.
func Key(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strconv.Itoa(len(p)) + ":" + p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Get answers what is kept under a key. An entry starts with the hash of the
// rest, so a damaged one is never answered.
func (c *Cache) Get(key string) ([]byte, bool) {
	path := filepath.Join(c.dir, key)
	entry, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	sum, body, found := bytes.Cut(entry, []byte("\n"))
	if !found || string(sum) != hash(body) {
		return nil, false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now) // Read lately, so kept longer.
	return body, true
}

// Put keeps an answer. It says nothing when it cannot: the caller has the
// answer already. A reader sees the whole entry or none of it.
func (c *Cache) Put(key string, body []byte) {
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return
	}
	c.sweep.Do(c.dropOld)
	f, err := os.CreateTemp(c.dir, "new-*")
	if err != nil {
		return
	}
	_, err = f.Write(append([]byte(hash(body)+"\n"), body...))
	if closed := f.Close(); err != nil || closed != nil || os.Rename(f.Name(), filepath.Join(c.dir, key)) != nil {
		_ = os.Remove(f.Name())
	}
}

// dropOld removes what nobody read for a while, so the cache stays small.
func (c *Cache) dropOld() {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > keep {
			_ = os.Remove(filepath.Join(c.dir, e.Name()))
		}
	}
}

func hash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
