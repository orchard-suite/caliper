package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAnEntryIsAnsweredWholeOrNotAtAll(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	c, key := At(dir), Key("a", "b")
	if _, held := c.Get(key); held {
		t.Fatal("an empty cache answered")
	}
	c.Put(key, []byte("one\ntwo"))
	if got, held := c.Get(key); !held || string(got) != "one\ntwo" {
		t.Fatalf("got %q, %v", got, held)
	}
	path := filepath.Join(dir, key)
	entry, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, damaged := range [][]byte{nil, entry[:len(entry)-1], append(entry, 'x')} {
		if err := os.WriteFile(path, damaged, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, held := c.Get(key); held {
			t.Errorf("a damaged entry answered %q", got)
		}
	}
}

func TestACacheThatCannotBeWrittenIsNoError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c := At(filepath.Join(file, "cache"))
	c.Put(Key("a"), []byte("x"))
	if _, held := c.Get(Key("a")); held {
		t.Error("it answered")
	}
}

func TestKeysDoNotRunTogether(t *testing.T) {
	if Key("ab", "c") == Key("a", "bc") || Key("a") == Key("a", "") {
		t.Error("two keys are one")
	}
}

func TestWhatNobodyReadIsDropped(t *testing.T) {
	dir := t.TempDir()
	At(dir).Put(Key("old"), []byte("x"))
	At(dir).Put(Key("read"), []byte("x"))
	long := time.Now().Add(-2 * keep)
	for _, k := range []string{"old", "read"} {
		if err := os.Chtimes(filepath.Join(dir, Key(k)), long, long); err != nil {
			t.Fatal(err)
		}
	}
	c := At(dir)
	c.Get(Key("read"))
	c.Put(Key("new"), []byte("x"))
	if _, held := c.Get(Key("old")); held {
		t.Error("an entry nobody read is still there")
	}
	for _, k := range []string{"read", "new"} {
		if _, held := c.Get(Key(k)); !held {
			t.Errorf("the entry %q is gone", k)
		}
	}
}
