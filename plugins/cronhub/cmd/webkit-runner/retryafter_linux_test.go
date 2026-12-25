package main

import (
	"context"
	"encoding/json"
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
	if !r.checkResume.Equal(now.Add(9 * time.Second)) {
		t.Fatalf("resume at %v", r.checkResume)
	}
	r.checkRound(t.Context()) // paused: must return before touching the (nil) client
	now = now.Add(10 * time.Second)
	if r.checksPaused() {
		t.Fatal("the pause must end")
	}
}

func TestCheckPauseSurvivesAClockStepBack(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	r := &runner{jitter: func() float64 { return 1 }, now: func() time.Time { return now }}
	r.pauseChecks(&statusError{status: 503, retryAfter: time.Hour})
	if !r.checksPaused() {
		t.Fatal("paused")
	}
	now = now.Add(-6 * time.Hour) // the wall clock stepped back: the pause would last hours
	if r.checksPaused() {
		t.Fatal("a pause longer than the cap must be dropped, not obeyed")
	}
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

func TestRenewalHonoursRetryAfterButStaysInTheInCallBudget(t *testing.T) {
	f := newRenewalFixture(t)
	f.respond = func(n int, w http.ResponseWriter) bool {
		if n == 1 {
			w.Header().Set("Retry-After", "10")
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	}
	if creds, err := f.r.renew(t.Context(), f.first); err != nil || creds.Generation != 2 {
		t.Fatalf("renewal: %v", err)
	}
	if len(f.delays) != 1 || f.delays[0] != 10*time.Second {
		t.Fatalf("Retry-After 10 must replace the 2 s backoff: %v", f.delays)
	}
	g := newRenewalFixture(t)
	g.respond = func(_ int, w http.ResponseWriter) bool {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	}
	if _, err := g.r.renew(t.Context(), g.first); !errors.Is(err, errRenewalDeferred) {
		t.Fatalf("expected a deferral, got %v", err)
	}
	var total time.Duration
	for _, d := range g.delays {
		total += d
	}
	if total > renewInCallBudget || len(g.delays) != 1 {
		t.Fatalf("in-call waiting %v (%v) exceeds the budget %v", total, g.delays, renewInCallBudget)
	}
}

func TestRunRenewsBeforeTheStartOffsetAndEndsDuringIt(t *testing.T) {
	f := newRenewalFixture(t)
	renewed := make(chan struct{})
	f.respond = func(int, http.ResponseWriter) bool { close(renewed); return false }
	f.r.config.PollSeconds = 5
	f.r.jitter = func() float64 { return 0.99 } // the offset is nearly a whole poll
	f.r.spreadStart = true
	f.r.state = &stateStore{dir: t.TempDir()}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- f.r.run(ctx, f.first) }()
	<-renewed // a credential that is due is renewed before the offset, which starts after it
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.heartbeats != 0 {
		t.Fatalf("no cycle may run during the offset, got %d heartbeats", f.heartbeats)
	}
}

func TestRunStartOffsetEndsOnAWake(t *testing.T) {
	f := newRenewalFixture(t)
	creds := f.first
	creds.ExpiresAt = time.Now().Add(24 * time.Hour) // no renewal is due
	// The idle cycle (heartbeat, then claim) ends with the claim. Cancelling at the heartbeat would race that claim:
	// a cycle already past its context check sends it legitimately, before it could know it was cancelled.
	cycled := make(chan struct{}, 1)
	f.onClaim = func() {
		select {
		case cycled <- struct{}{}:
		default:
		}
	}
	f.r.config.PollSeconds = 3600 // an offset of ~59 minutes: only the wake can end it inside the bound below
	f.r.jitter = func() float64 { return 0.99 }
	f.r.spreadStart = true
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- f.r.run(ctx, creds) }()
	f.r.wakeUp()
	select {
	case <-cycled: // the whole cycle ran without waiting the offset out
	case <-time.After(10 * time.Second):
		t.Fatal("the wake did not end the start offset")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestScriptFetchTransientFailureIsNotAPolicyVerdict(t *testing.T) {
	const content = "echo fetched\n"
	for _, tc := range []struct {
		name   string
		reply  func(call int) (int, string)
		status string // "" = prepared
		delays []time.Duration
	}{
		{"503 with Retry-After then success", func(n int) (int, string) {
			if n == 1 {
				return 503, "3"
			}
			return 200, ""
		}, "", []time.Duration{3 * time.Second}},
		{"still 503 inside the window", func(int) (int, string) { return 503, "5" }, "unknown", []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second}},
		{"429 without a hint", func(int) (int, string) { return 429, "" }, "unknown", nil},
		{"a definite 404 is a refusal", func(int) (int, string) { return 404, "" }, "policy_denied", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScriptRunner(t, nil)
			p, ref := s.plan(content)
			p.script = &ref
			s.cache = newScriptCache(t.TempDir(), time.Now)
			s.jitter = func() float64 { return 0 }
			now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
			s.now = func() time.Time { return now }
			var delays []time.Duration
			s.sleep = func(_ context.Context, d time.Duration) error {
				delays = append(delays, d)
				now = now.Add(d)
				return nil
			}
			var calls int
			s.client = testHTTPS(t, func(w http.ResponseWriter, _ *http.Request) {
				calls++
				status, hint := tc.reply(calls)
				if status == 200 {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(fetched(ref, content))
					return
				}
				if hint != "" {
					w.Header().Set("Retry-After", hint)
				}
				w.WriteHeader(status)
			})
			p.fetchUntil = now.Add(12 * time.Second)
			q, refused := s.prepareManaged(t.Context(), p)
			switch {
			case tc.status == "" && (refused != nil || q.id == ""):
				t.Fatalf("expected a prepared request, got %+v %+v", q, refused)
			case tc.status != "" && (refused == nil || refused.status != tc.status):
				t.Fatalf("expected %s, got %+v", tc.status, refused)
			}
			if len(tc.delays) > 0 && fmt.Sprint(delays) != fmt.Sprint(tc.delays[:min(len(tc.delays), len(delays))]) {
				t.Fatalf("delays %v want prefix of %v", delays, tc.delays)
			}
			for _, d := range delays {
				if now.After(p.fetchUntil) || d > retryAfterCap*2 {
					t.Fatalf("retry went past the window: %v", delays)
				}
			}
		})
	}
}
