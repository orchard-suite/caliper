package git

import (
	"context"
	"fmt"
	"strings"
)

// Moves says what became of one commit's files by another commit.
type Moves struct {
	// Renamed holds each file whose path changed, by its old path.
	Renamed map[string]string
	// Gone holds each file that is no longer there. Another file may have
	// its path now.
	Gone map[string]bool
}

// Next answers the path a file has now, and false when it is gone.
func (m Moves) Next(path string) (string, bool) {
	if m.Gone[path] {
		return "", false
	}
	if to, renamed := m.Renamed[path]; renamed {
		return to, true
	}
	return path, true
}

// Moves follows every file of one commit to another. The commits may be in
// either order, or on two branches. It walks the commits between them, so a
// file that was renamed in one and rewritten in a later one is still
// followed; the two trees alone would show one file gone and one new.
func (r *Repo) Moves(ctx context.Context, from, to string) (Moves, error) {
	was, err := r.Files(ctx, from)
	if err != nil {
		return Moves{}, err
	}
	is, err := r.Files(ctx, to)
	if err != nil {
		return Moves{}, err
	}
	followed, err := r.followed(ctx, from, to, was, is)
	if err != nil {
		return Moves{}, err
	}
	free := map[string]bool{}
	for _, path := range is {
		free[path] = true
	}
	now := map[string]string{}
	take := func(old, path string) {
		if _, done := now[old]; !done && free[path] {
			now[old] = path
			delete(free, path)
		}
	}
	// What the commits say comes first, then a path that is still there, and
	// last what the two trees alone show, for a rename made in a merge or
	// where the clone's history is cut off.
	for _, path := range was {
		if next, ok := followed[path]; ok {
			take(path, next)
		}
	}
	for _, path := range was {
		take(path, path)
	}
	if len(now) < len(was) && len(free) > 0 {
		changes, err := r.changes(ctx, nil, from, to)
		if err != nil {
			return Moves{}, err
		}
		for _, c := range changes {
			if c.to != "" {
				take(c.from, c.to)
			}
		}
	}
	m := Moves{Renamed: map[string]string{}, Gone: map[string]bool{}}
	for _, path := range was {
		if next, ok := now[path]; !ok {
			m.Gone[path] = true
		} else if next != path {
			m.Renamed[path] = next
		}
	}
	return m, nil
}

// followed walks from one commit back to where the two histories part, and
// then forward to the other. It answers the files it could follow all the
// way.
func (r *Repo) followed(ctx context.Context, from, to string, was, is []string) (map[string]string, error) {
	out, err := r.git(ctx, nil, "merge-base", from, to)
	base := strings.TrimSpace(string(out))
	if err != nil || base == "" {
		return nil, ctx.Err() // The two share no history here; only their trees can say.
	}
	files := was
	if base != from {
		if files, err = r.Files(ctx, base); err != nil {
			return nil, err
		}
	}
	back, err := r.walk(ctx, base, from, files, was)
	if err != nil {
		return nil, err
	}
	forward, err := r.walk(ctx, base, to, files, is)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for origin, old := range back {
		if next, ok := forward[origin]; ok {
			names[old] = next
		}
	}
	return names, nil
}

// walk follows the files of a commit through each commit after it, up to
// tip. It answers the path each has at tip, by its path at the start.
func (r *Repo) walk(ctx context.Context, start, tip string, files, atTip []string) (map[string]string, error) {
	origin := make(map[string]string, len(files)) // by the path a file has so far
	for _, path := range files {
		origin[path] = path
	}
	if start != tip {
		commits, err := r.git(ctx, nil, "rev-list", "--topo-order", "--reverse", "--no-merges", tip, "^"+start)
		if err != nil {
			return nil, err
		}
		changes, err := r.changes(ctx, commits, "--stdin", "--root")
		if err != nil {
			return nil, err
		}
		for _, c := range changes {
			first, held := origin[c.from]
			delete(origin, c.from)
			if held && c.to != "" {
				origin[c.to] = first
			}
		}
	}
	names := map[string]string{}
	for _, path := range atTip {
		if first, held := origin[path]; held {
			names[first] = path
		}
	}
	return names, nil
}

// change is a file that left its path: for another, or for none.
type change struct{ from, to string }

// changes are the renames and deletions git sees between two trees, or in
// each commit it reads. The limits are given, since git's own come from a
// person's settings. An empty file has nothing to know it by, so it is never
// taken for a renamed one.
func (r *Repo) changes(ctx context.Context, stdin []byte, args ...string) ([]change, error) {
	out, err := r.git(ctx, stdin, append([]string{"diff-tree", "-r", "-z", "--no-commit-id", "--name-status",
		"-M50%", "-l1000", "--no-rename-empty", "--no-relative", "--no-ext-diff", "--diff-filter=RD"}, args...)...)
	if err != nil {
		return nil, err
	}
	var list []change
	rest := fields(out)
	for len(rest) > 0 {
		switch status := rest[0]; {
		case strings.HasPrefix(status, "R") && len(rest) >= 3:
			list = append(list, change{rest[1], rest[2]})
			rest = rest[3:]
		case status == "D" && len(rest) >= 2:
			list = append(list, change{from: rest[1]})
			rest = rest[2:]
		default:
			return nil, fmt.Errorf("git: diff-tree wrote %q", status)
		}
	}
	return list, nil
}
