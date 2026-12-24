package main

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		value string
		want  time.Duration
	}{
		{"", 0},
		{"7", 7 * time.Second},
		{" 12 ", 12 * time.Second},
		{"0", 0},
		{"-3", 0},
		{"1.5", 0},
		{"soon", 0},
		{"99999999999999999999", 0},
		{now.Add(20 * time.Second).Format(http.TimeFormat), 20 * time.Second},
		{now.Add(-time.Minute).Format(http.TimeFormat), 0},
		{"Thu, 24 Dec 2026 10:00:45 GMT", 45 * time.Second},
		{fmt.Sprintf("%0100d", 5), 0},
	}
	for _, c := range cases {
		if got := parseRetryAfter(c.value, now); got != c.want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", c.value, got, c.want)
		}
	}
}

func TestRetryAfterDelayIsCappedSpreadAndOnlyFor429And503(t *testing.T) {
	hint := func(status int, d time.Duration) error {
		return fmt.Errorf("wrapped: %w", &statusError{status: status, retryAfter: d})
	}
	zero, one := func() float64 { return 0 }, func() float64 { return 1 }
	if got := retryAfterDelay(hint(503, 10*time.Second), zero); got != 10*time.Second {
		t.Fatalf("503 hint without jitter: %v", got)
	}
	if got := retryAfterDelay(hint(429, 8*time.Second), one); got != 10*time.Second {
		t.Fatalf("spread must add up to %.0f%%: %v", retryAfterSpread*100, got)
	}
	if got, ceiling := retryAfterDelay(hint(503, time.Hour), one), time.Duration(float64(retryAfterCap)*(1+retryAfterSpread)); got != ceiling {
		t.Fatalf("a huge Retry-After must be capped at %v, got %v", ceiling, got)
	}
	for _, err := range []error{hint(500, time.Second), hint(503, 0), errors.New("boom"), &transportError{}, nil} {
		if got := retryAfterDelay(err, one); got != 0 {
			t.Fatalf("%v: no hint expected, got %v", err, got)
		}
	}
}

func TestPollDelayStaysWithinOnePollInterval(t *testing.T) {
	poll := 5 * time.Second
	for _, j := range []float64{0, 0.25, 0.5, 0.999999, 1} {
		got := pollDelay(poll, func() float64 { return j })
		if got > poll || got < time.Duration(float64(poll)*(1-pollJitterFraction)) {
			t.Fatalf("jitter %v: %v outside [%v, %v]", j, got, time.Duration(float64(poll)*(1-pollJitterFraction)), poll)
		}
	}
}

func TestStartOffsetIsUniformWithinThePollInterval(t *testing.T) {
	for _, j := range []float64{0, 0.5, 0.999999} {
		r := &runner{config: config{PollSeconds: 5}, jitter: func() float64 { return j }}
		got := r.startOffset()
		if got < 0 || got >= 5*time.Second || got != time.Duration(j*float64(5*time.Second)) {
			t.Fatalf("jitter %v: offset %v", j, got)
		}
	}
}

func TestRealJitterSpreadsRunnersAcrossThePollInterval(t *testing.T) {
	// Not a statistical test of the generator: the production source must not be constant, or the fleet stays in lockstep.
	r := &runner{config: config{PollSeconds: 5}}
	seen := map[time.Duration]bool{}
	for range 64 {
		d := r.startOffset()
		if d < 0 || d >= 5*time.Second {
			t.Fatalf("offset %v outside the poll interval", d)
		}
		seen[d] = true
	}
	if len(seen) < 32 {
		t.Fatalf("only %d distinct offsets in 64 draws", len(seen))
	}
}

func TestNextDelayHonoursRetryAfterAndKeepsTheBackoff(t *testing.T) {
	r := runner{config: config{PollSeconds: 5}, jitter: func() float64 { return 0 }}
	// A hint above the backoff wins: first failure backs off 5+1 s, the server asked for 20 s.
	if d := r.nextDelay(&statusError{status: 503, retryAfter: 20 * time.Second}); d != 20*time.Second {
		t.Fatalf("Retry-After 20s: %v", d)
	}
	// A hint below the backoff changes nothing: second failure is 5+2 s.
	if d := r.nextDelay(&statusError{status: 429, retryAfter: time.Second}); d != 7*time.Second {
		t.Fatalf("small Retry-After must not shorten the backoff: %v", d)
	}
	// A hint on a status that does not honour it is ignored.
	if d := r.nextDelay(&statusError{status: 500, retryAfter: time.Hour}); d != 5*time.Second+4*time.Second {
		t.Fatalf("500 with Retry-After: %v", d)
	}
	// Capped.
	r.cycleFailures = 0
	r.jitter = func() float64 { return 1 }
	if d, max := r.nextDelay(&statusError{status: 503, retryAfter: time.Hour}), time.Duration(float64(retryAfterCap)*(1+retryAfterSpread)); d > max+5*time.Second {
		t.Fatalf("Retry-After not capped: %v", d)
	}
}

func TestRetryAfterNeverPushesALeaseRenewalPastTheLease(t *testing.T) {
	f := newLeaseFixture(t, 0)
	lr := newLeaseRenewer(f.r, f.ref, f.now.Add(maxLease))
	call := func(string, int) (lease, error) {
		return lease{}, &statusError{status: http.StatusServiceUnavailable, retryAfter: time.Hour}
	}
	f.advance(maxLease / renewDivisor)
	for range 20 {
		if _, err := lr.step(t.Context(), call); err != nil {
			if !errors.Is(err, errLeaseLost) {
				t.Fatal(err)
			}
			break
		}
		left := lr.deadline.Sub(f.now)
		if wait := lr.nextTry.Sub(f.now); wait > left/2 {
			t.Fatalf("next try in %v with %v of the lease left: past half of it", wait, left)
		}
		if !lr.nextTry.Before(lr.deadline) {
			t.Fatalf("next try %v is not before the lease deadline %v", lr.nextTry, lr.deadline)
		}
		f.advance(lr.nextTry.Sub(f.now))
	}
}

func TestRetryAfterLongerThanTheBackoffSpacesRenewalsInsideTheLease(t *testing.T) {
	f := newLeaseFixture(t, 0)
	lr := newLeaseRenewer(f.r, f.ref, f.now.Add(maxLease))
	call := func(string, int) (lease, error) {
		return lease{}, &statusError{status: http.StatusServiceUnavailable, retryAfter: 20 * time.Second}
	}
	f.advance(maxLease / renewDivisor) // 40 s in, 80 s left: half is 40 s
	if _, err := lr.step(t.Context(), call); err != nil {
		t.Fatal(err)
	}
	if wait := lr.nextTry.Sub(f.now); wait != 20*time.Second {
		t.Fatalf("Retry-After 20s with 80s left: next try in %v", wait)
	}
}

func TestCheckRoundPausesAfterRetryAfterAndResumes(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	r := &runner{jitter: func() float64 { return 0 }, now: func() time.Time { return now }}
	if r.pauseChecks(errors.New("boom")) || r.pauseChecks(&statusError{status: 503}) {
		t.Fatal("no hint, no pause")
	}
	if !r.pauseChecks(&statusError{status: 503, retryAfter: 9 * time.Second}) {
		t.Fatal("a 503 with Retry-After must pause the checker")
	}
	if got := time.Unix(0, r.checkResume.Load()); !got.Equal(now.Add(9 * time.Second)) {
		t.Fatalf("resume at %v", got)
	}
	r.checkRound(t.Context()) // paused: must return before touching the (nil) client
}

func TestAPIClientReadsRetryAfterOnly503And429(t *testing.T) {
	for _, c := range []struct {
		status int
		header string
		want   time.Duration
	}{{503, "12", 12 * time.Second}, {429, "3", 3 * time.Second}, {503, "", 0}, {503, "junk", 0}, {500, "9", 0}, {409, "9", 0}} {
		client := testHTTPS(t, func(w http.ResponseWriter, r *http.Request) {
			if c.header != "" {
				w.Header().Set("Retry-After", c.header)
			}
			w.WriteHeader(c.status)
		})
		err := client.heartbeat(t.Context(), nil)
		var status *statusError
		if !errors.As(err, &status) || status.status != c.status || status.retryAfter != c.want {
			t.Errorf("status %d header %q: %+v (%v)", c.status, c.header, status, err)
		}
	}
}
