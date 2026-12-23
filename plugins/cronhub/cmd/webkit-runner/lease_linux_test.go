package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeLeaseServer plays the server side of renewal with the real fence rules: it accepts only the next number,
// answers a repeated (event, number) the same way, and grants a base lease measured from its own clock.
type fakeLeaseServer struct {
	mu        sync.Mutex
	serverNow time.Time
	accepted  int
	events    map[string]int
	requests  []renewRequest
	// fail, when set, answers the request instead (status, problem code); drop reports a processed request whose
	// response was lost, by applying it and then answering 503.
	fail func(n int) (status int, code string)
	drop func(n int) bool
}

func (f *fakeLeaseServer) handle(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if !strings.HasSuffix(req.URL.Path, "/renew") {
			t.Errorf("unexpected operation %s", req.URL.Path)
		}
		var body renewRequest
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requests = append(f.requests, body)
		if f.fail != nil {
			if status, code := f.fail(len(f.requests)); status != 0 {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "status": status})
				return
			}
		}
		if n, seen := f.events[body.EventID]; seen {
			if n != body.RenewalNo {
				w.WriteHeader(http.StatusConflict)
				return
			}
		} else if body.RenewalNo != f.accepted+1 {
			w.WriteHeader(http.StatusConflict)
			return
		} else {
			f.accepted++
			f.events[body.EventID] = body.RenewalNo
		}
		if f.drop != nil && f.drop(len(f.requests)) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"expires_at": f.serverNow.Add(maxLease), "remaining_seconds": int(maxLease / time.Second), "renewal_no": body.RenewalNo})
	}
}

type leaseFixture struct {
	server *fakeLeaseServer
	r      *runner
	now    time.Time
	ref    attemptRef
}

func newLeaseFixture(t *testing.T, skew time.Duration) *leaseFixture {
	t.Helper()
	f := &leaseFixture{server: &fakeLeaseServer{serverNow: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), events: map[string]int{}}}
	f.now = f.server.serverNow.Add(skew)
	f.r = &runner{client: testHTTPS(t, f.server.handle(t)), now: func() time.Time { return f.now }, jitter: func() float64 { return 0 }}
	f.ref = testAttempt(testBinding())
	return f
}

func (f *leaseFixture) advance(d time.Duration) {
	f.now = f.now.Add(d)
	f.server.mu.Lock()
	f.server.serverNow = f.server.serverNow.Add(d)
	f.server.mu.Unlock()
}

func (f *leaseFixture) step(t *testing.T, lr *leaseRenewer) (bool, error) {
	t.Helper()
	return lr.step(t.Context(), func(event string, number int) (lease, error) {
		return f.r.client.renew(t.Context(), f.ref, event, number)
	})
}

func TestLongTaskSurvivesManyRenewalsOnAFakeClock(t *testing.T) {
	f := newLeaseFixture(t, 0)
	lr := newLeaseRenewer(f.r, f.ref, f.now.Add(maxLease))
	// A five-minute task polled every 2 s: nothing is sent before a third of the lease has passed.
	total := 0 * time.Second
	for total < 10*time.Minute {
		f.advance(checkInterval)
		total += checkInterval
		if _, err := f.step(t, lr); err != nil {
			t.Fatalf("after %s: %v", total, err)
		}
	}
	// 600 s with a renewal every maxLease/3 = 40 s.
	if got := len(f.server.requests); got != 14 && got != 15 {
		t.Fatalf("%d renewal requests in 10 minutes, want one per 40 s", got)
	}
	for i, req := range f.server.requests {
		if req.RenewalNo != i+1 || !validUUID(req.EventID) || req.AttemptID != f.ref.AttemptID {
			t.Fatalf("request %d: %+v", i, req)
		}
	}
	if !lr.deadline.After(f.now) {
		t.Fatal("the lease ran out although every renewal succeeded")
	}
}

func TestTransientRenewalErrorsRetryWithTheSameEventInsideTheLease(t *testing.T) {
	f := newLeaseFixture(t, 0)
	// The first two requests fail transiently, the second of them after the server applied it (lost response).
	f.server.fail = func(n int) (int, string) {
		if n == 1 {
			return http.StatusServiceUnavailable, "unavailable"
		}
		return 0, ""
	}
	f.server.drop = func(n int) bool { return n == 2 }
	lr := newLeaseRenewer(f.r, f.ref, f.now.Add(maxLease))
	f.advance(maxLease / renewDivisor)
	if changed, err := f.step(t, lr); changed || err != nil {
		t.Fatalf("first attempt: %v %v", changed, err)
	}
	if !lr.nextTry.Before(lr.deadline.Add(-30 * time.Second)) {
		t.Fatalf("the retry at %s is not inside the lease ending %s", lr.nextTry, lr.deadline)
	}
	f.now = lr.nextTry
	f.advance(0)
	if changed, err := f.step(t, lr); changed || err != nil {
		t.Fatalf("lost response: %v %v", changed, err)
	}
	f.now = lr.nextTry
	if changed, err := f.step(t, lr); !changed || err != nil {
		t.Fatalf("third attempt: %v %v", changed, err)
	}
	reqs := f.server.requests
	if len(reqs) != 3 || reqs[0].EventID != reqs[1].EventID || reqs[1].EventID != reqs[2].EventID || reqs[2].RenewalNo != 1 {
		t.Fatalf("the retries must repeat one event and number: %+v", reqs)
	}
	if f.server.accepted != 1 {
		t.Fatalf("the server counted %d renewals for one number", f.server.accepted)
	}
	// After success the next number uses a new event.
	f.now = lr.nextTry
	if _, err := f.step(t, lr); err != nil || len(f.server.requests) != 4 || f.server.requests[3].EventID == reqs[0].EventID || f.server.requests[3].RenewalNo != 2 {
		t.Fatalf("next renewal: %v %+v", err, f.server.requests)
	}
}

func TestRenewalFailingUntilTheLeaseEndsLosesTheAttempt(t *testing.T) {
	f := newLeaseFixture(t, 0)
	f.server.fail = func(int) (int, string) { return http.StatusBadGateway, "" }
	lr := newLeaseRenewer(f.r, f.ref, f.now.Add(maxLease))
	for i := 0; ; i++ {
		f.advance(time.Second)
		_, err := f.step(t, lr)
		if err != nil {
			if !errors.Is(err, errLeaseLost) {
				t.Fatal(err)
			}
			break
		}
		if i > 200 {
			t.Fatal("the attempt outlived its lease")
		}
	}
	if len(f.server.requests) < 3 {
		t.Fatalf("only %d tries inside the lease", len(f.server.requests))
	}
	// Every retry carried the first number: nothing was skipped or invented.
	for _, req := range f.server.requests {
		if req.RenewalNo != 1 {
			t.Fatalf("number %d", req.RenewalNo)
		}
	}
}

func TestDefinitiveRenewalRefusalLosesTheAttemptImmediately(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{
		{http.StatusConflict, "lease_lost"}, {http.StatusConflict, "lease_expired"}, {http.StatusConflict, "lease_limit_reached"},
		{http.StatusConflict, "lease_revoked"}, {http.StatusConflict, "renewal_out_of_order"}, {http.StatusForbidden, "permission_denied"},
		{http.StatusNotFound, "not_found"}, // a record outside scope: the attempt itself is gone
	} {
		t.Run(tc.code, func(t *testing.T) {
			f := newLeaseFixture(t, 0)
			f.server.fail = func(int) (int, string) { return tc.status, tc.code }
			lr := newLeaseRenewer(f.r, f.ref, f.now.Add(maxLease))
			f.advance(maxLease / renewDivisor)
			_, err := f.step(t, lr)
			if !errors.Is(err, errLeaseLost) || !strings.Contains(err.Error(), tc.code) {
				t.Fatalf("got %v, want lease lost naming %s", err, tc.code)
			}
			if len(f.server.requests) != 1 {
				t.Fatalf("a definitive refusal was retried: %d requests", len(f.server.requests))
			}
		})
	}
}

func TestCredentialProblemIsNotAVerdictOnTheAttempt(t *testing.T) {
	f := newLeaseFixture(t, 0)
	f.server.fail = func(n int) (int, string) {
		if n == 1 {
			return http.StatusUnauthorized, "unauthenticated"
		}
		return 0, ""
	}
	lr := newLeaseRenewer(f.r, f.ref, f.now.Add(maxLease))
	f.advance(maxLease / renewDivisor)
	if _, err := f.step(t, lr); err != nil {
		t.Fatalf("401 must be retried inside the lease: %v", err)
	}
	f.now = lr.nextTry
	if changed, err := f.step(t, lr); !changed || err != nil {
		t.Fatal(changed, err)
	}
}

// The deadline comes from the server's remaining time, measured from before the request, so a runner clock
// minutes away from the server's neither kills a healthy task nor keeps a lost one.
func TestLeaseDeadlineIgnoresClockSkew(t *testing.T) {
	for _, skew := range []time.Duration{-10 * time.Minute, 10 * time.Minute} {
		f := newLeaseFixture(t, skew)
		lr := newLeaseRenewer(f.r, f.ref, f.now.Add(maxLease))
		for i := 0; i < 20; i++ {
			f.advance(maxLease / renewDivisor)
			if _, err := f.step(t, lr); err != nil {
				t.Fatalf("skew %s, renewal %d: %v", skew, i, err)
			}
		}
		if got := lr.deadline.Sub(f.now); got < maxLease-time.Second || got > maxLease {
			t.Fatalf("skew %s: %s of lease left on the runner clock", skew, got)
		}
	}
}

// A server without the renewal route (older release) leaves the attempt on its original lease instead of
// killing every task that runs longer than a third of it.
func TestRenewalAgainstAServerWithoutTheRouteKeepsTheOriginalLease(t *testing.T) {
	f := newLeaseFixture(t, 0)
	f.server.fail = func(int) (int, string) { return http.StatusNotFound, "" }
	lr := newLeaseRenewer(f.r, f.ref, f.now.Add(maxLease))
	f.advance(maxLease / renewDivisor)
	if changed, err := f.step(t, lr); changed || err != nil {
		t.Fatalf("%v %v", changed, err)
	}
	f.advance(maxLease / renewDivisor)
	if _, err := f.step(t, lr); err != nil || len(f.server.requests) != 1 {
		t.Fatalf("an unsupported route must be asked once: %d requests, %v", len(f.server.requests), err)
	}
	f.advance(maxLease)
	if _, err := f.step(t, lr); !errors.Is(err, errLeaseLost) {
		t.Fatalf("the original lease must still end the attempt: %v", err)
	}
}

// With a real process: refused renewal kills the task and reports unknown; accepted renewals keep it
// running until the controller cancels it.
func TestMonitorRenewsTheLeaseAndStopsOnRefusal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		refuse  bool
		status  string
		renewed bool
	}{{"refused", true, "unknown", false}, {"renewed then cancelled", false, "cancelled", true}} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			renewals := 0
			// Every check (one per poll) moves the fake clock one renewal interval ahead of real time, so each poll
			// finds a renewal due and no real waiting is needed; the lease timer derives from the same clock.
			var offset atomic.Int64
			client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
				switch {
				case strings.HasSuffix(req.URL.Path, "/check"):
					offset.Add(int64(maxLease / renewDivisor))
					mu.Lock()
					cancelNow := renewals >= 2
					mu.Unlock()
					_ = json.NewEncoder(w).Encode(map[string]any{"canceled": cancelNow, "expires_at": time.Now().Add(maxLease)})
				case strings.HasSuffix(req.URL.Path, "/renew"):
					if tc.refuse {
						w.WriteHeader(http.StatusConflict)
						return
					}
					mu.Lock()
					renewals++
					mu.Unlock()
					_ = json.NewEncoder(w).Encode(map[string]any{"expires_at": time.Now().Add(maxLease), "remaining_seconds": int(maxLease / time.Second)})
				default:
					w.WriteHeader(http.StatusNoContent) // heartbeat
				}
			})
			firstRenewals := 0
			r := runner{client: client, config: config{LogLimitBytes: 128},
				now:            func() time.Time { return time.Now().Add(time.Duration(offset.Load())) },
				onFirstRenewal: func() { firstRenewals++ },
				runTask: func(ctx context.Context, task task, limit int, patterns []*regexp.Regexp) outcome {
					return execute(ctx, task, nil, limit, patterns)
				}}
			result := r.monitor(t.Context(), task{Executable: "/usr/bin/sleep", Args: []string{"30"}, WorkingDir: "/", TimeoutSeconds: 120}, testAttempt(testBinding()), r.now().Add(maxLease))
			if result.status != tc.status {
				t.Fatalf("status=%s, want %s", result.status, tc.status)
			}
			if tc.renewed != (firstRenewals == 1) {
				t.Fatalf("onFirstRenewal called %d times", firstRenewals)
			}
		})
	}
}

func TestConfigAcceptsTimeoutsUpToTheServerCeiling(t *testing.T) {
	entry := task{ID: "a", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/bin/true", WorkingDir: "/", UID: 1000, GID: 1000, TimeoutSeconds: 3600}
	if err := entry.validate(); err != nil {
		t.Fatalf("one hour: %v", err)
	}
	entry.TimeoutSeconds = 3601
	if err := entry.validate(); err == nil {
		t.Fatal("a timeout beyond the server's maximum attempt duration was accepted")
	}
}

func TestUnknownRetryOutlivesTheOfferOnceTheLeaseWasRenewed(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r := runner{now: func() time.Time { return now }}
	record := attemptRecord{Offer: assignment{ExpiresAt: now.Add(-time.Hour)}}
	plain := r.unknownRetryDeadline(record)
	record.Renewed = true
	renewed := r.unknownRetryDeadline(record)
	if !renewed.After(plain) || renewed.Sub(now) != maxLease+unknownRetryGrace {
		t.Fatalf("plain %s, renewed %s", plain.Sub(now), renewed.Sub(now))
	}
}
