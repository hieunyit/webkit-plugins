package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sumHex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestDigestOfAnExecutableIsItsSHA256(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var c digestCache
	if got := c.digest(path); got != sumHex([]byte("#!/bin/sh\nexit 0\n")) {
		t.Fatalf("digest %q", got)
	}
}

// quietCache is a cache whose clock is an hour ahead, so every file under test counts as settled.
func quietCache() *digestCache {
	return &digestCache{clock: func() time.Time { return time.Now().Add(time.Hour) }}
}

// The cache is keyed by (dev, inode, mtime, size, ctime): an unchanged file is read once, and a file replaced by
// rename (a new inode) or with another size is hashed again.
func TestDigestCacheReadsAFileOnlyWhenItsStampChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("aaaa"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := quietCache()
	first := c.digest(path)
	if c.digest(path) != first || c.digest(path) != first || c.reads != 1 {
		t.Fatalf("an unchanged file was read %d times", c.reads)
	}
	if err := os.WriteFile(path, []byte("bbbbb"), 0o755); err != nil { // another size
		t.Fatal(err)
	}
	if got := c.digest(path); got != sumHex([]byte("bbbbb")) || c.reads != 2 {
		t.Fatalf("a resized file kept its digest: %q after %d reads", got, c.reads)
	}
	other := path + ".new"
	if err := os.WriteFile(other, []byte("ccccc"), 0o755); err != nil { // same size, new inode
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	if got := c.digest(path); got != sumHex([]byte("ccccc")) || c.reads != 3 {
		t.Fatalf("a replaced file kept its digest: %q after %d reads", got, c.reads)
	}
}

// A file written a moment ago is never cached: its times may not tell a second write in the same kernel tick, so a
// same-size rewrite with the mtime restored is still seen (the case the ctime in the key is for).
func TestDigestCacheDoesNotTrustAFileThatIsStillChanging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("aaaa"), 0o755); err != nil {
		t.Fatal(err)
	}
	var c digestCache
	c.digest(path)
	info, _ := os.Stat(path)
	if err := os.WriteFile(path, []byte("bbbb"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Time{}, info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got := c.digest(path); got != sumHex([]byte("bbbb")) || c.reads != 0 {
		t.Fatalf("a rewritten file kept its digest: %q, %d cached reads", got, c.reads)
	}
}

func TestDigestRefusesSymlinksNonRegularFilesAndOversizeFiles(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.WriteFile(real, []byte("xxxx"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	c := quietCache()
	if c.digest(link) != "" {
		t.Fatal("a symlink was followed")
	}
	if c.digest(dir) != "" || c.digest(filepath.Join(dir, "missing")) != "" {
		t.Fatal("a directory or a missing file got a digest")
	}
	old := maxDigestBytes
	maxDigestBytes = 3
	defer func() { maxDigestBytes = old }()
	if c.digest(real) != "" {
		t.Fatal("a file over the bound was hashed")
	}
	maxDigestBytes = 4
	if c.digest(real) != sumHex([]byte("xxxx")) {
		t.Fatal("a file at the bound must be hashed")
	}
}

func TestDigestCacheForgetsEntriesThatLeftTheCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	_ = os.WriteFile(path, []byte("a"), 0o755)
	c := quietCache()
	c.digest(path)
	c.keepOnly(map[string]bool{})
	if c.digest(path) == "" || c.reads != 2 {
		t.Fatalf("reads %d", c.reads)
	}
}
