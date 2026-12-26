package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"
)

// minuteBucket is the client's view of one operation in one UTC minute.
type minuteBucket struct {
	ms                                            []float32
	transport, s2, s4, s5, c401, c403, c429, c503 int
}

// minuteWriter appends one line per (UTC minute, operation) to latency-by-minute.csv once the minute is closed (45 s
// after its end, requests time out at 8 s), so a long run leaves its per-hour latency and error history on disk while it
// runs and a crash does not lose it. Only the samples added since the last pass are read.
type minuteWriter struct {
	mu      sync.Mutex
	once    sync.Once
	rec     *recorder
	f       *os.File
	bw      *bufio.Writer
	cursor  map[string]int
	buckets map[int64]map[string]*minuteBucket
}

func newMinuteWriter(rec *recorder, path string) (*minuteWriter, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	m := &minuteWriter{rec: rec, f: f, bw: bufio.NewWriter(f), cursor: map[string]int{}, buckets: map[int64]map[string]*minuteBucket{}}
	fmt.Fprintln(m.bw, "minute_utc,op,n,transport_errors,s2xx,s4xx,s5xx,c401,c403,c429,c503,p50_ms,p95_ms,p99_ms,max_ms")
	return m, m.bw.Flush()
}

func (m *minuteWriter) collect() {
	for _, op := range m.rec.ops() {
		samples, n := m.rec.tail(op, m.cursor[op])
		m.cursor[op] = n
		for _, s := range samples {
			min := s.at / 60000
			byOp := m.buckets[min]
			if byOp == nil {
				byOp = map[string]*minuteBucket{}
				m.buckets[min] = byOp
			}
			b := byOp[op]
			if b == nil {
				b = &minuteBucket{}
				byOp[op] = b
			}
			switch {
			case s.status == 0:
				b.transport++
			case s.status < 300:
				b.s2++
				b.ms = append(b.ms, s.ms)
			default:
				b.ms = append(b.ms, s.ms)
				switch {
				case s.status < 500:
					b.s4++
				default:
					b.s5++
				}
				switch s.status {
				case 401:
					b.c401++
				case 403:
					b.c403++
				case 429:
					b.c429++
				case 503:
					b.c503++
				}
			}
		}
	}
}

// flush writes the closed minutes (all of them when final).
func (m *minuteWriter) flush(now time.Time, final bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.collect()
	var done []int64
	for min := range m.buckets {
		if final || time.UnixMilli((min+1)*60000).Add(45*time.Second).Before(now) {
			done = append(done, min)
		}
	}
	sort.Slice(done, func(i, j int) bool { return done[i] < done[j] })
	for _, min := range done {
		ops := make([]string, 0, len(m.buckets[min]))
		for op := range m.buckets[min] {
			ops = append(ops, op)
		}
		sort.Strings(ops)
		for _, op := range ops {
			b := m.buckets[min][op]
			sort.Slice(b.ms, func(i, j int) bool { return b.ms[i] < b.ms[j] })
			q := func(p float64) float64 {
				if len(b.ms) == 0 {
					return 0
				}
				v := make([]float64, len(b.ms))
				for i, x := range b.ms {
					v[i] = float64(x)
				}
				return quantile(v, p)
			}
			mx := 0.0
			if len(b.ms) > 0 {
				mx = float64(b.ms[len(b.ms)-1])
			}
			fmt.Fprintf(m.bw, "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%.1f,%.1f,%.1f,%.1f\n", time.UnixMilli(min*60000).UTC().Format("2006-01-02T15:04"), op,
				b.transport+b.s2+b.s4+b.s5, b.transport, b.s2, b.s4, b.s5, b.c401, b.c403, b.c429, b.c503, q(.5), q(.95), q(.99), mx)
		}
		delete(m.buckets, min)
	}
	_ = m.bw.Flush()
}

func (m *minuteWriter) run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			m.flush(now, false)
		}
	}
}

// close writes the remaining minutes and closes the file; safe to call twice (deferred on early error returns).
func (m *minuteWriter) close() {
	m.once.Do(func() {
		m.flush(time.Now(), true)
		_ = m.f.Close()
	})
}
