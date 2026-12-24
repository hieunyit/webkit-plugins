package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var cacheNow = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

func newTestCache(t *testing.T) *scriptCache {
	t.Helper()
	return newScriptCache(t.TempDir(), func() time.Time { return cacheNow })
}

func TestScriptCachePutGetRoundTrip(t *testing.T) {
	c := newTestCache(t)
	content := []byte("#!/bin/sh\necho hi\n")
	digest := digestHex(content)
	if _, ok := c.get(digest); ok {
		t.Fatal("an empty cache has nothing")
	}
	if err := c.put(digest, content); err != nil {
		t.Fatal(err)
	}
	got, ok := c.get(digest)
	if !ok || string(got) != string(content) {
		t.Fatalf("get: %q %v", got, ok)
	}
	path := filepath.Join(c.dir, digest)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 || !info.Mode().IsRegular() {
		t.Fatalf("entry mode %v %v, want a regular 0600 file", info.Mode(), err)
	}
	if dir, err := os.Stat(c.dir); err != nil || dir.Mode().Perm() != 0o700 {
		t.Fatalf("cache directory mode %v %v", dir.Mode(), err)
	}
	// Putting the same entry again leaves one file and no temporary leftovers.
	if err := c.put(digest, content); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(c.dir)
	if len(entries) != 1 || entries[0].Name() != digest {
		t.Fatalf("directory: %v", entries)
	}
	if filepath.Base(c.dir) != scriptsDir {
		t.Fatalf("the cache lives in <state_dir>/scripts: %s", c.dir)
	}
}

func TestScriptCacheGetRefusesBadDigestNames(t *testing.T) {
	c := newTestCache(t)
	content := []byte("x")
	if err := c.put(digestHex(content), content); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "../scripts/" + digestHex(content), strings.ToUpper(digestHex(content)), digestHex(content)[:63], digestHex(content) + "0", "zz"} {
		if _, ok := c.get(name); ok {
			t.Errorf("get(%q) answered", name)
		}
	}
}

func TestScriptCacheDropsATamperedEntry(t *testing.T) {
	c := newTestCache(t)
	content := []byte("echo safe\n")
	digest := digestHex(content)
	if err := c.put(digest, content); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.dir, digest)
	if err := os.WriteFile(path, []byte("echo evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := c.get(digest); ok || got != nil {
		t.Fatalf("a changed entry was returned: %q", got)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("the tampered file was not removed: %v", err)
	}
	// Same size, one byte different, and the empty file.
	for _, bad := range [][]byte{[]byte("echo safe!\n")[:len(content)], {}} {
		if err := c.put(digest, content); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := c.get(digest); ok {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestScriptCacheDoesNotFollowSymlinks(t *testing.T) {
	c := newTestCache(t)
	content := []byte("echo hi\n")
	digest := digestHex(content)
	outside := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(outside, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(c.dir, digest)); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.get(digest); ok {
		t.Fatal("a symlink in the cache directory was followed")
	}
}

func TestScriptCachePutRefusesAWrongDigest(t *testing.T) {
	c := newTestCache(t)
	if err := c.put(digestHex([]byte("a")), []byte("b")); err == nil {
		t.Fatal("content that does not hash to its digest was stored")
	}
	if err := c.put("nonsense", []byte("b")); err == nil {
		t.Fatal("a malformed digest was stored")
	}
	if entries, _ := os.ReadDir(c.dir); len(entries) != 0 {
		t.Fatalf("nothing may be written: %v", entries)
	}
	var none *scriptCache
	if err := none.put("x", nil); err == nil {
		t.Fatal("no cache, no put")
	}
	if _, ok := none.get(digestHex(nil)); ok {
		t.Fatal("no cache, no get")
	}
	none.evict(nil) // must not panic
}

func TestScriptCacheGetRecordsTheLastUse(t *testing.T) {
	c := newTestCache(t)
	content := []byte("echo hi\n")
	digest := digestHex(content)
	if err := c.put(digest, content); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.dir, digest)
	old := cacheNow.Add(-72 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.get(digest); !ok {
		t.Fatal("get")
	}
	info, _ := os.Stat(path)
	if !info.ModTime().Equal(cacheNow) {
		t.Fatalf("mtime %v, want the injected now %v", info.ModTime(), cacheNow)
	}
}

// cacheEntry creates an entry named like a digest with a (sparse) size and a last-use time.
func cacheEntry(t *testing.T, c *scriptCache, seed string, size int64, used time.Time) string {
	t.Helper()
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	name := digestHex([]byte(seed))
	path := filepath.Join(c.dir, name)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, used, used); err != nil {
		t.Fatal(err)
	}
	return name
}

func (c *scriptCache) has(name string) bool {
	_, err := os.Lstat(filepath.Join(c.dir, name))
	return err == nil
}

func TestScriptCacheEvictsEntriesUnusedForThirtyDays(t *testing.T) {
	c := newTestCache(t)
	stale := cacheEntry(t, c, "stale", 10, cacheNow.Add(-maxScriptCacheAge-time.Second))
	edge := cacheEntry(t, c, "edge", 10, cacheNow.Add(-maxScriptCacheAge))
	fresh := cacheEntry(t, c, "fresh", 10, cacheNow.Add(-24*time.Hour))
	referenced := cacheEntry(t, c, "referenced", 10, cacheNow.Add(-90*24*time.Hour))
	tmp := filepath.Join(c.dir, ".runner-write-123")
	junk := filepath.Join(c.dir, "not-a-digest")
	for _, p := range []string{tmp, junk} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(c.dir, digestHex([]byte("a directory"))), 0o700); err != nil {
		t.Fatal(err)
	}
	c.evict(map[string]bool{referenced: true})
	for name, want := range map[string]bool{stale: false, edge: true, fresh: true, referenced: true} {
		if c.has(name) != want {
			t.Errorf("entry %s: present=%t, want %t", name[:8], c.has(name), want)
		}
	}
	for _, p := range []string{tmp, junk, filepath.Join(c.dir, digestHex([]byte("a directory")))} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s was kept", filepath.Base(p))
		}
	}
	// A missing directory is not an error.
	newTestCache(t).evict(nil)
}

func TestScriptCacheEvictsLeastRecentlyUsedAboveTheLimit(t *testing.T) {
	const mib = 1 << 20
	setup := func(t *testing.T, n int) (*scriptCache, []string) {
		c := newTestCache(t)
		var names []string
		for i := range n { // oldest first, all inside the 30 days
			names = append(names, cacheEntry(t, c, "lru-"+string(rune('a'+i)), 20*mib, cacheNow.Add(-time.Duration(n-i)*time.Hour)))
		}
		return c, names
	}
	present := func(c *scriptCache, names []string) []bool {
		out := make([]bool, len(names))
		for i, n := range names {
			out[i] = c.has(n)
		}
		return out
	}
	eq := func(got, want []bool) bool {
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}
	t.Run("within the limit nothing goes", func(t *testing.T) {
		c, names := setup(t, 3) // 60 MiB
		c.evict(nil)
		if got := present(c, names); !eq(got, []bool{true, true, true}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("the oldest unreferenced entry goes first", func(t *testing.T) {
		c, names := setup(t, 4) // 80 MiB, limit 64
		c.evict(nil)
		if got := present(c, names); !eq(got, []bool{false, true, true, true}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("a referenced entry is kept and the next oldest goes", func(t *testing.T) {
		c, names := setup(t, 4)
		c.evict(map[string]bool{names[0]: true})
		if got := present(c, names); !eq(got, []bool{true, false, true, true}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("several go until it fits", func(t *testing.T) {
		c, names := setup(t, 5) // 100 MiB
		c.evict(map[string]bool{names[1]: true})
		if got := present(c, names); !eq(got, []bool{false, true, false, true, true}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("referenced entries are kept even above the limit", func(t *testing.T) {
		c, names := setup(t, 4)
		refs := map[string]bool{}
		for _, n := range names {
			refs[n] = true
		}
		c.evict(refs)
		if got := present(c, names); !eq(got, []bool{true, true, true, true}) {
			t.Fatalf("%v", got)
		}
	})
	t.Run("using an entry makes it the newest", func(t *testing.T) {
		c, names := setup(t, 4)
		// get re-hashes the content, so rewrite the oldest entry as a real script and use it.
		content := []byte("echo hi\n")
		digest := digestHex(content)
		old := cacheNow.Add(-10 * 24 * time.Hour)
		if err := c.put(digest, content); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(filepath.Join(c.dir, digest), old, old)
		if _, ok := c.get(digest); !ok {
			t.Fatal("get")
		}
		c.evict(nil)
		if c.has(names[0]) || !c.has(digest) {
			t.Fatalf("the oldest sparse entry should go and the freshly used one stay: %v", present(c, names))
		}
	})
}
