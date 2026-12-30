package git

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"strings"
)

// Commit is one commit of a history: who made it, when, and which files it
// touched.
type Commit struct {
	ID string
	// Author is the author's address in lower case, or their name where the
	// commit gives no address. Two addresses a person has are one author when
	// the repository's own .mailmap says so.
	Author string
	// When is the time of the commit, in seconds since 1970 began.
	When    int64
	Touched []Touch
}

// Touch is one file a commit added, changed, or renamed.
type Touch struct {
	// Path is where the file is at the commit the history was asked of.
	Path string
	// From is the path the file had until this commit renamed it, and empty
	// when it did not.
	From string
}

// History answers the commits that lead to a commit, newest first, each with
// the files it touched that are still there. A commit that touched none of
// them is left out. So is a commit where the clone's history is cut off,
// since nothing here says what it changed. A merge touches only the files it
// made or renamed itself: the rest of its work is in the commits it merged.
func (r *Repo) History(ctx context.Context, commit string) ([]Commit, error) {
	files, err := r.Files(ctx, commit)
	if err != nil {
		return nil, err
	}
	boundary, err := r.Boundary()
	if err != nil {
		return nil, err
	}
	cut := map[string]bool{}
	for _, id := range strings.Fields(boundary) {
		cut[id] = true
	}
	var history []Commit
	_, err = r.trace(ctx, commit, "", files, func(n node, changes []change, now trail) {
		if cut[n.id] {
			return
		}
		c := Commit{ID: n.id, Author: n.author, When: n.when}
		seen := map[string]bool{}
		for _, ch := range changes {
			if path, held := now.next(ch.to); held && !seen[path] {
				seen[path] = true
				c.Touched = append(c.Touched, Touch{Path: path, From: ch.from})
			}
		}
		if len(c.Touched) > 0 {
			history = append(history, c)
		}
	})
	return history, err
}

// trail leads from the paths files had at one commit to the paths they have
// at a later one, the tip.
type trail struct {
	tip map[string]bool // the paths at the tip
	// renamed holds only the paths a rename took part in, each with its path
	// at the tip, or empty where the file there is not at the tip. A file at
	// any other path kept it. So a file that was deleted and brought back is
	// one file.
	renamed map[string]string
}

// next answers the path a file has at the tip, and false when it is not
// there.
func (t trail) next(path string) (string, bool) {
	if to, held := t.renamed[path]; held {
		return to, to != ""
	}
	if !t.tip[path] {
		return "", false
	}
	return path, true
}

// back turns the trail into the one from a parent, given what changed
// between the two.
func (t trail) back(changes []change) {
	type move struct{ from, tip string }
	var moves []move
	for _, ch := range changes {
		if ch.from != "" {
			tip, _ := t.next(ch.to)
			moves = append(moves, move{ch.from, tip})
		}
	}
	// The new paths come off first: one commit may move a file to a path that
	// another file leaves.
	for _, ch := range changes {
		if ch.from != "" {
			t.renamed[ch.to] = ""
		}
	}
	for _, m := range moves {
		t.renamed[m.from] = m.tip
	}
}

// join adds what another child of the same commit says. A file that lives on
// in either is followed there; where both follow it, the first stands.
func (t trail) join(other trail) {
	for path, to := range other.renamed {
		if t.renamed[path] == "" {
			t.renamed[path] = to
		}
	}
}

// trace walks from a tip back through its history, up to a commit it leads
// from, or to the beginning when start is empty. It hands visit each commit,
// newest first, with what it changed and the trail from it to the tip, which
// holds only until visit returns. It answers the trail from start.
//
// Each commit is reached through its children, so a file renamed on one
// branch and changed on another is followed on both. A merge is compared
// with each of its parents, for what the other side renamed.
func (r *Repo) trace(ctx context.Context, tip, start string, files []string, visit func(node, []change, trail)) (trail, error) {
	end := trail{map[string]bool{}, map[string]string{}}
	for _, path := range files {
		end.tip[path] = true
	}
	if tip == start {
		return end, nil
	}
	trails := map[string]trail{tip: end}
	nodes, err := r.nodes(ctx, tip, start)
	if err != nil {
		return trail{}, err
	}
	diffs, err := r.diffs(ctx, nodes)
	if err != nil {
		return trail{}, err
	}
	for i, n := range nodes {
		now := trails[n.id]
		delete(trails, n.id)
		if visit != nil {
			visit(n, own(diffs[i]), now)
		}
		for j, parent := range n.parents {
			was := now
			if j < len(n.parents)-1 {
				was.renamed = maps.Clone(now.renamed)
			}
			was.back(diffs[i][j])
			if held, found := trails[parent]; found {
				held.join(was)
			} else {
				trails[parent] = was
			}
		}
	}
	return trails[start], nil
}

// own is what a commit changed itself, given what differs from each of its
// parents. A merge differs from each by what the others bring, so only a path
// that none of them has is its own.
func own(diffs [][]change) []change {
	mine := diffs[0]
	for _, other := range diffs[1:] {
		made := map[string]bool{}
		for _, ch := range other {
			made[ch.to] = ch.made
		}
		var both []change
		for _, ch := range mine {
			if ch.made && made[ch.to] {
				both = append(both, ch)
			}
		}
		mine = both
	}
	return mine
}

// node is one commit as rev-list gives it.
type node struct {
	id      string
	parents []string
	author  string
	when    int64
}

// nodes are the commits from a tip back to start, each before its parents.
func (r *Repo) nodes(ctx context.Context, tip, start string) ([]node, error) {
	// Only the .mailmap the tip holds counts: one a person keeps for
	// themselves would give the same commit another answer.
	args := []string{"-c", "mailmap.file=", "-c", "mailmap.blob=" + tip + ":.mailmap",
		"rev-list", "--topo-order", "--no-commit-header", "--encoding=UTF-8",
		"--format=%H%x00%P%x00%ct%x00%aE%x00%aN", tip}
	if start != "" {
		args = append(args, "^"+start)
	}
	out, err := r.git(ctx, nil, args...)
	if err != nil {
		return nil, err
	}
	var nodes []node
	for line := range strings.Lines(string(out)) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\x00")
		if len(f) != 5 {
			return nil, fmt.Errorf("git: rev-list wrote %q", line)
		}
		when, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("git: rev-list gave %s the time %q", f[0], f[2])
		}
		author := strings.ToLower(f[3])
		if author == "" {
			author = f[4]
		}
		nodes = append(nodes, node{f[0], strings.Fields(f[1]), strings.ToValidUTF8(author, "\uFFFD"), when})
	}
	return nodes, nil
}

// diffs are what each commit changed from each of its parents. A commit with
// no parent added all it holds.
func (r *Repo) diffs(ctx context.Context, nodes []node) ([][][]change, error) {
	var pairs []string
	for _, n := range nodes {
		if len(n.parents) == 0 {
			pairs = append(pairs, n.id)
		}
		for _, parent := range n.parents {
			pairs = append(pairs, n.id+" "+parent)
		}
	}
	if len(pairs) == 0 {
		return nil, nil
	}
	found, err := r.changes(ctx, pairs)
	if err != nil {
		return nil, err
	}
	diffs := make([][][]change, len(nodes))
	for i, n := range nodes {
		count := max(1, len(n.parents))
		diffs[i], found = found[:count], found[count:]
	}
	return diffs, nil
}

// change is a file that is new or not the same: at another path than before
// when from is set. made says nothing was at its path before.
type change struct {
	from, to string
	made     bool
}

// changes answers one list for each pair of commits, a commit and the one it
// is compared with, or for a commit alone, compared with nothing. The limits
// are given, since git's own come from a person's settings. An empty file has
// nothing to know it by, so it is never taken for a renamed one.
func (r *Repo) changes(ctx context.Context, pairs []string) ([][]change, error) {
	out, err := r.git(ctx, []byte(strings.Join(pairs, "\n")+"\n"), "diff-tree", "--stdin", "--root", "--always",
		"-r", "-z", "--name-status", "-M50%", "-l1000", "--no-rename-empty", "--no-relative", "--no-ext-diff",
		"--diff-filter=AMTR")
	if err != nil {
		return nil, err
	}
	var lists [][]change
	rest := fields(out)
	for len(rest) > 0 {
		if len(lists) < len(pairs) {
			// Each list starts with its commit's id, which is no status.
			if id, _, _ := strings.Cut(pairs[len(lists)], " "); rest[0] == id {
				lists = append(lists, nil)
				rest = rest[1:]
				continue
			}
		}
		if len(lists) == 0 {
			return nil, fmt.Errorf("git: diff-tree wrote %q before any commit", rest[0])
		}
		last := &lists[len(lists)-1]
		switch status := rest[0]; {
		case strings.HasPrefix(status, "R") && len(rest) >= 3:
			*last = append(*last, change{rest[1], rest[2], true})
			rest = rest[3:]
		case (status == "A" || status == "M" || status == "T") && len(rest) >= 2:
			*last = append(*last, change{to: rest[1], made: status == "A"})
			rest = rest[2:]
		default:
			return nil, fmt.Errorf("git: diff-tree wrote %q", status)
		}
	}
	if len(lists) != len(pairs) {
		return nil, fmt.Errorf("git: diff-tree compared %d pairs of commits, and was asked for %d", len(lists), len(pairs))
	}
	return lists, nil
}
