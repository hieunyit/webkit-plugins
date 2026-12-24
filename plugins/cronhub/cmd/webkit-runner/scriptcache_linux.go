package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The script cache (managed-scripts.md 6.6): <state_dir>/scripts/<sha256-hex>, root 0600 in the 0700 state directory,
// at most 64 MiB. Entries are named by their digest and re-hashed at every read, so a tampered or damaged file is
// removed and never run. Entries referenced by a held Local grant or an attempt record are kept; others are evicted
// least recently used first, and any entry unused for 30 days goes.
const (
	scriptsDir        = "scripts"
	maxScriptCache    = 64 << 20
	maxScriptCacheAge = 30 * 24 * time.Hour
)

type scriptCache struct {
	dir string
	mu  sync.Mutex
	now func() time.Time
}

func newScriptCache(stateDir string, now func() time.Time) *scriptCache {
	return &scriptCache{dir: filepath.Join(stateDir, scriptsDir), now: now}
}

func digestHex(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// get returns the verified content of digest, or false. A file whose content does not hash to its name is removed.
func (c *scriptCache) get(digest string) ([]byte, bool) {
	if c == nil || !sha256Hex.MatchString(digest) {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	path := filepath.Join(c.dir, digest)
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false
	}
	content, err := readBounded(file, maxScriptBytes)
	info, statErr := file.Stat()
	file.Close()
	if err != nil || statErr != nil || !info.Mode().IsRegular() || digestHex(content) != digest {
		log.Printf("script cache entry %s is damaged or was changed; removing it (it is never run)", digest)
		_ = os.Remove(path)
		return nil, false
	}
	now := c.now()
	_ = os.Chtimes(path, now, now) // the modification time is the last use, for eviction
	return content, true
}

// put stores content under its digest after checking it.
func (c *scriptCache) put(digest string, content []byte) error {
	if c == nil {
		return errors.New("no script cache")
	}
	if digestHex(content) != digest {
		return errors.New("script content does not match its digest")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.dir, ".runner-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(c.dir, digest)); err != nil {
		return err
	}
	return syncDir(c.dir)
}

// evict removes entries unused for 30 days, then the least recently used unreferenced ones until the cache fits.
func (c *scriptCache) evict(referenced map[string]bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	type entry struct {
		name string
		size int64
		used time.Time
	}
	var list []entry
	var total int64
	now := c.now()
	for _, e := range entries {
		name := e.Name()
		path := filepath.Join(c.dir, name)
		if strings.HasPrefix(name, ".runner-write-") {
			_ = os.Remove(path)
			continue
		}
		info, err := e.Info()
		if err != nil || !sha256Hex.MatchString(name) || !info.Mode().IsRegular() {
			_ = os.Remove(path)
			continue
		}
		if !referenced[name] && now.Sub(info.ModTime()) > maxScriptCacheAge {
			_ = os.Remove(path)
			continue
		}
		total += info.Size()
		list = append(list, entry{name, info.Size(), info.ModTime()})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].used.Before(list[j].used) })
	for _, e := range list {
		if total <= maxScriptCache {
			break
		}
		if referenced[e.name] {
			continue
		}
		if os.Remove(filepath.Join(c.dir, e.name)) == nil {
			total -= e.size
		}
	}
}
