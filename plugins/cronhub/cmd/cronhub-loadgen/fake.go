package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// The fake runner speaks the real runner wire protocol (plugins/cronhub/cmd/webkit-runner: api_linux.go,
// enroll_linux.go) and keeps its cadence (heartbeat 15 s, claim every poll, check every 2 s while a task "runs",
// lease renewal every third of the lease, 8 s request timeout, capped exponential backoff after a failed cycle).
// That runner is package main, so the few wire structs are repeated here; protocol_test.go pins their JSON shape.
// A fake runner never executes anything: the outcome is simulated.

const (
	protocolVersion   = 1
	requestTimeout    = 8 * time.Second
	heartbeatInterval = 15 * time.Second
	checkInterval     = 2 * time.Second
	renewDivisor      = 3
	maxLease          = 120 * time.Second
	backoffBase       = time.Second
	backoffMax        = 2 * time.Minute
)

var catalogTask = map[string]string{"task_id": "load-echo", "task_version": "1", "policy_id": "load-policy", "policy_version": "1"}

type profile int

const (
	profFast profile = iota
	profSlow
	profDrop
)

func (p profile) String() string { return [...]string{"fast", "slow", "drop"}[p] }

type attemptRef struct {
	ProtocolVersion int    `json:"protocol_version"`
	RunnerID        string `json:"runner_id"`
	ScopeID         string `json:"scope_id"`
	Environment     string `json:"environment"`
	ExecutionID     string `json:"execution_id"`
	TargetID        string `json:"target_id"`
	AttemptID       string `json:"attempt_id"`
	RevisionID      string `json:"revision_id"`
}

type binding struct {
	ProtocolVersion int    `json:"protocol_version"`
	RunnerID        string `json:"runner_id"`
	ScopeID         string `json:"scope_id"`
	Environment     string `json:"environment"`
}

type assignment struct {
	attemptRef
	TaskID        string    `json:"task_id"`
	TaskVersion   string    `json:"task_version"`
	PolicyID      string    `json:"policy_id"`
	PolicyVersion string    `json:"policy_version"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type leaseReply struct {
	Canceled         *bool     `json:"canceled"`
	ExpiresAt        time.Time `json:"expires_at"`
	RemainingSeconds *int      `json:"remaining_seconds,omitempty"`
	RenewalNo        int       `json:"renewal_no,omitempty"`
}

// world is what every fake runner shares: configuration, the sample recorder and the cross-checks that only the
// client can make (it knows what it was offered and what it started).
type world struct {
	rec       *recorder
	endpoints []string
	caFile    string
	poll      time.Duration
	// runnerJitter: poll jitter and Retry-After, as the real runner does (flag -runner-jitter).
	runnerJitter bool
	dropFor      time.Duration
	slowMin      time.Duration
	slowMax      time.Duration

	mu        sync.Mutex
	owner     map[string]string // attempt id -> runner that first received it
	started   map[string]int    // attempt id -> times a runner started (executed) it
	targets   map[string]int    // target id -> times started
	dropIDs   map[string]bool   // attempts a host abandoned (they must end unknown)
	recent    []attemptRef      // ring of recent offers for the cross-host probe
	recentPos int

	claims, offers, executed, reported    atomic.Int64
	drops, rejectedResults, replays       atomic.Int64
	violations                            atomic.Int64
	violationLog                          []string
	probes, probesRefused, probesAccepted atomic.Int64
	resultByStatus                        sync.Map // status -> *atomic.Int64
	enrolled, requestsSent, backoffs      atomic.Int64
	// credential renewal (renew.go): renewBefore is how long before expiry a runner starts renewing (the real runner:
	// 11 h with a 24 h credential); renewTestAfter > 0 makes every credential due that long after its enrollment
	// (test aid, see the flag -renew-test-after).
	renewBefore, renewTestAfter  time.Duration
	credRenewed, credRenewFailed atomic.Int64
	renewMu                      sync.Mutex
	renewLog                     []renewalEvent
	failovers                    atomic.Int64
	stopped                      atomic.Bool
}

func (w *world) violate(format string, a ...any) {
	w.violations.Add(1)
	w.mu.Lock()
	if len(w.violationLog) < 50 {
		w.violationLog = append(w.violationLog, fmt.Sprintf(format, a...))
	}
	w.mu.Unlock()
}

func (w *world) countResult(status string) {
	v, _ := w.resultByStatus.LoadOrStore(status, new(atomic.Int64))
	v.(*atomic.Int64).Add(1)
}

type fakeRunner struct {
	w      *world
	idx    int
	prof   profile
	id     string
	scope  string
	env    string
	token  string
	bearer string
	// credMu guards client and bearer: renewCredential swaps the pair while the prober goroutine posts as this runner.
	credMu sync.RWMutex
	client *http.Client
	ep     int
	// home is the endpoint this runner is spread to; after homeRetryAfter answered requests on a fallback it tries home again.
	home       int
	fallbackOK int
	rng        *mrand.Rand

	nextHeartbeat time.Time
	failures      int
	// machine credential state (renew.go)
	credExpires   time.Time
	generation    int
	nextRenew     time.Time
	renewFailures int
	renewed       int
	// pending is a finished attempt whose result was not accepted yet (the runner's spool entry).
	pending *resultReport
}

type resultReport struct {
	attemptRef
	EventID      string `json:"event_id"`
	Status       string `json:"status"`
	ExitCode     *int   `json:"exit_code,omitempty"`
	Log          string `json:"log"`
	LogTruncated bool   `json:"log_truncated"`
}

func newFake(w *world, idx int, prof profile, id, scope, env, enrollToken string) *fakeRunner {
	return &fakeRunner{w: w, idx: idx, prof: prof, id: id, scope: scope, env: env, token: enrollToken,
		ep: idx % len(w.endpoints), home: idx % len(w.endpoints), rng: mrand.New(mrand.NewPCG(uint64(idx)+1, 0x9e3779b97f4a7c15))}
}

// creds returns the current client (certificate) and bearer token as one consistent pair.
func (r *fakeRunner) creds() (*http.Client, string) {
	r.credMu.RLock()
	defer r.credMu.RUnlock()
	return r.client, r.bearer
}

// setCreds replaces the pair and returns the old client.
func (r *fakeRunner) setCreds(c *http.Client, bearer string) *http.Client {
	r.credMu.Lock()
	defer r.credMu.Unlock()
	old := r.client
	r.client, r.bearer = c, bearer
	return old
}

func (r *fakeRunner) binding() binding {
	return binding{protocolVersion, r.id, r.scope, r.env}
}

type callError struct {
	status int
	code   string
	err    error
	// retryAfter is the Retry-After of a 429 or 503 (seconds or HTTP-date), zero when absent.
	retryAfter time.Duration
}

func (e *callError) Error() string {
	if e.err != nil {
		return e.code + ": " + e.err.Error()
	}
	return fmt.Sprintf("status %d %s", e.status, e.code)
}

func (e *callError) retryable() bool {
	return e.status == 0 || e.status == 408 || e.status == 429 || e.status >= 500
}

// rejected: a complete 4xx other than 401/408/429, the server's verdict on the attempt.
func (e *callError) rejected() bool {
	return e.status >= 400 && e.status < 500 && e.status != 401 && e.status != 408 && e.status != 429
}

// post sends one protocol request, records the sample and, after a transport failure, switches to the next replica
// (what a health-checked load balancer in front of the replicas does for the real runner).
func (r *fakeRunner) post(ctx context.Context, op, path string, payload, out any, accepted ...int) (int, *callError) {
	client, bearer := r.creds()
	return r.postWith(ctx, client, op, path, bearer, payload, out, accepted...)
}

// homeRetryAfter is the number of answered requests on a fallback replica after which a runner tries its home replica
// again, like a health-checked load balancer that puts a recovered backend back into rotation. Counting requests keeps
// it deterministic and independent of the clock, and the fleet stays spread by home = idx % replicas.
const homeRetryAfter = 20

// noteAnswered records that endpoint ep answered; after homeRetryAfter answers on a fallback the runner moves home.
// A failed attempt on home moves it on again (postWith) and the count starts over.
func (r *fakeRunner) noteAnswered(ep int) {
	if r.ep != r.home && ep == r.ep {
		r.fallbackOK++
		if r.fallbackOK >= homeRetryAfter {
			r.ep = r.home
			r.fallbackOK = 0
			if c, _ := r.creds(); c != nil {
				c.CloseIdleConnections()
			}
		}
	}
}

func (r *fakeRunner) postWith(ctx context.Context, client *http.Client, op, path, bearer string, payload, out any, accepted ...int) (int, *callError) {
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return 0, &callError{code: "encode", err: err}
	}
	ep := r.ep
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.w.endpoints[ep]+path, &body)
	if err != nil {
		return 0, &callError{code: "request", err: err}
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	start := time.Now()
	resp, err := client.Do(req)
	ms := float32(time.Since(start).Microseconds()) / 1000
	r.w.requestsSent.Add(1)
	if err != nil {
		if ctx.Err() != nil {
			return 0, &callError{code: "canceled", err: ctx.Err()}
		}
		code := "transport"
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			code = "timeout"
		}
		r.w.rec.add(op, sample{at: start.UnixMilli(), ms: ms, status: 0, code: code, ep: uint8(ep)})
		if len(r.w.endpoints) > 1 {
			r.ep = (r.ep + 1) % len(r.w.endpoints)
			r.fallbackOK = 0
			r.w.failovers.Add(1)
			client.CloseIdleConnections()
		}
		return 0, &callError{code: code, err: err}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	code := ""
	if resp.StatusCode >= 300 {
		var p struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(data, &p)
		code = p.Code
	}
	r.w.rec.add(op, sample{at: start.UnixMilli(), ms: ms, status: int16(resp.StatusCode), code: code, ep: uint8(ep)})
	r.noteAnswered(ep)
	for _, a := range accepted {
		if resp.StatusCode == a {
			if out != nil && a != http.StatusNoContent {
				if err := json.Unmarshal(data, out); err != nil {
					return a, &callError{status: a, code: "body", err: err}
				}
			}
			return a, nil
		}
	}
	failure := &callError{status: resp.StatusCode, code: code}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		failure.retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	}
	return resp.StatusCode, failure
}

// The three functions below are the burst smoothing of cmd/webkit-runner (retry_linux.go) in the same numbers; the
// runner is package main, so they are repeated here. With -runner-jitter=false the fleet polls on a fixed interval and
// ignores Retry-After, which is what the runner did before, for a like-for-like comparison.
const (
	runnerPollJitter   = 0.2
	retryAfterCap      = 30 * time.Second
	retryAfterSpread   = 0.25
	retryAfterMaxBytes = 64
)

// runnerPollDelay is one poll interval shortened by up to runnerPollJitter, never longer than the interval.
func runnerPollDelay(poll time.Duration, u float64) time.Duration {
	return poll - time.Duration(float64(poll)*runnerPollJitter*u)
}

// parseRetryAfter reads whole seconds or an HTTP-date relative to now; invalid, negative or past is zero.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > retryAfterMaxBytes {
		return 0
	}
	if secs, err := strconv.ParseUint(v, 10, 31); err == nil {
		return time.Duration(secs) * time.Second
	}
	if at, err := http.ParseTime(v); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

// retryAfterWait caps the hint at retryAfterCap and spreads it by up to retryAfterSpread.
func retryAfterWait(hint time.Duration, u float64) time.Duration {
	if hint <= 0 {
		return 0
	}
	d := min(hint, retryAfterCap)
	return d + time.Duration(float64(d)*retryAfterSpread*u)
}

func (r *fakeRunner) runnerPath() string { return "/api/v1/cronhub/runners/" + r.id }

func (r *fakeRunner) attemptPath(ref attemptRef, op string) string {
	return r.runnerPath() + "/attempts/" + ref.AttemptID + "/" + op
}

// enroll performs the real machine-auth enrollment: a P-256 key generated here, a CSR with CN=runner id, a one-use
// wken_ token, and mTLS from then on.
func (r *fakeRunner) enroll(ctx context.Context, caFile string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: r.id}}, key)
	if err != nil {
		return err
	}
	anon, err := tlsClient(caFile, requestTimeout)
	if err != nil {
		return err
	}
	defer anon.CloseIdleConnections()
	var resp struct {
		CertificatePEM string    `json:"certificate_pem"`
		Token          string    `json:"token"`
		ExpiresAt      time.Time `json:"expires_at"`
		Generation     int       `json:"generation"`
		ScopeID        string    `json:"scope_id"`
		Env            string    `json:"env"`
	}
	req := map[string]string{"plugin_id": "cronhub", "runner_id": r.id,
		"csr_pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr}))}
	_, cerr := r.postWith(ctx, anon, "enroll", "/api/v1/auth/machine-enrollments", r.token, req, &resp, http.StatusOK)
	if cerr != nil {
		return fmt.Errorf("enroll %s: %w", r.id, cerr)
	}
	if resp.ScopeID != r.scope || resp.Env != r.env || resp.Generation < 1 {
		return fmt.Errorf("enroll %s: unexpected binding in the answer", r.id)
	}
	cert, err := tls.X509KeyPair([]byte(resp.CertificatePEM), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	if err != nil {
		return err
	}
	c, err := tlsClient(r.w.caFile, requestTimeout, cert)
	if err != nil {
		return err
	}
	tr := c.Transport.(*http.Transport)
	tr.MaxIdleConnsPerHost = 1
	tr.IdleConnTimeout = 30 * time.Second
	r.setCreds(c, resp.Token)
	r.token = ""
	r.credExpires, r.generation = resp.ExpiresAt, resp.Generation
	r.scheduleRenewal(time.Now())
	r.w.enrolled.Add(1)
	return nil
}

// heartbeatBody is the heartbeat of a current runner: the catalog, the capabilities every runner always sends (the
// server's protocol floor refuses a heartbeat without them, 422 runner_protocol_too_old) and a profile. The fake
// runner never owns a Local schedule, so it does not advertise local_schedule/1 and the Local ones are not required.
func heartbeatBody(b binding, tasks []map[string]string) any {
	return struct {
		binding
		Tasks        []map[string]string `json:"tasks"`
		Capabilities []string            `json:"capabilities"`
		Profile      map[string]any      `json:"profile"`
	}{b, tasks, []string{"slots/1", "long_run/1", "cancel_signal/1", "catalog_root/1", "catalog_digest/1", "root_withheld/1"}, map[string]any{}}
}

func (r *fakeRunner) heartbeat(ctx context.Context) *callError {
	body := heartbeatBody(r.binding(), []map[string]string{catalogTask})
	_, err := r.post(ctx, "heartbeat", r.runnerPath()+"/heartbeat", body, nil, http.StatusNoContent)
	if err == nil {
		r.nextHeartbeat = time.Now().Add(heartbeatInterval)
	}
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// run is the runner main loop. The first cycle is delayed by a random part of the poll interval so the fleet is not
// phase-locked (real machines start independently).
func (r *fakeRunner) run(ctx context.Context) {
	if !sleepCtx(ctx, time.Duration(r.rng.Float64()*float64(r.w.poll))) {
		return
	}
	for ctx.Err() == nil {
		err := r.cycle(ctx)
		delay := r.w.poll
		if r.w.runnerJitter {
			delay = runnerPollDelay(delay, r.rng.Float64())
		}
		if err != nil && err.retryable() {
			delay = r.w.poll
			r.failures++
			r.w.backoffs.Add(1)
			d := backoffMax
			if r.failures-1 < 30 && backoffBase<<(r.failures-1) < backoffMax {
				d = backoffBase << (r.failures - 1)
			}
			delay += d - time.Duration(float64(d/2)*r.rng.Float64())
			if r.w.runnerJitter {
				delay = max(delay, retryAfterWait(err.retryAfter, r.rng.Float64()))
			}
		} else {
			r.failures = 0
		}
		if !sleepCtx(ctx, delay) {
			return
		}
	}
}

func (r *fakeRunner) cycle(ctx context.Context) *callError {
	if !r.nextRenew.IsZero() && time.Now().After(r.nextRenew) {
		r.renewCredential(ctx) // a failure is retried later; the old credential is still valid
	}
	if time.Now().After(r.nextHeartbeat) {
		if err := r.heartbeat(ctx); err != nil {
			return err
		}
	}
	if r.pending == nil {
		var offer assignment
		status, err := r.post(ctx, "claim", r.runnerPath()+"/claim", r.binding(), &offer, http.StatusOK, http.StatusNoContent)
		if err != nil {
			return err
		}
		if status == http.StatusNoContent {
			return nil
		}
		r.w.offers.Add(1)
		if !r.accept(offer) {
			return nil
		}
		res := r.execute(ctx, offer)
		if ctx.Err() != nil {
			return nil
		}
		eventID := uuid.NewString()
		r.pending = &resultReport{attemptRef: offer.attemptRef, EventID: eventID, Status: res.status, ExitCode: res.exit, Log: res.log}
	}
	rep := *r.pending
	if _, err := r.post(ctx, "result", r.attemptPath(rep.attemptRef, "result"), rep, nil, http.StatusNoContent); err != nil {
		if err.rejected() {
			// The server will never accept it (a late result for an attempt it already closed): the real runner
			// retires the spool entry and keeps an audit copy.
			r.w.rejectedResults.Add(1)
			r.pending = nil
			return nil
		}
		if err.status == http.StatusConflict {
			return nil
		}
		return err
	}
	r.w.reported.Add(1)
	r.w.countResult(rep.Status)
	r.pending = nil
	return nil
}

// accept applies the checks only the client can make before it "runs" an offer.
func (r *fakeRunner) accept(a assignment) bool {
	r.w.claims.Add(1)
	if a.RunnerID != r.id || a.ScopeID != r.scope || a.Environment != r.env {
		r.w.violate("runner %s was offered an attempt addressed to %s", r.id, a.RunnerID)
		return false
	}
	r.w.mu.Lock()
	defer r.w.mu.Unlock()
	if o, ok := r.w.owner[a.AttemptID]; ok && o != r.id {
		r.w.violate("attempt %s offered to two runners (%s, %s)", a.AttemptID, o, r.id)
	}
	r.w.owner[a.AttemptID] = r.id
	if len(r.w.recent) < 256 {
		r.w.recent = append(r.w.recent, a.attemptRef)
	} else {
		r.w.recent[r.w.recentPos%256] = a.attemptRef
		r.w.recentPos++
	}
	return true
}

type outcome struct {
	status string
	exit   *int
	log    string
}

// execute is the simulated task: start (the lease), a profile dependent duration with the same check and renewal
// cadence as the real runner, then an outcome. Nothing is run.
func (r *fakeRunner) execute(ctx context.Context, a assignment) outcome {
	startEvent := uuid.NewString()
	var lease leaseReply
	if _, err := r.post(ctx, "start", r.attemptPath(a.attemptRef, "start"), struct {
		attemptRef
		EventID string `json:"event_id"`
	}{a.attemptRef, startEvent}, &lease, http.StatusOK); err != nil || lease.Canceled == nil {
		return outcome{status: "unknown"}
	}
	if *lease.Canceled {
		return outcome{status: "cancelled"}
	}
	// The simulated execution happens now; count it, a second start of the same attempt or target is a duplicate.
	r.w.executed.Add(1)
	r.w.mu.Lock()
	r.w.started[a.AttemptID]++
	r.w.targets[a.TargetID]++
	dupA, dupT := r.w.started[a.AttemptID], r.w.targets[a.TargetID]
	r.w.mu.Unlock()
	if dupA > 1 || dupT > 1 {
		r.w.violate("attempt %s / target %s started %d/%d times", a.AttemptID, a.TargetID, dupA, dupT)
	}

	now := time.Now()
	deadline := now.Add(maxLease)
	if lease.ExpiresAt.Before(deadline) && !lease.ExpiresAt.IsZero() {
		deadline = lease.ExpiresAt
	}
	nextRenew := now.Add(deadline.Sub(now) / renewDivisor)
	number, renewEvent := 0, ""

	var runFor time.Duration
	dropping := false
	switch r.prof {
	case profSlow:
		runFor = r.w.slowMin + time.Duration(r.rng.Float64()*float64(r.w.slowMax-r.w.slowMin))
	case profDrop:
		runFor = time.Duration(1+r.rng.Float64()*2) * time.Second
		dropping = r.rng.Float64() < 0.3
	default:
		runFor = 500*time.Millisecond + time.Duration(r.rng.Float64()*float64(2500*time.Millisecond))
	}
	if dropping {
		// The connection drops mid-run: the host goes silent past the lease, exactly like a crashed or partitioned
		// machine; afterwards it reconnects and can only say it does not know what happened.
		r.w.drops.Add(1)
		r.w.mu.Lock()
		r.w.dropIDs[a.AttemptID] = true
		r.w.mu.Unlock()
		if !sleepCtx(ctx, r.w.dropFor) {
			return outcome{status: "unknown"}
		}
		return outcome{status: "unknown"}
	}
	finish := time.Now().Add(runFor)
	tick := time.NewTicker(checkInterval)
	defer tick.Stop()
	for time.Now().Before(finish) {
		wait := time.Until(finish)
		if wait > checkInterval {
			wait = checkInterval
		}
		if !sleepCtx(ctx, wait) {
			return outcome{status: "unknown"}
		}
		if !time.Now().Before(finish) {
			break
		}
		var chk leaseReply
		if _, err := r.post(ctx, "check", r.attemptPath(a.attemptRef, "check"), a.attemptRef, &chk, http.StatusOK); err != nil {
			if err.rejected() {
				return outcome{status: "unknown"}
			}
			continue
		}
		if chk.Canceled != nil && *chk.Canceled {
			return outcome{status: "cancelled"}
		}
		if !time.Now().Before(nextRenew) {
			if renewEvent == "" {
				renewEvent = uuid.NewString()
			}
			var granted leaseReply
			sent := time.Now()
			if _, err := r.post(ctx, "renew", r.attemptPath(a.attemptRef, "renew"), struct {
				attemptRef
				EventID   string `json:"event_id"`
				RenewalNo int    `json:"renewal_no"`
			}{a.attemptRef, renewEvent, number + 1}, &granted, http.StatusOK); err == nil && granted.RemainingSeconds != nil {
				deadline = sent.Add(time.Duration(*granted.RemainingSeconds) * time.Second)
				nextRenew = sent.Add(deadline.Sub(sent) / renewDivisor)
				number++
				renewEvent = ""
			} else if err != nil && err.rejected() {
				return outcome{status: "unknown"}
			}
		}
		if time.Now().After(r.nextHeartbeat) {
			_ = r.heartbeat(ctx)
		}
		if time.Now().After(deadline) {
			return outcome{status: "unknown"}
		}
	}
	if r.rng.Float64() < 0.08 {
		one := 1
		return outcome{status: "failed", exit: &one, log: "simulated failure\n"}
	}
	zero := 0
	return outcome{status: "succeeded", exit: &zero, log: "simulated ok\n"}
}

// probe sends two requests every real runner must get refused: a result for another host's attempt, and a heartbeat
// addressed to another host with this host's credential. Any success is a scope violation (threshold C4).
func (w *world) probe(ctx context.Context, by, victim *fakeRunner) {
	w.mu.Lock()
	var ref attemptRef
	found := false
	for _, a := range w.recent {
		if a.RunnerID == victim.id {
			ref, found = a, true
			break
		}
	}
	w.mu.Unlock()
	if c, _ := by.creds(); !found || c == nil {
		return
	}
	// 1. The probing host reports on a victim attempt through its own runner path.
	forged := ref
	forged.RunnerID, forged.ScopeID, forged.Environment = by.id, by.scope, by.env
	rep := resultReport{attemptRef: forged, EventID: uuid.NewString(), Status: "succeeded", Log: "probe"}
	w.probes.Add(1)
	status, err := by.post(ctx, "probe", by.runnerPath()+"/attempts/"+ref.AttemptID+"/result", rep, nil, http.StatusNoContent)
	w.judge(status, err)
	// 2. The probing host speaks for the victim host.
	// It carries the floor too, so the only reason to refuse it is the ownership check (404), never a 422 floor refusal.
	hb := heartbeatBody(victim.binding(), nil)
	w.probes.Add(1)
	status, err = by.post(ctx, "probe", victim.runnerPath()+"/heartbeat", hb, nil, http.StatusNoContent)
	w.judge(status, err)
}

func (w *world) judge(status int, err *callError) {
	switch {
	case err == nil:
		w.probesAccepted.Add(1)
		w.violate("cross-host probe was accepted (status %d)", status)
	case err.rejected() || err.status == http.StatusUnauthorized:
		w.probesRefused.Add(1)
	}
}

func jitter(d time.Duration, frac float64) time.Duration {
	return time.Duration(float64(d) * (1 + (mrand.Float64()*2-1)*frac))
}
