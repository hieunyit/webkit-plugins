package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sync"
	"syscall"
	"time"
)

const (
	checkInterval     = 2 * time.Second
	heartbeatInterval = 15 * time.Second
	// maxLease is the lease term of a claim and of each renewal (backend ledger.LeaseTerm).
	maxLease = 120 * time.Second

	// serverRenewWindow is the server rule (core auth machine_credentials.go):
	// a renewal is accepted only while the credential expires within 12 h of
	// the SERVER clock. The runner starts renewing renewSkewMargin earlier, so
	// it tolerates a runner clock running up to 1 h ahead of the server, plus
	// the poll and jitter delay between the due check and the request.
	// A fresh credential lives 24 h, so renewal starts with 11 h still left.
	serverRenewWindow = 12 * time.Hour
	renewSkewMargin   = time.Hour
	renewBefore       = serverRenewWindow - renewSkewMargin

	// A renewal 401 is only read as "not yet renewable" (clock skew beyond the
	// margin) while at least this much validity remains, so a deferral can
	// never run the credential out; below it the 401 is final.
	renewSkewGuard = 15 * time.Minute

	// Renewal retries: a short in-call burst, then a longer cooldown between
	// bursts while the old credential (24 h, renewed with 12 h left) is valid.
	renewAttempts     = 5
	renewBackoffBase  = 2 * time.Second
	renewBackoffMax   = 30 * time.Second
	renewCooldownBase = time.Minute
	renewCooldownMax  = 15 * time.Minute

	// An "unknown" report that arrives while the server still considers the
	// lease live is refused with 409. It is kept and retried until the lease
	// has expired by this much on the runner clock, then handled as any other
	// permanent refusal.
	unknownRetryGrace = 30 * time.Second

	cycleBackoffBase = time.Second
	cycleBackoffMax  = 2 * time.Minute

	// exitReenrollRequired lets supervisors stop restarting a runner that only
	// a new enrollment can recover.
	exitReenrollRequired = 3
)

var (
	errReenrollRequired = errors.New("runner credential is no longer accepted, a new enrollment is required")
	errRenewalDeferred  = errors.New("credential renewal deferred")
	// errRenewalTooEarly wraps errRenewalDeferred: the server refused a renewal
	// that its own clock says is premature while the credential still works.
	errRenewalTooEarly = fmt.Errorf("%w: server does not accept the renewal yet (runner clock probably ahead of the server)", errRenewalDeferred)
)

type runner struct {
	// clientMu guards client: credential renewal swaps it while the local scheduler goroutine reads it.
	clientMu      sync.RWMutex
	client        *apiClient
	state         *stateStore
	config        config
	patterns      []*regexp.Regexp
	nextHeartbeat time.Time
	nextRenew     time.Time
	renewFailures int
	// renewTried: this process has started a renewal. A pending marker present
	// before that was written by an earlier process, which may have died while
	// the server committed the renewal. lostSuspect: a renewal response of this
	// process may have been lost since the last success.
	renewTried  bool
	lostSuspect bool
	// now replaces time.Now in tests; nil selects real time.
	now           func() time.Time
	cycleFailures int
	// sleep and jitter are replaced in tests; nil selects real time.
	sleep  func(context.Context, time.Duration) error
	jitter func() float64
	// onFirstRenewal persists that the lease of the running attempt was renewed, so a restart knows the
	// server's lease can outlive the offer it holds (see unknownRetryDeadline). Nil in tests.
	onFirstRenewal func()
	// Integration tests can use their own UID to exercise the protocol without root.
	runTask func(context.Context, task, int, []*regexp.Regexp) outcome
}

// api is the current client; use it from any goroutine other than the main loop.
func (r *runner) api() *apiClient {
	r.clientMu.RLock()
	defer r.clientMu.RUnlock()
	return r.client
}

func (r *runner) run(ctx context.Context, creds credentials) error {
	if r.config.LocalSchedule {
		local := newLocalScheduler(r)
		if err := local.load(); err != nil {
			return fmt.Errorf("load local schedule state: %w", err)
		}
		localCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); local.run(localCtx) }()
		defer func() { stop(); <-done }()
	}
	for ctx.Err() == nil {
		var err error
		if creds, err = r.maybeRenew(ctx, creds); err != nil {
			return err
		}
		retry, fatal := r.cycle(ctx)
		if fatal != nil {
			return fatal
		}
		if retry != nil && ctx.Err() == nil {
			log.Printf("runner will retry: %v", retry)
		}
		timer := time.NewTimer(r.nextDelay(retry))
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
	return nil
}

// nextDelay is the poll interval, extended with capped exponential backoff
// while consecutive cycles keep failing (network, 5xx, 429).
func (r *runner) nextDelay(retry error) time.Duration {
	delay := time.Duration(r.config.PollSeconds) * time.Second
	if retry == nil {
		r.cycleFailures = 0
		return delay
	}
	r.cycleFailures++
	return delay + backoffDelay(cycleBackoffBase, cycleBackoffMax, r.cycleFailures-1, r.jitterFunc())
}

// renew exchanges the current credential for a fresh generation. The old pair
// stays valid until the server commits the exchange, so a request that was not
// processed can simply be repeated with it. A repeated request is also safe
// when the response was lost: if the server did commit, the old pair is retired
// and the repeat is refused with 401, which is then reported as a definite
// re-enrollment requirement instead of an unexplained failure.
func (r *runner) renew(ctx context.Context, old credentials) (credentials, error) {
	wasPending := old.RenewalPending
	old.RenewalPending = true
	if err := r.state.write(credentialFile, old); err != nil {
		return credentials{}, fmt.Errorf("persist renewal marker: %w", err)
	}
	// A marker left by an earlier process, or by a deferral that lost a
	// response, may hide a renewal the server committed.
	mayBeLost := r.lostSuspect || wasPending && !r.renewTried
	r.renewTried = true
	for attempt := 0; ; attempt++ {
		creds, err := exchangeCredentials(ctx, r.state, r.client, "/api/v1/auth/machine-renewals", old.Generation)
		if err == nil {
			client, err := newAPIClient(r.config, creds)
			if err != nil {
				return credentials{}, err
			}
			r.api().http.CloseIdleConnections()
			r.clientMu.Lock()
			r.client = client
			r.clientMu.Unlock()
			r.lostSuspect = false
			return creds, nil
		}
		if ctx.Err() != nil {
			return credentials{}, ctx.Err()
		}
		mayBeLost = mayBeLost || responseMayBeLost(err)
		r.lostSuspect = mayBeLost
		if !retryable(err) {
			if r.renewalTooEarly(ctx, old, err) {
				return credentials{}, fmt.Errorf("%w: %v", errRenewalTooEarly, err)
			}
			if ctx.Err() != nil {
				return credentials{}, ctx.Err()
			}
			return credentials{}, r.requireReenroll(old, err, mayBeLost)
		}
		if attempt+1 >= renewAttempts {
			return credentials{}, fmt.Errorf("%w: %v", errRenewalDeferred, err)
		}
		delay := backoffDelay(renewBackoffBase, renewBackoffMax, attempt, r.jitterFunc())
		log.Printf("credential renewal failed (%v); retrying in %s", err, delay)
		if err := r.sleepFunc()(ctx, delay); err != nil {
			return credentials{}, err
		}
	}
}

// renewalTooEarly decides whether a 401 on renewal is a timing refusal rather
// than a revoked credential or a committed renewal. The server replaces
// token_hash in place when it commits a renewal, so a heartbeat with the
// CURRENT credential is the decisive probe in every case, including a marker
// left by an earlier process or a lost response: if it is accepted, no
// renewal was committed. Requirements:
//   - the status is 401 (403 and 409 stay definite);
//   - at least renewSkewGuard of validity remains, so waiting is safe;
//   - the heartbeat is accepted (nothing committed: clear the marker and defer)
//     or fails transiently (proves nothing: defer, marker kept).
//
// A heartbeat that is refused (any complete non-retryable answer) means the
// credential is dead, revoked or retired by a committed renewal, and ends in
// re-enrollment.
func (r *runner) renewalTooEarly(ctx context.Context, old credentials, err error) bool {
	var status *statusError
	if !errors.As(err, &status) || status.status != http.StatusUnauthorized ||
		old.ExpiresAt.Sub(r.nowFunc()()) <= renewSkewGuard {
		return false
	}
	probe := r.client.heartbeat(ctx, r.catalogKeys())
	if probe != nil && !retryable(probe) {
		return false
	}
	if probe != nil {
		log.Printf("renewal was refused with 401 and the credential check failed transiently (%v); not treating it as revoked", probe)
	} else {
		// The current credential works, so no renewal was committed and the
		// marker (and any lost-response suspicion) no longer hides anything.
		old.RenewalPending = false
		if werr := r.state.write(credentialFile, old); werr != nil {
			log.Printf("unable to clear the renewal marker: %v", werr)
		} else {
			r.lostSuspect = false
		}
	}
	log.Printf("WARNING: server refused credential renewal with 401 but the current credential is still accepted and valid for %s; "+
		"the runner clock is probably more than %s ahead of the server. Check NTP. Renewal will be retried, no re-enrollment is needed",
		old.ExpiresAt.Sub(r.nowFunc()()).Round(time.Second), renewSkewMargin)
	return true
}

func (r *runner) nowFunc() func() time.Time {
	if r.now != nil {
		return r.now
	}
	return time.Now
}

// requireReenroll records a definite renewal refusal so later starts report it
// instead of retrying, and returns the operator-facing error.
func (r *runner) requireReenroll(old credentials, cause error, mayBeLost bool) error {
	old.RenewalPending, old.ReenrollRequired = false, true
	note := ""
	if mayBeLost {
		note = "; an earlier renewal response was probably lost after the server committed it"
	}
	if err := r.state.write(credentialFile, old); err != nil {
		return fmt.Errorf("%w: renewal refused (%v)%s; persisting that state also failed: %v", errReenrollRequired, cause, note, err)
	}
	return fmt.Errorf("%w: renewal refused (%v)%s", errReenrollRequired, cause, note)
}

func (r *runner) sleepFunc() func(context.Context, time.Duration) error {
	if r.sleep != nil {
		return r.sleep
	}
	return sleepContext
}

func (r *runner) jitterFunc() func() float64 {
	if r.jitter != nil {
		return r.jitter
	}
	return randomJitter
}

// maybeRenew renews when due. A deferred (still transient) renewal keeps the
// old, still valid credential and is attempted again after a growing cooldown.
func (r *runner) maybeRenew(ctx context.Context, creds credentials) (credentials, error) {
	now := r.nowFunc()
	due := creds.RenewalPending || creds.ExpiresAt.Sub(now()) <= renewBefore
	if !due || now().Before(r.nextRenew) {
		return creds, nil
	}
	renewed, err := r.renew(ctx, creds)
	switch {
	case err == nil:
		r.renewFailures, r.nextRenew = 0, time.Time{}
		return renewed, nil
	case ctx.Err() != nil:
		return creds, nil
	case errors.Is(err, errRenewalDeferred) && creds.ExpiresAt.After(now()):
		if !r.lostSuspect && errors.Is(err, errRenewalTooEarly) {
			creds.RenewalPending = false // the marker was cleared on disk too
		}
		delay := backoffDelay(renewCooldownBase, renewCooldownMax, r.renewFailures, r.jitterFunc())
		r.renewFailures++
		r.nextRenew = now().Add(delay)
		log.Printf("credential renewal deferred, current credential kept for %s: %v", creds.ExpiresAt.Sub(now()).Round(time.Second), err)
		return creds, nil
	}
	return creds, err
}

func (r *runner) cycle(ctx context.Context) (retry, fatal error) {
	if err := r.heartbeat(ctx); err != nil {
		return fmt.Errorf("heartbeat: %w", err), nil
	}
	record, err := r.state.readAttempt(r.client.runner)
	if err != nil {
		return nil, fmt.Errorf("read attempt spool: %w", err)
	}
	if record == nil {
		offer, err := r.client.claim(ctx)
		if err != nil {
			return fmt.Errorf("claim: %w", err), nil
		}
		if offer == nil {
			return nil, nil
		}
		startEvent, err := newEventID()
		if err != nil {
			return nil, err
		}
		record = &attemptRecord{Offer: *offer, StartEventID: startEvent}
		if err := r.state.write(attemptFile, record); err != nil {
			return nil, fmt.Errorf("persist claimed attempt: %w", err)
		}
		r.onFirstRenewal = func() {
			record.Renewed = true
			if err := r.state.write(attemptFile, record); err != nil {
				log.Printf("unable to persist the lease renewal marker: %v", err)
			}
		}
		if err := r.saveOutcome(record, r.runAssignment(ctx, *record)); err != nil {
			return nil, err
		}
	}
	if record.Result == nil {
		// An interruption between claim and durable completion leaves execution
		// uncertain. Reconcile the attempt from disk without invoking the task.
		if err := r.saveOutcome(record, outcome{status: "unknown"}); err != nil {
			return nil, err
		}
	}
	if ctx.Err() != nil {
		return nil, nil
	}
	if err := r.client.report(ctx, *record.Result); err != nil {
		if status, ok := rejected(err); ok && r.unknownMayStillBeAccepted(*record, status) {
			return fmt.Errorf("report unknown attempt %s before its lease expired (status %d); keeping the spool entry until the lease has expired", record.Offer.AttemptID, status), nil
		} else if ok {
			// The server will never accept this result (for example 409 after a
			// cancel or reconcile, 404, 412). Retrying would block all new claims.
			log.Printf("server permanently rejected the result for attempt %s with status %d; dropping it (audit copy kept in %s/)",
				record.Offer.AttemptID, status, rejectedDir)
			if err := r.state.reject(*record, status, time.Now()); err != nil {
				return nil, fmt.Errorf("retire rejected attempt: %w", err)
			}
			return nil, nil
		}
		return fmt.Errorf("report durable attempt: %w", err), nil
	}
	if err := r.state.clearAttempt(); err != nil {
		return nil, fmt.Errorf("clear acknowledged attempt: %w", err)
	}
	return nil, nil
}

// catalogKeys lists the catalog tasks whose executables are currently trusted.
func (r *runner) catalogKeys() []taskKey {
	tasks := make([]taskKey, 0, len(r.config.Tasks))
	for _, entry := range r.config.Tasks {
		if _, err := trustedExecutable(entry.Executable); err == nil {
			tasks = append(tasks, entry.key())
		}
	}
	return tasks
}

// unknownMayStillBeAccepted reports whether a 409 for an unknown result is only
// premature. The plan (section 2.3) lets a late result resolve an unknown
// attempt and keeps history on both sides, so the runner's evidence for an
// attempt it could not confirm, for example after a fast restart, must not be
// discarded while the server still holds the lease. The offer expiry bounds the
// lease, so the wait is bounded too.
func (r *runner) unknownMayStillBeAccepted(record attemptRecord, status int) bool {
	return status == http.StatusConflict && record.Result.Status == "unknown" &&
		r.nowFunc()().Before(r.unknownRetryDeadline(record))
}

// unknownRetryDeadline bounds the wait: the offer expiry plus grace, but never
// more than maxLease plus grace from now, so a far-future or corrupt expiry
// cannot block new claims.
func (r *runner) unknownRetryDeadline(record attemptRecord) time.Time {
	now := r.nowFunc()()
	if record.Renewed {
		// The lease was extended after the offer: the server may hold it for up to one more lease term.
		return now.Add(maxLease).Add(unknownRetryGrace)
	}
	return earliest(record.Offer.ExpiresAt, now.Add(maxLease)).Add(unknownRetryGrace)
}

func (r *runner) heartbeat(ctx context.Context) error {
	if time.Now().Before(r.nextHeartbeat) {
		return nil
	}
	if err := r.client.heartbeat(ctx, r.catalogKeys()); err != nil {
		return err
	}
	r.nextHeartbeat = time.Now().Add(heartbeatInterval)
	return nil
}

func (r *runner) saveOutcome(record *attemptRecord, result outcome) error {
	id, err := newEventID()
	if err != nil {
		return err
	}
	record.Result = &resultReport{
		attemptRef: record.Offer.attemptRef, EventID: id, Status: result.status,
		ExitCode: result.exitCode, Log: result.log, LogTruncated: result.logTruncated,
	}
	if err := r.state.write(attemptFile, record); err != nil {
		return fmt.Errorf("persist attempt result: %w", err)
	}
	return nil
}

func (r *runner) runAssignment(ctx context.Context, record attemptRecord) outcome {
	offer := record.Offer
	catalogTask, err := r.catalogTask(offer)
	if err != nil {
		return outcome{status: "policy_denied"}
	}
	if ctx.Err() != nil || !time.Now().Before(offer.ExpiresAt) {
		return outcome{status: "unknown"}
	}
	active, err := r.client.start(ctx, offer.attemptRef, record.StartEventID)
	if err != nil {
		log.Printf("unable to confirm attempt start: %v", err)
		return outcome{status: "unknown"}
	}
	if *active.Canceled {
		return outcome{status: "cancelled"}
	}
	// The start and check answers carry only the server's absolute lease end (older servers answer nothing else),
	// so the first deadline is bounded by one lease term on the runner clock; renewals then use durations.
	now := r.nowFunc()()
	leaseExpires := earliest(offer.ExpiresAt, active.ExpiresAt, now.Add(maxLease))
	if !now.Before(leaseExpires) {
		return outcome{status: "unknown"}
	}
	return r.monitor(ctx, catalogTask, offer.attemptRef, leaseExpires)
}

func (r *runner) catalogTask(a assignment) (task, error) {
	wanted := taskKey{a.TaskID, a.TaskVersion, a.PolicyID, a.PolicyVersion}
	for _, t := range r.config.Tasks {
		if t.key() == wanted {
			executable, err := trustedExecutable(t.Executable)
			t.Executable = executable
			return t, err
		}
	}
	return task{}, errors.New("task and policy versions are absent from the local catalog")
}

func (r *runner) monitor(ctx context.Context, t task, ref attemptRef, leaseExpires time.Time) outcome {
	processCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	localTimer := time.AfterFunc(time.Duration(t.TimeoutSeconds)*time.Second, func() { cancel(errTimedOut) })
	defer localTimer.Stop()
	renewer := newLeaseRenewer(r, ref, leaseExpires)
	leaseTimer := time.AfterFunc(renewer.deadline.Sub(r.nowFunc()()), func() { cancel(errLease) })
	defer leaseTimer.Stop()

	results := make(chan outcome, 1)
	go func() { results <- r.runTask(processCtx, t, r.config.LogLimitBytes, r.patterns) }()
	poll := time.NewTicker(checkInterval)
	defer poll.Stop()
	renewed := false
	for {
		select {
		case result := <-results:
			return result
		case <-processCtx.Done():
			return <-results
		case <-poll.C:
			active, err := r.client.check(processCtx, ref)
			if err != nil {
				cancel(errLease)
				return <-results
			}
			if *active.Canceled {
				cancel(errCancelled)
				return <-results
			}
			changed, err := renewer.step(processCtx, func(event string, number int) (lease, error) {
				return r.client.renew(processCtx, ref, event, number)
			})
			if err != nil {
				log.Printf("stopping the task of attempt %s: %v", ref.AttemptID, err)
				cancel(errLease)
				return <-results
			}
			if changed && !renewed {
				renewed = true
				if r.onFirstRenewal != nil {
					r.onFirstRenewal()
				}
			}
			leaseTimer.Reset(renewer.deadline.Sub(r.nowFunc()()))
			if err := r.heartbeat(processCtx); err != nil {
				cancel(errLease)
				return <-results
			}
		}
	}
}

func earliest(times ...time.Time) time.Time {
	result := times[0]
	for _, candidate := range times[1:] {
		if candidate.Before(result) {
			result = candidate
		}
	}
	return result
}

func runAsTaskUser(ctx context.Context, t task, logLimit int, patterns []*regexp.Regexp) outcome {
	return execute(ctx, t, &syscall.Credential{Uid: t.UID, Gid: t.GID}, logLimit, patterns)
}
