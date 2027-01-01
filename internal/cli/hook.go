package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/delta"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
)

// used is what an agent's runtime says of a tool its agent just used.
type used struct {
	Event   string `json:"hook_event_name"`
	Session string `json:"session_id"`
	Agent   string `json:"agent_id"` // set for an agent another one started
	Dir     string `json:"cwd"`
	Input   struct {
		File     string `json:"file_path"`
		Notebook string `json:"notebook_path"`
	} `json:"tool_input"`
}

// where answers the directory of the edit: the edited file's, or the one a
// shell command ran in.
func (u used) where() string {
	file := u.Input.File + u.Input.Notebook
	if file == "" {
		return u.Dir
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(u.Dir, file)
	}
	return filepath.Dir(file)
}

// heard is what the runtime puts before the agent, beside the tool's result.
type heard struct {
	Output struct {
		Event string `json:"hookEventName"`
		Text  string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

// runHook answers an agent's runtime after each edit. It asks what check
// asks, and says nothing when there is nothing new to say. It never stops
// the agent: what fails here is the runtime's to log.
func runHook(c *call) int {
	if len(c.args) > 0 {
		fmt.Fprintf(c.stderr, "caliper hook: takes no words, and reads what an agent's runtime writes to it\n")
		return exitUsage
	}
	var u used
	if err := json.NewDecoder(c.stdin).Decode(&u); err != nil {
		fmt.Fprintf(c.stderr, "caliper hook: what the runtime wrote is no hook's input: %v\n", err)
		return exitFailed
	}
	dir := u.where()
	if !read.Above(dir, laws.Path) {
		return exitOK
	}
	// The line that reads on is a call of the check tool.
	asks := *c
	asks.verb, asks.agent = "check", true
	t, flags := newTarget(&asks)
	err := flags.Set("repo", dir)
	var text string
	if err == nil {
		err = t.open(func(checkout *read.Checkout) (err error) {
			text, err = t.news(checkout, u.Session+" "+u.Agent)
			return err
		})
	}
	if err != nil {
		fmt.Fprintf(c.stderr, "caliper hook: %v\n", err)
		return exitFailed
	}
	if text == "" {
		return exitOK
	}
	var h heard
	h.Output.Event, h.Output.Text = u.Event, text
	enc := json.NewEncoder(c.stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(h); err != nil {
		fmt.Fprintf(c.stderr, "caliper hook: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// news says which laws the edits of a working tree break that the agent has
// not heard of, and nothing when there are none.
func (t *target) news(c *read.Checkout, agent string) (string, error) {
	told := c.Told(agent)
	if told.Commit == t.commit {
		return "", nil
	}
	now := read.Told{Commit: t.commit}
	defer func() { c.Tell(agent, now) }()
	if !t.edited {
		return "", nil
	}
	commit, err := t.start(c, "")
	if err != nil {
		return "", err
	}
	made, err := t.effect(c, commit, false)
	if errors.Is(err, errRefused) {
		now.Of = []string{err.Error()}
		if slices.Contains(told.Of, err.Error()) {
			return "", nil
		}
		return err.Error() + "\nNo law is checked until it can be read.\n", nil
	} else if err != nil {
		now.Commit = ""
		return "", err
	}
	var fresh delta.Effect
	for _, l := range made.effect.Laws {
		l.New = slices.DeleteFunc(slices.Clone(l.New), func(b laws.Break) bool {
			now.Of = append(now.Of, b.Name())
			return slices.Contains(told.Of, b.Name())
		})
		l.Ended = nil
		if len(l.New) > 0 {
			fresh.Laws = append(fresh.Laws, l)
		}
	}
	if len(fresh.Laws) == 0 {
		return "", nil
	}
	broken, _ := tally(fresh)
	head := fmt.Sprintf("Your edits break %s of this repository's structure: %s. Mend it before you go on.\n",
		count(len(broken), "law", "laws"), few(broken))
	return strings.TrimSpace(page(head, effectRows(fresh, inCode), 1, func(int) string { return t.again() })), nil
}
