package read

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/orchard-suite/caliper/internal/cache"
)

// Told is what an agent was last told of a worktree's edits, so that it
// hears of each thing once. It answers no question: with it gone, the agent
// is told again.
type Told struct {
	// Commit names the edits as they were then.
	Commit string `json:"commit"`
	// Of names each thing that was so then, and that the agent has heard of.
	Of []string `json:"of"`
}

func (c *Checkout) toldKey(agent string) string {
	return cache.Key("told", c.repo.Dir(), agent)
}

// Told answers what an agent was last told here, and nothing when that is
// not known.
func (c *Checkout) Told(agent string) Told {
	var t Told
	if text, held := c.cache.Get(c.toldKey(agent)); held && json.Unmarshal(text, &t) != nil {
		return Told{}
	}
	return t
}

// Tell keeps what an agent has now been told.
func (c *Checkout) Tell(agent string, t Told) {
	if text, err := json.Marshal(t); err == nil {
		c.cache.Put(c.toldKey(agent), text)
	}
}

// Above says whether a directory, or one it is in, has a file at a path
// below it. It asks the disk alone, so a "no" costs next to nothing.
func Above(dir, path string) bool {
	dir, err := filepath.Abs(dir)
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	for err == nil {
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); err == nil && info.Mode().IsRegular() {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return false
}
