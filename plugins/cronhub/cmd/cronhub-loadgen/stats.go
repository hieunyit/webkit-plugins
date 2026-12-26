package main

import (
	"sort"
	"sync"
	"time"
)

// sample is one machine or UI request as the client saw it.
type sample struct {
	at     int64 // unix milliseconds when the request was sent
	ms     float32
	status int16  // HTTP status, 0 when no response arrived
	code   string // stable problem code of a non-2xx answer, or "transport"/"timeout"
	ep     uint8  // endpoint (replica) index
}

type recorder struct {
	mu   sync.Mutex
	data map[string][]sample
}

func newRecorder() *recorder { return &recorder{data: map[string][]sample{}} }

func (r *recorder) add(op string, s sample) {
	r.mu.Lock()
	r.data[op] = append(r.data[op], s)
	r.mu.Unlock()
}

func (r *recorder) ops() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.data))
	for k := range r.data {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (r *recorder) get(op string) []sample {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sample(nil), r.data[op]...)
}

// class is the measurement class of a request, decided from the wall clock only.
type class string

const (
	classNormal   class = "normal"
	classBurst    class = "burst"
	classRecovery class = "recovery"
)

type window struct{ from, to time.Time }

// classifier maps an instant to its class: recovery windows (from a replica stop until three minutes after it serves
// again) win over burst windows (the minute of a synchronized tick and the next), everything else is normal.
type classifier struct {
	burstEvery int // minutes between synchronized ticks
	recovery   []window
}

func (c classifier) of(t time.Time) class {
	for _, w := range c.recovery {
		if !t.Before(w.from) && t.Before(w.to) {
			return classRecovery
		}
	}
	if c.burstEvery > 0 {
		m := int(t.UTC().Unix() / 60)
		if m%c.burstEvery == 0 || m%c.burstEvery == 1 {
			return classBurst
		}
	}
	return classNormal
}

type latencySummary struct {
	N      int     `json:"n"`
	P50    float64 `json:"p50_ms"`
	P95    float64 `json:"p95_ms"`
	P99    float64 `json:"p99_ms"`
	P999   float64 `json:"p999_ms"`
	Max    float64 `json:"max_ms"`
	Errors int     `json:"errors"`
}

func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(q*float64(len(sorted))+0.5) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(sorted) {
		i = len(sorted) - 1
	}
	return sorted[i]
}

// summarize measures requests that got an answer (any status) in [from, to); transport failures and timeouts count as
// errors and are not mixed into the latency of served requests (a timeout is 8 s by construction).
func summarize(samples []sample, from, to time.Time, c classifier, want class) latencySummary {
	var ms []float64
	var out latencySummary
	for _, s := range samples {
		t := time.UnixMilli(s.at)
		if t.Before(from) || !t.Before(to) || c.of(t) != want {
			continue
		}
		out.N++
		if s.status == 0 {
			out.Errors++
			continue
		}
		ms = append(ms, float64(s.ms))
	}
	sort.Float64s(ms)
	out.P50, out.P95, out.P99, out.P999 = quantile(ms, .5), quantile(ms, .95), quantile(ms, .99), quantile(ms, .999)
	if len(ms) > 0 {
		out.Max = ms[len(ms)-1]
	}
	return out
}

// codeCounts counts outcomes by "status code" within a window.
func codeCounts(samples []sample, from, to time.Time, c classifier, want class) map[string]int {
	out := map[string]int{}
	for _, s := range samples {
		t := time.UnixMilli(s.at)
		if t.Before(from) || !t.Before(to) || c.of(t) != want {
			continue
		}
		key := "2xx"
		switch {
		case s.status == 0:
			key = s.code
		case s.status >= 300:
			key = itoa(int(s.status))
			if s.code != "" {
				key += " " + s.code
			}
		}
		out[key]++
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// tail returns a copy of the samples of op from index from on and the new length (only the new part is copied).
func (r *recorder) tail(op string, from int) ([]sample, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.data[op]
	if from > len(d) {
		from = len(d)
	}
	return append([]sample(nil), d[from:]...), len(d)
}
