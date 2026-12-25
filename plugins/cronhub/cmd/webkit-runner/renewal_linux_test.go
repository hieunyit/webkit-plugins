package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// renewalFixture is a runner holding generation-1 credentials against a fake
// renewal endpoint. respond is called with the 1-based request number and
// returns true when it wrote the response itself; otherwise a valid renewal
// is issued.
type renewalFixture struct {
	r        *runner
	first    credentials
	mu       sync.Mutex
	requests int
	respond  func(n int, w http.ResponseWriter) bool
	// heartbeatStatus answers the credential probe a 401 renewal triggers.
	heartbeatStatus int
	heartbeats      int
	delays          []time.Duration
	onSleep         func()
	onHeartbeat     func()
	// onClaim, when set, makes the server answer a claim with "nothing to do" and report it. A fixture without it
	// stays strict: a claim is an unexpected request.
	onClaim func()
}

func newRenewalFixture(t *testing.T) *renewalFixture {
	t.Helper()
	f := &renewalFixture{heartbeatStatus: http.StatusNoContent}
	b := testBinding()
	ca, caKey := testCA(t)
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		f.mu.Lock()
		f.requests++
		n := f.requests
		respond := f.respond
		f.mu.Unlock()
		if strings.HasSuffix(req.URL.Path, "/heartbeat") {
			f.mu.Lock()
			f.requests--
			f.heartbeats++
			status := f.heartbeatStatus
			f.mu.Unlock()
			if f.onHeartbeat != nil {
				f.onHeartbeat()
			}
			w.WriteHeader(status)
			return
		}
		if f.onClaim != nil && strings.HasSuffix(req.URL.Path, "/claim") {
			f.mu.Lock()
			f.requests--
			f.mu.Unlock()
			f.onClaim()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if req.URL.Path != "/api/v1/auth/machine-renewals" {
			t.Errorf("unexpected path %s", req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if respond != nil && respond(n, w) {
			return
		}
		var request enrollmentRequest
		if err := decodeJSON(req.Body, &request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		block, _ := pem.Decode([]byte(request.CSR))
		csr, err := x509.ParseCertificateRequest(block.Bytes)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		expires := time.Now().Add(24 * time.Hour)
		_ = json.NewEncoder(w).Encode(enrollmentResponse{
			CertificatePEM: signClient(t, ca, caKey, csr.PublicKey, expires),
			Token:          "wkmt_" + strings.Repeat("Q", 43), ExpiresAt: expires, Generation: 2,
			ScopeID: b.ScopeID, Environment: b.Environment,
		})
	})
	state := &stateStore{dir: t.TempDir()}
	f.first = credentials{
		Token: "wkmt_" + strings.Repeat("A", 43), ExpiresAt: time.Now().Add(time.Hour), Generation: 1,
		RunnerID: b.RunnerID, ScopeID: b.ScopeID, Environment: b.Environment,
	}
	f.r = &runner{
		client: client, state: state,
		config: config{Server: client.origin, RunnerID: b.RunnerID, ScopeID: b.ScopeID, Environment: b.Environment},
		jitter: func() float64 { return 0 },
		sleep: func(_ context.Context, d time.Duration) error {
			f.delays = append(f.delays, d)
			if f.onSleep != nil {
				f.onSleep()
			}
			return nil
		},
	}
	return f
}

func (f *renewalFixture) stored(t *testing.T) credentials {
	t.Helper()
	var creds credentials
	data, err := readBounded(mustOpen(t, f.r.state.dir+"/"+credentialFile), maxStateBytes)
	if err != nil || json.Unmarshal(data, &creds) != nil {
		t.Fatal("cannot read stored credentials")
	}
	return creds
}

func TestRenewalRetriesTransientServerErrorThenSucceeds(t *testing.T) {
	f := newRenewalFixture(t)
	f.respond = func(n int, w http.ResponseWriter) bool {
		if n <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	}
	creds, err := f.r.renew(t.Context(), f.first)
	if err != nil || creds.Generation != 2 {
		t.Fatalf("renewal did not recover from transient 503: %v", err)
	}
	if want := []time.Duration{2 * time.Second, 4 * time.Second}; len(f.delays) != 2 || f.delays[0] != want[0] || f.delays[1] != want[1] {
		t.Fatalf("unexpected exponential backoff %v", f.delays)
	}
	if stored := f.stored(t); stored.RenewalPending || stored.Generation != 2 {
		t.Fatal("successful renewal left the recovery marker behind")
	}
}

func TestRenewalRetriesThrottlingAndDialErrors(t *testing.T) {
	f := newRenewalFixture(t)
	good := f.r.client.origin
	f.respond = func(n int, w http.ResponseWriter) bool {
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return true
		}
		return false
	}
	// First attempt reaches the server (429), then the endpoint disappears
	// until the runner sleeps once more, then it returns.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "https://" + listener.Addr().String()
	_ = listener.Close()
	sleeps := 0
	f.onSleep = func() {
		sleeps++
		if sleeps == 1 {
			f.r.client.origin = dead
		} else {
			f.r.client.origin = good
		}
	}
	creds, err := f.r.renew(t.Context(), f.first)
	if err != nil || creds.Generation != 2 || len(f.delays) != 2 {
		t.Fatalf("renewal did not recover from 429 followed by a dial error: %v %v", err, f.delays)
	}
}

func TestRenewalRefusedIsDefinite(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict} {
		f := newRenewalFixture(t)
		f.heartbeatStatus = http.StatusUnauthorized // revoked: the current credential is refused as well
		f.respond = func(_ int, w http.ResponseWriter) bool { w.WriteHeader(status); return true }
		_, err := f.r.renew(t.Context(), f.first)
		if !errors.Is(err, errReenrollRequired) || f.requests != 1 || len(f.delays) != 0 {
			t.Fatalf("status %d: want an immediate re-enrollment requirement, got %v after %d requests", status, err, f.requests)
		}
		stored := f.stored(t)
		if !stored.ReenrollRequired || stored.RenewalPending {
			t.Fatal("definite refusal was not persisted")
		}
		if _, err := newAPIClient(f.r.config, stored); !errors.Is(err, errReenrollRequired) {
			t.Fatalf("restart must report the re-enrollment requirement, got %v", err)
		}
	}
}

func TestRenewalLostResponseThenRefusalIsReportedAsLost(t *testing.T) {
	f := newRenewalFixture(t)
	f.respond = func(n int, w http.ResponseWriter) bool {
		if n == 1 {
			f.mu.Lock()
			f.heartbeatStatus = http.StatusUnauthorized // committed: token_hash replaced in place
			f.mu.Unlock()
			panic(http.ErrAbortHandler) // the server processed the request, the answer never arrives
		}
		w.WriteHeader(http.StatusUnauthorized)
		return true
	}
	_, err := f.r.renew(t.Context(), f.first)
	if !errors.Is(err, errReenrollRequired) || !strings.Contains(err.Error(), "probably lost") {
		t.Fatalf("expected a re-enrollment error explaining the lost response, got %v", err)
	}
}

func TestRenewalDeferredKeepsOldCredentialAndRetriesLater(t *testing.T) {
	f := newRenewalFixture(t)
	f.respond = func(_ int, w http.ResponseWriter) bool { w.WriteHeader(http.StatusServiceUnavailable); return true }
	f.first.ExpiresAt = time.Now().Add(time.Hour)
	got, err := f.r.maybeRenew(t.Context(), f.first)
	if err != nil || got.Generation != 1 || f.requests != renewAttempts || len(f.delays) != renewAttempts-1 {
		t.Fatalf("outage must keep the valid credential: %v, %d requests", err, f.requests)
	}
	if f.r.nextRenew.IsZero() || f.r.renewFailures != 1 {
		t.Fatal("deferred renewal did not schedule a cooldown")
	}
	before := f.requests
	if _, err := f.r.maybeRenew(t.Context(), got); err != nil || f.requests != before {
		t.Fatal("renewal retried before its cooldown elapsed")
	}
	f.r.nextRenew = time.Now().Add(-time.Second)
	f.respond = nil
	got, err = f.r.maybeRenew(t.Context(), got)
	if err != nil || got.Generation != 2 || f.r.renewFailures != 0 {
		t.Fatalf("renewal did not recover after the cooldown: %v", err)
	}
}

func TestRenewalDeferralFailsOnceCredentialExpires(t *testing.T) {
	f := newRenewalFixture(t)
	f.respond = func(_ int, w http.ResponseWriter) bool { w.WriteHeader(http.StatusServiceUnavailable); return true }
	f.first.ExpiresAt = time.Now().Add(-time.Second)
	if _, err := f.r.maybeRenew(t.Context(), f.first); !errors.Is(err, errRenewalDeferred) {
		t.Fatalf("an expired credential cannot be deferred, got %v", err)
	}
}

func TestRestartWithPendingMarkerRenewsWithOldCredential(t *testing.T) {
	f := newRenewalFixture(t)
	pending := f.first
	pending.RenewalPending = true
	// A restart must accept the pending credential rather than refuse it.
	if _, err := newAPIClient(f.r.config, pending); err != nil && !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("pending marker must not reject the old credential: %v", err)
	}
	got, err := f.r.maybeRenew(t.Context(), pending)
	if err != nil || got.Generation != 2 || got.RenewalPending || f.requests != 1 {
		t.Fatalf("restart did not complete the pending renewal: %v", err)
	}
}

func mustOpen(t *testing.T, path string) *os.File {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}

// skewFixture drives maybeRenew with a fake runner clock against a fake server
// that applies the real rule: accept only when expires_at <= serverNow+12h.
type skewFixture struct {
	*renewalFixture
	serverNow time.Time
	runnerNow time.Time
}

func newSkewFixture(t *testing.T, ahead time.Duration) *skewFixture {
	t.Helper()
	f := &skewFixture{renewalFixture: newRenewalFixture(t), serverNow: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	f.runnerNow = f.serverNow.Add(ahead)
	f.r.now = func() time.Time { return f.runnerNow }
	f.first.ExpiresAt = f.serverNow.Add(24 * time.Hour)
	f.respond = func(_ int, w http.ResponseWriter) bool {
		if f.first.ExpiresAt.After(f.serverNow.Add(serverRenewWindow)) {
			w.WriteHeader(http.StatusUnauthorized)
			return true
		}
		return false
	}
	return f
}

// advance moves both clocks by d, keeping the skew.
func (f *skewFixture) advance(d time.Duration) {
	f.serverNow = f.serverNow.Add(d)
	f.runnerNow = f.runnerNow.Add(d)
}

// timeUntilRenewalDue advances the fake clocks to the instant the runner asks
// to renew, without any real waiting.
func (f *skewFixture) advanceToDue(t *testing.T) {
	t.Helper()
	f.advance(f.first.ExpiresAt.Sub(f.runnerNow) - renewBefore)
	if f.first.ExpiresAt.Sub(f.runnerNow) != renewBefore {
		t.Fatal("clock did not reach the renewal window")
	}
}

func TestRenewalMarginToleratesRunnerClockAhead(t *testing.T) {
	if renewBefore != 11*time.Hour || serverRenewWindow-renewBefore != renewSkewMargin {
		t.Fatalf("renewal must start %s before the server window, got %s", renewSkewMargin, renewBefore)
	}
	for _, ahead := range []time.Duration{0, 2 * time.Second, 30 * time.Minute, renewSkewMargin} {
		f := newSkewFixture(t, ahead)
		// Nothing is due earlier than the margin.
		f.advance(f.first.ExpiresAt.Sub(f.runnerNow) - renewBefore - time.Second)
		if got, err := f.r.maybeRenew(t.Context(), f.first); err != nil || got.Generation != 1 || f.requests != 0 {
			t.Fatalf("ahead %s: renewed before the window: %v", ahead, err)
		}
		f.advance(time.Second)
		got, err := f.r.maybeRenew(t.Context(), f.first)
		if err != nil || got.Generation != 2 || f.requests != 1 || f.heartbeats != 0 {
			t.Fatalf("ahead %s: renewal was refused or locked out: %v (requests %d)", ahead, err, f.requests)
		}
		if f.stored(t).ReenrollRequired {
			t.Fatalf("ahead %s: re-enrollment was demanded", ahead)
		}
	}
}

func TestRenewalClockSkewBeyondMarginIsDeferredNotLockedOut(t *testing.T) {
	f := newSkewFixture(t, 2*time.Hour)
	f.advanceToDue(t)
	got, err := f.r.maybeRenew(t.Context(), f.first)
	if err != nil || got.Generation != 1 || f.requests != 1 || f.heartbeats != 1 {
		t.Fatalf("early refusal with a live credential must be deferred: %v (requests %d, probes %d)", err, f.requests, f.heartbeats)
	}
	stored := f.stored(t)
	if stored.ReenrollRequired || stored.RenewalPending || f.r.nextRenew.IsZero() {
		t.Fatal("skew must keep the credential, clear the marker (nothing was committed) and schedule a later retry")
	}
	// Nothing is retried before the cooldown elapses.
	if _, err := f.r.maybeRenew(t.Context(), got); err != nil || f.requests != 1 {
		t.Fatal("renewal retried before its cooldown")
	}
	// Once the server clock reaches its window, the retry succeeds with no operator action.
	f.advance(time.Hour + time.Minute)
	got, err = f.r.maybeRenew(t.Context(), got)
	if err != nil || got.Generation != 2 || f.stored(t).ReenrollRequired {
		t.Fatalf("renewal did not recover after the skew window passed: %v", err)
	}
}

func TestRenewalRevokedCredentialStillRequiresReenroll(t *testing.T) {
	f := newSkewFixture(t, 0)
	f.advanceToDue(t)
	f.heartbeatStatus = http.StatusUnauthorized
	f.respond = func(_ int, w http.ResponseWriter) bool { w.WriteHeader(http.StatusUnauthorized); return true }
	_, err := f.r.maybeRenew(t.Context(), f.first)
	if !errors.Is(err, errReenrollRequired) || f.heartbeats != 1 || !f.stored(t).ReenrollRequired {
		t.Fatalf("a credential refused by the heartbeat is revoked: %v", err)
	}
}

func TestRenewalSkewNeverMasksRevocationOrLostResponses(t *testing.T) {
	t.Run("heartbeat unreachable is not a verdict", func(t *testing.T) {
		f := newSkewFixture(t, 2*time.Hour)
		f.advanceToDue(t)
		f.heartbeatStatus = http.StatusServiceUnavailable
		if got, err := f.r.maybeRenew(t.Context(), f.first); err != nil || got.Generation != 1 || f.stored(t).ReenrollRequired {
			t.Fatalf("a transient probe failure must not lock the runner out: %v", err)
		}
	})
	t.Run("little validity left", func(t *testing.T) {
		f := newSkewFixture(t, 2*time.Hour)
		f.advance(f.first.ExpiresAt.Sub(f.runnerNow) - renewSkewGuard)
		f.respond = func(_ int, w http.ResponseWriter) bool { w.WriteHeader(http.StatusUnauthorized); return true }
		if _, err := f.r.maybeRenew(t.Context(), f.first); !errors.Is(err, errReenrollRequired) || f.heartbeats != 0 {
			t.Fatalf("inside the guard a 401 is final: %v", err)
		}
	})
	// commit models a committed renewal whose response is lost: the server
	// replaced token_hash in place, so the old credential is dead.
	commit := func(f *skewFixture) {
		f.mu.Lock()
		f.heartbeatStatus = http.StatusUnauthorized
		f.mu.Unlock()
	}
	t.Run("committed renewal with lost response", func(t *testing.T) {
		f := newSkewFixture(t, 0)
		f.advanceToDue(t)
		f.respond = func(n int, w http.ResponseWriter) bool {
			if n == 1 {
				commit(f)
				panic(http.ErrAbortHandler)
			}
			w.WriteHeader(http.StatusUnauthorized)
			return true
		}
		_, err := f.r.maybeRenew(t.Context(), f.first)
		if !errors.Is(err, errReenrollRequired) || f.heartbeats != 1 || !strings.Contains(err.Error(), "probably lost") {
			t.Fatalf("committed renewal with a lost response must be a re-enrollment: %v", err)
		}
	})
	t.Run("lost response, nothing committed, then too early", func(t *testing.T) {
		f := newSkewFixture(t, 2*time.Hour)
		f.advanceToDue(t)
		rule := f.respond
		f.respond = func(n int, w http.ResponseWriter) bool {
			if n == 1 {
				panic(http.ErrAbortHandler) // attempt timed out; the server never committed
			}
			if n <= renewAttempts {
				w.WriteHeader(http.StatusServiceUnavailable)
				return true
			}
			return rule(n, w)
		}
		got, err := f.r.maybeRenew(t.Context(), f.first)
		if err != nil || got.Generation != 1 || !f.r.lostSuspect {
			t.Fatalf("outage must defer with a lost-response suspicion: %v", err)
		}
		f.r.nextRenew = time.Time{}
		got, err = f.r.maybeRenew(t.Context(), got)
		if err != nil || got.Generation != 1 || f.heartbeats != 1 || f.stored(t).ReenrollRequired || f.stored(t).RenewalPending || f.r.lostSuspect {
			t.Fatalf("in-process too-early after a timeout must not lock out: %v (probes %d)", err, f.heartbeats)
		}
		f.advance(2*time.Hour + time.Minute)
		f.r.nextRenew = time.Time{}
		if got, err = f.r.maybeRenew(t.Context(), got); err != nil || got.Generation != 2 {
			t.Fatalf("no recovery once the server window opened: %v", err)
		}
	})
	t.Run("restart after too-early deferral", func(t *testing.T) {
		f := newSkewFixture(t, 2*time.Hour)
		f.advanceToDue(t)
		if got, err := f.r.maybeRenew(t.Context(), f.first); err != nil || got.Generation != 1 {
			t.Fatalf("too-early must defer: %v", err)
		}
		// New process: fresh runner state, credentials as persisted.
		restarted := &runner{client: f.r.client, state: f.r.state, config: f.r.config, now: f.r.now, sleep: f.r.sleep, jitter: f.r.jitter}
		stored := f.stored(t)
		f.advance(2*time.Hour + time.Minute)
		got, err := restarted.maybeRenew(t.Context(), stored)
		if err != nil || got.Generation != 2 || f.stored(t).ReenrollRequired {
			t.Fatalf("restart after a too-early deferral must recover: %v", err)
		}
	})
	t.Run("restart with marker, still too early", func(t *testing.T) {
		f := newSkewFixture(t, 2*time.Hour)
		f.advanceToDue(t)
		pending := f.first
		pending.RenewalPending = true // left by a process that died mid-renewal
		got, err := f.r.maybeRenew(t.Context(), pending)
		if err != nil || got.Generation != 1 || got.RenewalPending || f.heartbeats != 1 || f.stored(t).ReenrollRequired || f.stored(t).RenewalPending {
			t.Fatalf("an accepted current credential proves nothing was committed: %v", err)
		}
	})
	t.Run("restart with marker after committed renewal", func(t *testing.T) {
		f := newSkewFixture(t, 0)
		f.advanceToDue(t)
		pending := f.first
		pending.RenewalPending = true
		commit(f)
		f.respond = func(_ int, w http.ResponseWriter) bool { w.WriteHeader(http.StatusUnauthorized); return true }
		if _, err := f.r.maybeRenew(t.Context(), pending); !errors.Is(err, errReenrollRequired) || f.heartbeats != 1 {
			t.Fatalf("a dead current credential after a marker means a committed renewal: %v", err)
		}
	})
	t.Run("lost response then deferral then 401", func(t *testing.T) {
		f := newSkewFixture(t, 0)
		f.advanceToDue(t)
		f.respond = func(n int, w http.ResponseWriter) bool {
			if n == 1 {
				commit(f)
				panic(http.ErrAbortHandler)
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		got, err := f.r.maybeRenew(t.Context(), f.first)
		if err != nil || got.Generation != 1 {
			t.Fatal("outage must defer")
		}
		f.r.nextRenew = time.Time{}
		f.respond = func(_ int, w http.ResponseWriter) bool { w.WriteHeader(http.StatusUnauthorized); return true }
		if _, err := f.r.maybeRenew(t.Context(), got); !errors.Is(err, errReenrollRequired) || f.heartbeats != 1 {
			t.Fatalf("the committed renewal must end in re-enrollment: %v", err)
		}
	})
}
