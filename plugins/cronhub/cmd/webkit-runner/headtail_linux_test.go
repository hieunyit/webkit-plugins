package main

import (
	"fmt"
	"strings"
	"testing"
)

func capture(limit int, headTail bool, chunks ...string) *logCapture {
	c := &logCapture{limit: limit, patterns: defaultRedaction, headTail: headTail}
	for _, chunk := range chunks {
		_, _ = c.Write([]byte(chunk))
	}
	c.flush()
	return c
}

func numbered(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %03d\n", i)
	}
	return b.String()
}

func TestTruncationMarkerText(t *testing.T) {
	if !strings.HasPrefix(truncationMarker, "[") || !strings.HasSuffix(truncationMarker, "truncated …]\n") || !strings.Contains(truncationMarker, "… truncated") {
		t.Fatalf("marker %q", truncationMarker)
	}
}

func TestHeadTailKeepsTheFirstAndTheLastLinesWithinTheLimit(t *testing.T) {
	const limit = 200
	c := capture(limit, true, numbered(100))
	out := c.output.String()
	if !c.truncated || len(out) > limit {
		t.Fatalf("truncated=%t len=%d", c.truncated, len(out))
	}
	if strings.Count(out, truncationMarker) != 1 {
		t.Fatalf("one marker expected in %q", out)
	}
	head, tail, _ := strings.Cut(out, truncationMarker)
	if len(head) > limit/2 || !strings.HasPrefix(head, "line 001\n") {
		t.Fatalf("head %q", head)
	}
	if !strings.HasSuffix(tail, "line 100\n") {
		t.Fatalf("tail %q", tail)
	}
	if len(head)+len(truncationMarker)+len(tail) > limit {
		t.Fatalf("head %d + marker + tail %d bytes exceed the limit", len(head), len(tail))
	}
	// Head and tail are runs of whole, consecutive lines taken from the output.
	check := func(part string, step int) {
		lines := strings.Split(strings.TrimSuffix(part, "\n"), "\n")
		var prev int
		for i, l := range lines {
			var n int
			if _, err := fmt.Sscanf(l, "line %d", &n); err != nil {
				t.Fatalf("line %q is not whole", l)
			}
			if i > 0 && n != prev+step {
				t.Fatalf("lines are not consecutive: %d after %d", n, prev)
			}
			prev = n
		}
	}
	check(head, 1)
	check(tail, 1)
	// The head is the full first half: the next line would not have fitted.
	if len(head)+len("line 000\n") <= limit/2 {
		t.Fatalf("head %d bytes leaves room in its half", len(head))
	}
}

func TestHeadTailOfOutputThatFitsIsUnchanged(t *testing.T) {
	for _, in := range []string{"", "one\n", numbered(5), "no newline at the end"} {
		c := capture(1024, true, in)
		if c.output.String() != in || c.truncated {
			t.Fatalf("%q -> %q truncated=%t", in, c.output.String(), c.truncated)
		}
	}
	// One byte more than the limit truncates.
	if c := capture(len(numbered(10))-1, true, numbered(10)); !c.truncated {
		t.Fatal("one byte above the limit")
	}
}

// Output between half the limit and the limit fits, and the earlier behaviour (and the limit's meaning) is that it is
// kept whole. The head and tail capture truncates it as soon as the head half is full.
func TestHeadTailKeepsOutputThatFitsTheLimitWhole(t *testing.T) {
	in := numbered(10) // 90 bytes
	for _, limit := range []int{len(in), len(in) + 1, 200} {
		if c := capture(limit, true, in); c.output.String() != in || c.truncated {
			t.Fatalf("limit %d: %q truncated=%t", limit, c.output.String(), c.truncated)
		}
	}
}

func TestHeadTailNeverExceedsTheLimit(t *testing.T) {
	for _, limit := range []int{64, 101, 257, 1000} {
		for _, lines := range []int{3, 50, 400} {
			var chunks []string
			total := 0
			for i := 1; i <= lines; i++ {
				l := fmt.Sprintf("%d:%s\n", i, strings.Repeat("x", i%37))
				chunks = append(chunks, l)
				total += len(l)
			}
			c := capture(limit, true, chunks...)
			out := c.output.String()
			if len(out) > limit {
				t.Fatalf("limit %d, %d lines: %d bytes", limit, lines, len(out))
			}
			if total <= limit/2 && (c.truncated || out != strings.Join(chunks, "")) {
				t.Fatalf("limit %d, %d lines: output that fits its head half was changed", limit, lines)
			}
			// A last line that fits the tail's room is the last thing kept (a longer one is dropped by design).
			last := fmt.Sprintf("%d:%s\n", lines, strings.Repeat("x", lines%37))
			if c.truncated && len(last) <= limit-limit/2-len(truncationMarker) && !strings.HasSuffix(out, last) {
				t.Fatalf("limit %d, %d lines: the end of the run is missing", limit, lines)
			}
		}
	}
}

func TestHeadTailKeepsAnUnterminatedLastLine(t *testing.T) {
	c := capture(100, true, numbered(30), "final without newline")
	out := c.output.String()
	if !strings.HasSuffix(out, "final without newline") || !strings.Contains(out, truncationMarker) || len(out) > 100 {
		t.Fatalf("%q", out)
	}
}

func TestHeadTailCutsAnOverlongLineAndKeepsCapturing(t *testing.T) {
	// Roomy limit: the line is cut at 16 KiB and the next lines are still captured.
	long := strings.Repeat("A", 20000)
	c := capture(64<<10, true, long+"\n", "after\n")
	out := c.output.String()
	if !c.truncated || strings.Count(out, "A") != 16<<10 || !strings.HasSuffix(out, "after\n") || len(out) > 64<<10 {
		t.Fatalf("truncated=%t As=%d tail=%q", c.truncated, strings.Count(out, "A"), out[max(0, len(out)-10):])
	}
	// The same line arriving in chunks without a newline in between: the rest of the line is skipped, the next line kept.
	c = capture(64<<10, true, strings.Repeat("C", 10000), strings.Repeat("C", 10000), strings.Repeat("C", 10000), "\n", "after\n")
	out = c.output.String()
	if strings.Count(out, "C") != 16<<10 || !strings.HasSuffix(out, "after\n") || !c.truncated {
		t.Fatalf("chunked: Cs=%d %q", strings.Count(out, "C"), out[max(0, len(out)-10):])
	}
	// Small limit: the cut line fits no half and is dropped, the capture goes on with the last lines.
	c = capture(1024, true, strings.Repeat("B", 20000)+"\n", numbered(200))
	out = c.output.String()
	if strings.Contains(out, "B") || !strings.HasSuffix(out, "line 200\n") || len(out) > 1024 {
		t.Fatalf("small limit: %q", out)
	}
	// An over-long line that never ends is cut at the final flush.
	c = capture(64<<10, true, "start\n", strings.Repeat("D", 30000))
	if out = c.output.String(); !strings.HasPrefix(out, "start\n") || strings.Count(out, "D") > 16<<10 || !c.truncated {
		t.Fatalf("unterminated long line: %d Ds", strings.Count(out, "D"))
	}
}

func TestWithoutHeadTailTheCaptureStopsAtTheLimit(t *testing.T) {
	in := numbered(100)
	c := capture(200, false, in)
	out := c.output.String()
	if !c.truncated || len(out) > 200 || !strings.HasPrefix(in, out) || strings.Contains(out, truncationMarker) || strings.Contains(out, "line 100") {
		t.Fatalf("truncated=%t %q", c.truncated, out)
	}
	if len(out) != 198 { // 22 whole lines of 9 bytes; the 23rd would exceed the 200 bytes
		t.Fatalf("kept %d bytes", len(out))
	}
	// Output that fits is untouched.
	if c := capture(1024, false, numbered(5)); c.output.String() != numbered(5) || c.truncated {
		t.Fatal("changed")
	}
	// An over-long line stops the capture (the earlier behaviour): nothing after it is kept.
	c = capture(64<<10, false, "first\n", strings.Repeat("x", 20000)+"\n", "next\n")
	if c.output.String() != "first\n" || !c.truncated {
		t.Fatalf("%q truncated=%t", c.output.String(), c.truncated)
	}
}

func TestHeadTailRedactsBothHalves(t *testing.T) {
	var b strings.Builder
	b.WriteString("password=head-secret\n")
	b.WriteString(numbered(100))
	b.WriteString("token: tail-secret\nwkmt_" + strings.Repeat("A", 43) + "\nBearer abc.def\n")
	c := capture(400, true, b.String())
	out := c.output.String()
	for _, secret := range []string{"head-secret", "tail-secret", "wkmt_", "abc.def"} {
		if strings.Contains(out, secret) {
			t.Fatalf("%q leaked: %q", secret, out)
		}
	}
	if !strings.HasPrefix(out, "[REDACTED]\n") || !strings.Contains(out, truncationMarker) || !strings.HasSuffix(out, "[REDACTED]\n") || len(out) > 400 {
		t.Fatalf("%q", out)
	}
	// A secret split across writes is redacted before it is kept.
	c = capture(1024, true, "pass", "word=split-secret\n", "ok\n")
	if strings.Contains(c.output.String(), "split-secret") {
		t.Fatalf("%q", c.output.String())
	}
}

func TestHeadTailStripsControlCharactersFromBothHalves(t *testing.T) {
	c := capture(120, true, "a\x1b[31mred\x00\n"+numbered(30)+"b\x07ell\n")
	out := c.output.String()
	if strings.ContainsAny(out, "\x1b\x00\x07") {
		t.Fatalf("control characters kept: %q", out)
	}
	if !strings.HasPrefix(out, "a[31mred\n") || !strings.HasSuffix(out, "bell\n") {
		t.Fatalf("%q", out)
	}
}
