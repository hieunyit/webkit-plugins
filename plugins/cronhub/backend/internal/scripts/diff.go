package scripts

import (
	"fmt"
	"strings"
)

const (
	diffContext = 3
	// maxEditDistance bounds the Myers search so two unrelated 256 KiB files cannot cost quadratic time or memory
	// (the trace of one run is about D squared ints: 500 keeps the worst case near 0.1 s). Past it the middle is shown as one block replaced, which is
	// still a valid unified diff, only not a minimal one.
	maxEditDistance = 500
)

// DiffResult is a unified diff and its size.
type DiffResult struct {
	Unified   string
	Additions int
	Deletions int
}

type op struct {
	kind byte // ' ', '-', '+'
	text string
}

// noEOLMark ends the last line of text that does not end in a newline, so "x" and "x\n" compare as different
// lines. Content has no NUL (ContentErrors), so the mark cannot occur in a line.
const noEOLMark = "\x00"

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if lines[len(lines)-1] == "" {
		return lines[:len(lines)-1]
	}
	lines[len(lines)-1] += noEOLMark
	return lines
}

// Unified computes the unified diff from a to b with 3 lines of context. Inputs are bounded by MaxContentBytes
// each (the caller reads them from script_versions). Line ends are LF only, enforced on write.
func Unified(fromName, toName, a, b string) DiffResult {
	if a == b {
		return DiffResult{}
	}
	al, bl := splitLines(a), splitLines(b)
	ops := edit(al, bl)
	res := DiffResult{}
	for _, o := range ops {
		switch o.kind {
		case '+':
			res.Additions++
		case '-':
			res.Deletions++
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", fromName, toName)
	// Group changes into hunks with diffContext lines around them.
	type span struct{ from, to int }
	var spans []span
	for i := 0; i < len(ops); i++ {
		if ops[i].kind == ' ' {
			continue
		}
		start := max(i-diffContext, 0)
		j := i
		for j < len(ops) {
			if ops[j].kind != ' ' {
				j++
				continue
			}
			// a run of equal lines: stop if it is longer than two contexts
			k := j
			for k < len(ops) && ops[k].kind == ' ' {
				k++
			}
			if k == len(ops) || k-j > 2*diffContext {
				break
			}
			j = k
		}
		end := min(j+diffContext, len(ops))
		spans = append(spans, span{start, end})
		i = end - 1
	}
	// Line numbers before each op index.
	aPos, bPos := make([]int, len(ops)+1), make([]int, len(ops)+1)
	for i, o := range ops {
		aPos[i+1], bPos[i+1] = aPos[i], bPos[i]
		if o.kind != '+' {
			aPos[i+1]++
		}
		if o.kind != '-' {
			bPos[i+1]++
		}
	}
	for _, sp := range spans {
		aCount, bCount := aPos[sp.to]-aPos[sp.from], bPos[sp.to]-bPos[sp.from]
		aStart, bStart := aPos[sp.from]+1, bPos[sp.from]+1
		if aCount == 0 {
			aStart = aPos[sp.from]
		}
		if bCount == 0 {
			bStart = bPos[sp.from]
		}
		fmt.Fprintf(&sb, "@@ -%s +%s @@\n", rangeText(aStart, aCount), rangeText(bStart, bCount))
		for i := sp.from; i < sp.to; i++ {
			text, noEOL := strings.CutSuffix(ops[i].text, noEOLMark)
			sb.WriteByte(ops[i].kind)
			sb.WriteString(text)
			sb.WriteByte('\n')
			if noEOL {
				sb.WriteString("\\ No newline at end of file\n")
			}
		}
	}
	res.Unified = sb.String()
	return res
}

func rangeText(start, count int) string {
	if count == 1 {
		return fmt.Sprint(start)
	}
	return fmt.Sprintf("%d,%d", start, count)
}

// edit returns the line-level edit script from a to b: common prefix and suffix are cut first, then Myers on
// the middle, bounded by maxEditDistance.
func edit(a, b []string) []op {
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	s := 0
	for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	var ops []op
	for _, l := range a[:p] {
		ops = append(ops, op{' ', l})
	}
	ops = append(ops, myers(a[p:len(a)-s], b[p:len(b)-s])...)
	for _, l := range a[len(a)-s:] {
		ops = append(ops, op{' ', l})
	}
	return ops
}

func replaceAll(a, b []string) []op {
	ops := make([]op, 0, len(a)+len(b))
	for _, l := range a {
		ops = append(ops, op{'-', l})
	}
	for _, l := range b {
		ops = append(ops, op{'+', l})
	}
	return ops
}

func myers(a, b []string) []op {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return replaceAll(a, b)
	}
	maxD := min(n+m, maxEditDistance)
	offset := maxD + 1
	v := make([]int, 2*maxD+3)
	// trace[d] is v after round d, restricted to diagonals -d..d.
	var trace [][]int
	found := -1
search:
	for d := 0; d <= maxD; d++ {
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				snap := make([]int, 2*d+1)
				copy(snap, v[offset-d:offset+d+1])
				trace = append(trace, snap)
				found = d
				break search
			}
		}
		snap := make([]int, 2*d+1)
		copy(snap, v[offset-d:offset+d+1])
		trace = append(trace, snap)
	}
	if found < 0 {
		return replaceAll(a, b)
	}
	// Backtrack from (n, m).
	x, y := n, m
	var rev []op
	at := func(d, k int) int { return trace[d][k+d] }
	for d := found; d > 0; d-- {
		k := x - y
		var prevK int
		if k == -d || (k != d && at(d-1, k-1) < at(d-1, k+1)) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := at(d-1, prevK)
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			rev = append(rev, op{' ', a[x]})
		}
		if x == prevX {
			y--
			rev = append(rev, op{'+', b[y]})
		} else {
			x--
			rev = append(rev, op{'-', a[x]})
		}
	}
	for x > 0 && y > 0 {
		x--
		y--
		rev = append(rev, op{' ', a[x]})
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}
