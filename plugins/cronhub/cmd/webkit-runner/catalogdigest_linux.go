package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"sync"
	"syscall"
	"time"
)

// maxDigestBytes bounds the executable a catalog digest reads. A larger file gets no digest (the entry is still
// advertised, and the center keeps the reference without a digest for it): hashing an unbounded file at every
// heartbeat is not worth an advisory value.
var maxDigestBytes int64 = 256 << 20

// fileStamp identifies a file version without reading it: device, inode, mtime, size and ctime. ctime cannot be set
// by a user, so replacing the file or changing its content through another path changes the stamp even when the mtime
// is restored. This is a cache key, not a security check: the runner's own trust checks (trustedExecutable) stay.
type fileStamp struct {
	dev, ino         uint64
	mtimeSec, mtimeN int64
	ctimeSec, ctimeN int64
	size             int64
}

func stampOf(info os.FileInfo) (fileStamp, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileStamp{}, false
	}
	return fileStamp{dev: uint64(st.Dev), ino: st.Ino, mtimeSec: st.Mtim.Sec, mtimeN: st.Mtim.Nsec,
		ctimeSec: st.Ctim.Sec, ctimeN: st.Ctim.Nsec, size: info.Size()}, true
}

type digestEntry struct {
	stamp fileStamp
	hex   string
}

// digestCache remembers the SHA-256 of each executable by path, valid while its stamp is unchanged. Safe for
// concurrent use; the zero value is ready.
type digestCache struct {
	mu sync.Mutex
	// clock replaces time.Now in tests.
	clock   func() time.Time
	entries map[string]digestEntry
	// reads counts the files actually hashed (tests observe the cache through it).
	reads int
}

// digest returns the lowercase hex SHA-256 of the regular file at path, or "" when it cannot be read within the
// bound. The file is opened with O_NOFOLLOW (a symlink is refused) and every check is made on the open descriptor, so
// the stamp, the size bound and the bytes hashed are those of one file. A file that changes while it is read is not
// cached and gives no digest this time.
func (c *digestCache) digest(path string) string {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxDigestBytes {
		return ""
	}
	stamp, ok := stampOf(info)
	if !ok {
		return ""
	}
	c.mu.Lock()
	if e, hit := c.entries[path]; hit && e.stamp == stamp {
		c.mu.Unlock()
		return e.hex
	}
	c.mu.Unlock()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxDigestBytes+1))
	if err != nil || n != stamp.size {
		return ""
	}
	after, err := f.Stat()
	if err != nil {
		return ""
	}
	if again, ok := stampOf(after); !ok || again != stamp {
		return "" // changed while it was read
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if !c.settled(stamp) {
		return sum
	}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]digestEntry{}
	}
	c.entries[path] = digestEntry{stamp, sum}
	c.reads++
	c.mu.Unlock()
	return sum
}

// keepOnly drops the cached digests of paths that are no longer in the catalog.
func (c *digestCache) keepOnly(paths map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for p := range c.entries {
		if !paths[p] {
			delete(c.entries, p)
		}
	}
}

// racyWindow: a file whose mtime or ctime is younger than this is not cached. File times have the granularity of the
// kernel tick (a few milliseconds), so a second write within the same tick leaves the stamp as it was (the "racy
// git" problem); a file that has been quiet for this long cannot hide such a write.
const racyWindow = 2 * time.Second

func (c *digestCache) settled(s fileStamp) bool {
	now := time.Now()
	if c.clock != nil {
		now = c.clock()
	}
	return now.Sub(time.Unix(s.mtimeSec, s.mtimeN)) >= racyWindow && now.Sub(time.Unix(s.ctimeSec, s.ctimeN)) >= racyWindow
}
