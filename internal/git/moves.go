package git

import (
	"context"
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
	// last what the two trees alone show, for where the clone's history is
	// cut off.
	for _, path := range was {
		if next, ok := followed[path]; ok {
			take(path, next)
		}
	}
	for _, path := range was {
		take(path, path)
	}
	if len(now) < len(was) && len(free) > 0 {
		changes, err := r.changes(ctx, []string{to + " " + from})
		if err != nil {
			return Moves{}, err
		}
		for _, c := range changes[0] {
			if c.from != "" {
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

// followed walks from each commit back to where the two histories part. It
// answers the files it could follow all the way.
func (r *Repo) followed(ctx context.Context, from, to string, was, is []string) (map[string]string, error) {
	out, err := r.git(ctx, nil, "merge-base", from, to)
	base := strings.TrimSpace(string(out))
	if err != nil || base == "" {
		return nil, ctx.Err() // The two share no history here; only their trees can say.
	}
	files, err := r.Files(ctx, base)
	if err != nil {
		return nil, err
	}
	back, err := r.trace(ctx, from, base, was, nil)
	if err != nil {
		return nil, err
	}
	forward, err := r.trace(ctx, to, base, is, nil)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, path := range files {
		old, held := back.next(path)
		next, still := forward.next(path)
		if _, taken := names[old]; held && still && !taken {
			names[old] = next
		}
	}
	return names, nil
}
