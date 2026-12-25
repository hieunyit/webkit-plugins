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
			ref := testAttempt(testBinding())
			w := newAttemptWorker(ref)
			var renewals atomic.Int32
			client := testHTTPS(t, func(w2 http.ResponseWriter, req *http.Request) {
				if strings.HasSuffix(req.URL.Path, "/check") && tc.refuse {
					// the one check after a refusal: a genuine lease loss, not a cancel
					_ = json.NewEncoder(w2).Encode(map[string]any{"canceled": false, "expires_at": time.Now().Add(maxLease)})
					return
				}
				if !strings.HasSuffix(req.URL.Path, "/renew") {
					t.Errorf("unexpected operation %s", req.URL.Path)
				}
				if tc.refuse {
					w2.WriteHeader(http.StatusConflict)
					return
				}
				if renewals.Add(1) >= 2 {
					w.post(checkVerdict{canceled: true}) // what the checker delivers once the center cancels
				}
				_ = json.NewEncoder(w2).Encode(map[string]any{"expires_at": time.Now().Add(maxLease), "remaining_seconds": int(maxLease / time.Second)})
			})
			// The fake clock moves two seconds with every reading, so renewals fall due without any real waiting; the
			// poll ticker only paces the loop.
			var reads atomic.Int64
			base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			firstRenewals := 0
			r := runner{client: client, config: config{LogLimitBytes: 128}, monitorTick: time.Millisecond,
				now:            func() time.Time { return base.Add(time.Duration(reads.Add(1)) * 2 * time.Second) },
				onFirstRenewal: func() { firstRenewals++ },
				runTask: func(ctx context.Context, task task, limit int, patterns []*regexp.Regexp) outcome {
					return execute(ctx, task, nil, limit, patterns)
				}}
			plan := monitorPlan{leaseExpires: r.now().Add(maxLease), onRenewed: func() { r.onFirstRenewal() }}
			result := r.monitor(t.Context(), task{Executable: "/usr/bin/sleep", Args: []string{"30"}, WorkingDir: "/", TimeoutSeconds: 120}, w, plan)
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
	entry.TimeoutSeconds = int(maxTaskTimeout/time.Second) + 1
	if err := entry.validate(); err == nil {
		t.Fatal("a timeout beyond the platform cap was accepted")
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

// An operator cancel leaves the attempt in cancel_requested: check says canceled while renew is refused with 409
// lease_lost. The renewal falls due on the first poll here, before any check round, so the runner learns of the cancel
// only through the one check it makes after the refusal. Other refusals never consult the check.
func TestRefusedRenewalConfirmedByCheckEndsCancelled(t *testing.T) {
	canceled := func(v bool) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			_ = json.NewEncoder(w).Encode(map[string]any{"canceled": v, "expires_at": time.Now().Add(maxLease)})
		}
	}
	// A server that knows cancel_signal/1 also says whether the cancel was an operator's.
	signal := func(canceled, requested bool) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			_ = json.NewEncoder(w).Encode(map[string]any{"canceled": canceled, "cancel_requested": requested, "expires_at": time.Now().Add(maxLease)})
		}
	}
	for _, tc := range []struct {
		name, code string
		check      func(http.ResponseWriter)
		status     string
		checks     int32
	}{
		// the explicit signal decides, whatever canceled says about revocations and expired leases
		{"cancel_requested true ends cancelled", "lease_lost", signal(true, true), "cancelled", 1},
		{"canceled without cancel_requested (reconciled, revoked or expired) ends unknown", "lease_lost", signal(true, false), "unknown", 1},
		{"cancel_requested false, canceled false ends unknown", "lease_lost", signal(false, false), "unknown", 1},
		{"cancel_requested is not read after lease_revoked", "lease_revoked", signal(true, true), "unknown", 0},
		// an older server sends no cancel_requested: the previous rule (canceled alone) stays
		{"lease_lost, check confirms the cancel", "lease_lost", canceled(true), "cancelled", 1},
		{"lease_lost, check says not canceled", "lease_lost", canceled(false), "unknown", 1},
		{"lease_lost, check fails", "lease_lost", func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) }, "unknown", 1},
		// after lease_expired the server's check also answers canceled: that must not become cancelled
		{"lease_expired is never checked", "lease_expired", canceled(true), "unknown", 0},
		{"lease_revoked is never checked", "lease_revoked", canceled(true), "unknown", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := testAttempt(testBinding())
			w := newAttemptWorker(ref)
			var checks atomic.Int32
			client := testHTTPS(t, func(w2 http.ResponseWriter, req *http.Request) {
				switch {
				case strings.HasSuffix(req.URL.Path, "/renew"):
					w2.WriteHeader(http.StatusConflict)
					_, _ = w2.Write([]byte(`{"code":"` + tc.code + `"}`))
				case strings.HasSuffix(req.URL.Path, "/check"):
					checks.Add(1)
					tc.check(w2)
				default:
					t.Errorf("unexpected operation %s", req.URL.Path)
				}
			})
			var reads atomic.Int64
			base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			r := runner{client: client, config: config{LogLimitBytes: 128}, monitorTick: time.Millisecond,
				now: func() time.Time { return base.Add(time.Duration(reads.Add(1)) * 2 * time.Second) }}
			plan := monitorPlan{leaseExpires: r.now().Add(maxLease), run: func(ctx context.Context) outcome {
				<-ctx.Done()
				return canceledOutcome(ctx)
			}}
			result := r.monitor(t.Context(), task{TimeoutSeconds: 120}, w, plan)
			if result.status != tc.status {
				t.Fatalf("status=%s, want %s", result.status, tc.status)
			}
			if checks.Load() != tc.checks {
				t.Fatalf("%d checks, want %d", checks.Load(), tc.checks)
			}
		})
	}
}

// The local lease deadline passing with no renewal succeeding is a genuine loss: no check is made, even though the
// server would answer canceled for an attempt it already ended.
func TestLocalLeaseExpiryIsNeverChecked(t *testing.T) {
	ref := testAttempt(testBinding())
	w := newAttemptWorker(ref)
	var checks atomic.Int32
	client := testHTTPS(t, func(w2 http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/check") {
			checks.Add(1)
			_ = json.NewEncoder(w2).Encode(map[string]any{"canceled": true, "expires_at": time.Now().Add(maxLease)})
			return
		}
		w2.WriteHeader(http.StatusServiceUnavailable) // renewals never succeed
	})
	var jump atomic.Int64 // added to the clock once the task runs, after the lease timer is armed
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	r := runner{client: client, config: config{LogLimitBytes: 128}, monitorTick: time.Millisecond,
		now: func() time.Time { return base.Add(time.Duration(jump.Load())) }}
	plan := monitorPlan{leaseExpires: r.now().Add(time.Minute), run: func(ctx context.Context) outcome {
		jump.Store(int64(2 * time.Minute))
		<-ctx.Done()
		return canceledOutcome(ctx)
	}}
	result := r.monitor(t.Context(), task{TimeoutSeconds: 120}, w, plan)
	if result.status != "unknown" || checks.Load() != 0 {
		t.Fatalf("status=%s checks=%d, want unknown and none", result.status, checks.Load())
	}
}
