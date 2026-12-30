package read

import (
	"context"
	"encoding/json"
	"path"
	"runtime"
	"strconv"
	"sync"

	"github.com/orchard-suite/caliper/internal/cache"
	"github.com/orchard-suite/caliper/internal/git"
)

// Source is what a reader reads from: the repository, and what the readers
// kept of its files.
type Source struct {
	*git.Repo
	cache *cache.Cache
}

// parse answers what each wanted file of a commit says, by its path. What a
// file says must follow from its text and the end of its name alone, since it
// is kept under those. So a tree costs the reading of the files that are not
// as they were in the tree read before it, edits or not. What is kept is one
// entry for each parser, of the last tree alone, and version goes up when the
// same text would say something else.
func parse[T any](ctx context.Context, from *Source, commit, parser string, version int, want func(path string) bool, say func(path string, text []byte) T) (map[string]T, error) {
	ids, err := from.IDs(ctx, commit)
	if err != nil {
		return nil, err
	}
	key := cache.Key("files", parser, strconv.Itoa(version))
	known := map[string]T{}
	if text, held := from.cache.Get(key); held && json.Unmarshal(text, &known) != nil {
		known = map[string]T{}
	}
	name := func(p string) string { return ids[p] + path.Ext(p) }

	said, kept := map[string]T{}, map[string]T{}
	for p := range ids {
		if want(p) {
			if one, held := known[name(p)]; held {
				said[p], kept[name(p)] = one, one
			}
		}
	}
	fresh := func(p string) bool { _, held := said[p]; return !held && want(p) }
	var unread bool
	for p := range ids {
		if unread = fresh(p); unread {
			break
		}
	}
	if !unread {
		return said, nil
	}
	var (
		busy sync.WaitGroup
		lock sync.Mutex
		read = map[string]T{}
		room = make(chan struct{}, runtime.GOMAXPROCS(0))
	)
	err = from.Contents(ctx, commit, fresh, func(p string, text []byte) error {
		room <- struct{}{}
		busy.Go(func() {
			defer func() { <-room }()
			one := say(p, text)
			lock.Lock()
			defer lock.Unlock()
			read[p] = one
		})
		return nil
	})
	busy.Wait()
	if err != nil {
		return nil, err
	}
	for p, one := range read {
		said[p], kept[name(p)] = one, one
	}
	text, err := json.Marshal(kept)
	if err != nil {
		return nil, err
	}
	from.cache.Put(key, text)
	return said, nil
}
