package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMinuteWriterWritesClosedMinutesOnly(t *testing.T) {
	rec := newRecorder()
	base := time.Date(2026, 12, 28, 10, 5, 0, 0, time.UTC)
	add := func(op string, at time.Time, ms float32, status int16) {
		rec.add(op, sample{at: at.UnixMilli(), ms: ms, status: status})
	}
	for i := 1; i <= 100; i++ {
		add("claim", base.Add(time.Duration(i)*100*time.Millisecond), float32(i), 200)
	}
	add("claim", base.Add(5*time.Second), 9, 503)
	add("claim", base.Add(6*time.Second), 0, 0)
	add("claim", base.Add(70*time.Second), 7, 200) // next minute
	path := filepath.Join(t.TempDir(), "m.csv")
	m, err := newMinuteWriter(rec, path)
	if err != nil {
		t.Fatal(err)
	}
	m.flush(base.Add(100*time.Second), false) // 10:05 closed 40 s ago: not yet (needs 45 s)
	if b, _ := os.ReadFile(path); strings.Count(string(b), "\n") != 1 {
		t.Fatalf("minute written too early:\n%s", b)
	}
	m.flush(base.Add(106*time.Second), false)
	b, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[1], "2026-12-28T10:05,claim,102,1,100,0,1,0,0,0,1,") {
		t.Fatalf("unexpected output:\n%s", b)
	}
	m.close() // the open minute is written at the end
	b, _ = os.ReadFile(path)
	if got := strings.Count(string(b), "\n"); got != 3 {
		t.Fatalf("want 3 lines after close, got %d:\n%s", got, b)
	}
}
