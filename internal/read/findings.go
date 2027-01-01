package read

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
)

// findingsReader names the reader on each finding it makes.
const findingsReader = "findings"

// Findings puts on a map what the repository's own linters and scanners
// found, each on the file it sits in, and which checkers looked. It reads the
// SARIF files they left at a path, which starts at the top of the working
// tree unless it is whole. It runs no checker, and what it keeps holds no
// line and none of the checker's own words.
//
// What a checker left speaks for the tree it sits in alone: the edits where
// this reads edits, and else HEAD. So edits can be told from the HEAD they
// are on. Any other commit, and any read with no path, gets the findings kept
// with the last landing at or before it, each on the name its file has now.
func (c *Checkout) Findings(ctx context.Context, m *facts.Map, commit, from string) error {
	now, err := c.Now(ctx, commit)
	if err != nil {
		return err
	}
	if from != "" && now {
		found, err := c.found(ctx, m, from)
		if err != nil {
			return err
		}
		return m.Merge(found)
	}
	kept, err := c.landed(ctx, commit)
	if err != nil {
		return err
	}
	return addFindings(m, kept)
}

// Now says a commit is the tree that what a checker left speaks for.
func (c *Checkout) Now(ctx context.Context, commit string) (bool, error) {
	now := c.edits
	if now == "" {
		var err error
		if now, err = c.repo.Commit(ctx, "HEAD"); err != nil {
			return false, err
		}
	}
	return commit == now, nil
}

// FindingsThere puts on the map of a commit what the SARIF files at a path say
// of it. Whoever asks knows the checkers ran on that commit. They may have run
// in another worktree that holds it, and some write whole paths, which then
// start at the top of that one.
func (c *Checkout) FindingsThere(ctx context.Context, m *facts.Map, commit, from string) error {
	tops, err := c.repo.Worktrees(ctx, commit)
	if err != nil {
		return err
	}
	found, err := c.found(ctx, m, from, tops...)
	if err != nil {
		return err
	}
	return m.Merge(found)
}

// addFindings adds to a map what checkers found on another, which looked, and
// what they read.
func addFindings(m, from *facts.Map) error {
	for _, f := range from.Measures() {
		if err := m.AddMeasure(f); err != nil {
			return err
		}
	}
	for _, f := range from.Findings() {
		if err := m.AddFinding(f); err != nil {
			return err
		}
	}
	for _, l := range from.Looks() {
		if err := m.AddLook(l); err != nil {
			return err
		}
	}
	return nil
}

// Ran answers which checkers had looked by the last landing at or before
// a commit, and none of what they found. So it follows no file to the name it
// has now, and costs no more than the note.
func (c *Checkout) Ran(ctx context.Context, commit string) (*facts.Map, error) {
	if commit == c.edits {
		commit = c.head
	}
	kept, _, err := c.kept(ctx, commit)
	if err != nil {
		return nil, err
	}
	ran := facts.New()
	if kept == nil {
		return ran, nil
	}
	for _, f := range kept.Measures() {
		if strings.HasPrefix(f.Kind, facts.KindRan) {
			if err := ran.AddMeasure(f); err != nil {
				return nil, err
			}
		}
	}
	return ran, nil
}

// found answers what the findings files at a path say of the tree on a map. A
// whole path in them starts at the top of this worktree, or of another one
// named.
func (c *Checkout) found(ctx context.Context, m *facts.Map, from string, others ...string) (*facts.Map, error) {
	top, _, err := c.repo.Top(ctx)
	if err != nil {
		return nil, err
	}
	if from = filepath.FromSlash(from); !filepath.IsAbs(from) {
		from = filepath.Join(top, from)
	}
	tops := append([]string{top}, others...)
	files, err := sarifFiles(from)
	if err != nil {
		return nil, err
	}
	// One checker may run twice over one tree, such as once for each system a
	// program is built for. What both runs found is one finding, and what one
	// run lists twice is two.
	type key struct {
		part                    facts.ID
		checker, rule, path, at string
	}
	times := map[key]int{}
	out := facts.New()
	told := map[string]bool{} // of each checker, whether its run listed what it found
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		runs, err := readSarif(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for _, run := range runs {
			if before, known := told[run.checker]; known && before != run.reported {
				return nil, fmt.Errorf("%s: %s lists what it found in one run and not in another, so what it found is not all there is", file, run.checker)
			}
			told[run.checker] = run.reported
			if !run.reported {
				continue
			}
			if err := out.AddMeasure(facts.Measure{Part: facts.Repository(), Kind: facts.KindRan + run.checker, Value: 1, Reader: findingsReader}); err != nil {
				return nil, err
			}
			for _, l := range run.looks {
				// A review may have been of another tree, and only what this one
				// holds was read here.
				if l.Reader = findingsReader; holds(m, l.Part) {
					if err := out.AddLook(l); err != nil {
						return nil, fmt.Errorf("%s: %w", file, err)
					}
				}
			}
			here := map[key]int{}
			for _, r := range run.results {
				part := seat(m, tops, r)
				k := key{part, run.checker, r.rule, "", r.at}
				if part == facts.Repository() {
					k.path = r.path
				}
				here[k]++
				times[k] = max(times[k], here[k])
			}
		}
	}
	for k, n := range times {
		if err := out.AddFinding(facts.Finding{Part: k.part, Checker: k.checker, Rule: k.rule, Count: n, Reader: findingsReader}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// seat answers the part a result sits on: its file, or the repository when it
// is of no file the tree holds, such as one a build made.
func seat(m *facts.Map, tops []string, r result) facts.ID {
	file := r.path
	if whole(file) {
		file, _ = within(tops, file)
	} else if r.base != "" {
		// A base elsewhere is where the tree sat on the machine that checked it,
		// so the path still starts at the top of the tree.
		if at, held := within(tops, r.base); held {
			file = path.Join(at, file)
		}
	}
	if file != "" {
		if id := facts.File(path.Clean(file)); holds(m, id) {
			return id
		}
	}
	return facts.Repository()
}

// within answers a whole path from the top of the tree it is in, with slashes,
// and false when it is in none of them. A worktree may sit in another one, so
// the nearest top counts. A checker may have reached the tree through a link,
// where git names the directory itself.
func within(tops []string, file string) (string, bool) {
	file = filepath.FromSlash(file)
	for _, resolve := range []func(string) (string, error){filepath.Abs, filepath.EvalSymlinks} {
		at, err := resolve(file)
		if err != nil {
			continue
		}
		best, held := "", false
		for _, top := range tops {
			if top == "" {
				continue
			}
			rel, err := filepath.Rel(filepath.FromSlash(top), at)
			if err == nil && filepath.IsLocal(rel) && (!held || len(rel) < len(best)) {
				best, held = rel, true
			}
		}
		if held {
			return filepath.ToSlash(best), true
		}
	}
	return "", false
}

// sarifFiles answers the findings file at a path, or every one in the folder
// there and the folders in it.
func sarifFiles(from string) ([]string, error) {
	from, err := filepath.EvalSymlinks(from)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(from); err != nil || !info.IsDir() {
		return []string{from}, err
	}
	var files []string
	err = filepath.WalkDir(from, func(file string, entry fs.DirEntry, err error) error {
		name := strings.ToLower(entry.Name())
		if err == nil && !entry.IsDir() && (strings.HasSuffix(name, ".sarif") || strings.HasSuffix(name, ".sarif.json")) {
			files = append(files, file)
		}
		return err
	})
	if err == nil && len(files) == 0 {
		// A checker that never ran must not read as one that found nothing.
		err = fmt.Errorf("%s holds no file whose name ends in .sarif", from)
	}
	return files, err
}
