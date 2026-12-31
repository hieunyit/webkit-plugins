package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// codeRunnerProtocolTooOld is the 422 code of a heartbeat below the server's protocol floor (the runner is older
	// than the server accepts).
	codeRunnerProtocolTooOld = "runner_protocol_too_old"
	slotsCapability          = "slots/1"
	longRunCapability        = "long_run/1"
	// cancelSignalCapability: the runner understands cancel_requested in check answers.
	cancelSignalCapability = "cancel_signal/1"
	// memoryMaxCapability: the runner reads memory_max from a script claim or Local grant, verifies it in the snapshot
	// digest and has its launcher enforce min(memory_max, machine cap). The center never sends the field without it.
	memoryMaxCapability = "memory_max/1"

	// A run younger than youngRunAge is checked every checkInterval, an older one every longRunCheckInterval
	// (docs/architecture/managed-scripts.md 3.4), so a day of long runs does not cost a request every two seconds each.
	youngRunAge          = 10 * time.Minute
	longRunCheckInterval = 10 * time.Second
	// ceilingMargin: the task is killed this long before the server's lease ceiling (claim + max_run_seconds + 120 s),
	// so the timed_out result still fits the 120 s grace.
	ceilingMargin = time.Minute

	checkInterval     = 2 * time.Second
	heartbeatInterval = 15 * time.Second
	// checkUnreadLogEvery bounds the log line of a batched check answer that cannot be read (one per interval).
	checkUnreadLogEvery = 10 * time.Minute
	// heartbeatRefusedLogEvery bounds the log line of a heartbeat the server refuses with 422 (one per interval).
	heartbeatRefusedLogEvery = 10 * time.Minute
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
	renewAttempts = 5
	// renewInCallBudget bounds the waiting of one in-call renewal burst, Retry-After included: the main loop must keep
	// heartbeating well inside the server's offline threshold (90 s); the rest is the nextRenew cooldown.
	renewInCallBudget = 40 * time.Second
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
	// spreadStart: the first cycle waits a random part of the poll interval (see startOffset). Set by main only, so
	// tests that drive run() keep their timing.
	spreadStart bool
	// checkResume is when the checker may ask again after a 429/503 with Retry-After (runner clock; a time.Time, so a
	// monotonic reading is kept, and it is clamped when read, so a clock step cannot park the checker).
	checkMu     sync.Mutex
	checkResume time.Time
	// checkUnreadLogged is when an unreadable batched check answer was last logged (logUnreadableCheck), under checkMu.
	checkUnreadLogged time.Time
	// heartbeatRefusedLogged is when a refused heartbeat (422) was last logged with the fields it names, under checkMu.
	heartbeatRefusedLogged time.Time
	// onFirstRenewal is called, when set, after the lease of an attempt was renewed for the first time. The runner
	// itself persists that fact in the attempt record (see unknownRetryDeadline); this is only a test hook.
	onFirstRenewal func()
	// Integration tests can use their own UID to exercise the protocol without root.
	runTask func(context.Context, task, int, []*regexp.Regexp) outcome
	// host is what the per-start host checks read (systemHost when unset; tests replace it).
	host hostView
	// digests caches the SHA-256 of the catalog executables the heartbeat reports (catalogdigest_linux.go).
	digests digestCache

	// Concurrent attempts (worker_linux.go). Every claimed attempt runs in a worker goroutine of its own; the main
	// loop never waits for a run, so heartbeats, credential renewal, reports and claims continue.
	mu       sync.Mutex
	active   map[string]*attemptWorker
	slots    *slotPools
	woken    chan struct{}
	workers  sync.WaitGroup
	local    *localScheduler
	draining atomic.Bool
	// monitorTick replaces checkInterval as the renewal cadence of a worker in tests; zero selects checkInterval.
	monitorTick time.Duration

	// Managed scripts and root tasks (managed-scripts.md 4.4, 4.5, 6.6): the launcher and exec socket (nil on a
	// machine that did not opt in), the script cache and the kill switches. runManaged replaces managed.run in tests.
	managed      *managedExec
	cache        *scriptCache
	switches     *killSwitches
	runManaged   func(context.Context, managedRequest) outcome
	heartbeatNow atomic.Bool
	// heartbeatSent: a heartbeat of this process was accepted. The center learns the catalog and the capabilities
	// (local_schedule/1, local_overlap/1) only from a heartbeat, so the local schedule does not sync before one (see step).
	heartbeatSent atomic.Bool
}

// api is the current client; use it from any goroutine other than the main loop.
func (r *runner) api() *apiClient {
	r.clientMu.RLock()
	defer r.clientMu.RUnlock()
	return r.client
}

func (r *runner) run(parent context.Context, creds credentials) error {
	// Every return, including a fatal one, ends the tasks still running and waits for their outcomes to be recorded.
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	r.checkDrainFile()
	if r.config.LocalSchedule {
		local := newLocalScheduler(r)
		if err := local.load(); err != nil {
			return fmt.Errorf("load local schedule state: %w", err)
		}
		r.mu.Lock()
		r.local = local
		r.mu.Unlock()
		done := make(chan struct{})
		go func() { defer close(done); local.run(ctx) }()
		defer func() { cancel(); <-done }()
	}
	// Workers end with the context (a task is killed and its attempt recorded as unknown), and they are waited for
	// before the runner returns, so no outcome is lost to an exit.
	checking := make(chan struct{})
	go func() { defer close(checking); r.checkLoop(ctx) }()
	defer func() { cancel(); <-checking; r.workers.Wait() }()
	offset := r.spreadStart
	for ctx.Err() == nil {
		var err error
		if creds, err = r.maybeRenew(ctx, creds); err != nil {
			return err
		}
		if offset {
			// After the renewal check, so a credential that is due is not kept waiting; a wake (a finished run) or a
			// drain ends the wait.
			offset = false
			if r.waitStart(ctx) {
				continue
			}
		}
		retry, fatal := r.cycle(ctx)
		if fatal != nil {
			return fatal
		}
		if retry != nil && ctx.Err() == nil {
			log.Printf("runner will retry: %v", retry)
		}
		if r.drained() {
			return r.finishDrain()
		}
		timer := time.NewTimer(r.nextDelay(retry))
		select {
		case <-ctx.Done():
		case <-timer.C:
		case <-r.wakeChannel():
		}
		timer.Stop()
	}
	return nil
}

// nextDelay is the poll interval, extended with capped exponential backoff
// while consecutive cycles keep failing (network, 5xx, 429).
func (r *runner) nextDelay(retry error) time.Duration {
	poll := time.Duration(r.config.PollSeconds) * time.Second
	if retry == nil {
		r.cycleFailures = 0
		return pollDelay(poll, r.jitterFunc())
	}
	r.cycleFailures++
	delay := poll + backoffDelay(cycleBackoffBase, cycleBackoffMax, r.cycleFailures-1, r.jitterFunc())
	// A server that says when to come back (Retry-After on 429/503) is obeyed when that is later than the backoff.
	return max(delay, retryAfterDelay(retry, r.jitterFunc()))
}

// waitStart waits the random start offset, ending early on a wake or a drain request. It reports whether the loop must
// look at its state again (context ended or drain begun).
func (r *runner) waitStart(ctx context.Context) bool {
	timer := time.NewTimer(r.startOffset())
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return true
	case <-timer.C:
	case <-r.wakeChannel():
	}
	return ctx.Err() != nil
}

// startOffset is the random phase of the first cycle, uniform in [0, poll), so a fleet that was started together (a
// deployment, a reboot, a server restart that dropped every connection) does not claim in lockstep.
func (r *runner) startOffset() time.Duration {
	return time.Duration(float64(time.Duration(r.config.PollSeconds)*time.Second) * r.jitterFunc()())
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
	began, waited := r.nowFunc()(), time.Duration(0)
	for attempt := 0; ; attempt++ {
		creds, err := exchangeCredentials(ctx, r.state, r.client, "/api/v1/auth/machine-renewals", old.Generation)
		if err == nil {
			client, err := newAPIClient(r.config, creds)
			if err != nil {
				return credentials{}, err
			}
			previous := r.api()
			previous.http.CloseIdleConnections()
			// The next heartbeat is sent at once with the new credential.
			client.clock = previous.clock
			client.advertise = previous.advertise
			r.nextHeartbeat = time.Time{}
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
		delay := max(backoffDelay(renewBackoffBase, renewBackoffMax, attempt, r.jitterFunc()), retryAfterDelay(err, r.jitterFunc()))
		if attempt+1 >= renewAttempts || max(waited, r.nowFunc()().Sub(began))+delay > renewInCallBudget {
			return credentials{}, fmt.Errorf("%w: %v", errRenewalDeferred, err)
		}
		waited += delay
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
	probe := r.sendHeartbeat(ctx)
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

// hostView is the host state for the checks made before a start.
func (r *runner) hostView() hostView {
	if r.host.readFile == nil {
		return systemHost
	}
	return r.host
}

// catalogKeys lists the catalog tasks whose executables are currently trusted, each marked root when it runs as
// uid 0 and carrying the SHA-256 of its executable (both go in every heartbeat, see heartbeatBody).
func (r *runner) catalogKeys() []heartbeatTask { return r.catalogKeysIn(r.takeSnapshot()) }

// sendHeartbeat sends one heartbeat. The inputs both lists depend on are read once (hostSnapshot) and the catalog and
// the profile are built from that snapshot, so tasks and profile.root_withheld_tasks are disjoint by construction
// (the server refuses a heartbeat that names an entry in both). A client without an advertisement (the static
// capabilities and profile) keeps the plain path.
func (r *runner) sendHeartbeat(ctx context.Context) error {
	if r.client.advertise == nil {
		return r.client.heartbeat(ctx, r.catalogKeys())
	}
	snap := r.takeSnapshot()
	tasks := r.catalogKeysIn(snap)
	caps, profile := r.advertisementIn(snap)
	if profile != nil {
		tasks = withoutWithheld(tasks, profile.RootWithheldTasks)
	}
	return r.client.sendHeartbeat(ctx, tasks, caps, profile)
}

// withoutWithheld drops the withheld references from tasks: the lists are disjoint by construction, this keeps a
// future change to either from producing a heartbeat the server refuses.
func withoutWithheld(tasks []heartbeatTask, withheld []taskKey) []heartbeatTask {
	if len(withheld) == 0 {
		return tasks
	}
	return slices.DeleteFunc(tasks, func(t heartbeatTask) bool { return slices.Contains(withheld, t.taskKey) })
}

// catalogKeysIn is catalogKeys over one snapshot.
func (r *runner) catalogKeysIn(snap hostSnapshot) []heartbeatTask {
	tasks := make([]heartbeatTask, 0, len(r.config.Tasks))
	paths := make(map[string]bool, len(r.config.Tasks))
	for _, entry := range r.config.Tasks {
		if !r.catalogUsableIn(snap, entry) {
			continue // a root entry is offered only while the launcher works and deny-root is off
		}
		if path, err := trustedExecutable(entry.Executable); err == nil {
			paths[path] = true
			tasks = append(tasks, heartbeatTask{taskKey: entry.key(), Root: entry.root(), SHA256: r.digests.digest(path)})
		}
	}
	r.digests.keepOnly(paths)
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
	if time.Now().Before(r.nextHeartbeat) && !r.heartbeatNow.Swap(false) {
		return nil
	}
	if err := r.sendHeartbeat(ctx); err != nil {
		r.logRefusedHeartbeat(err)
		return err
	}
	r.nextHeartbeat = time.Now().Add(heartbeatInterval)
	r.heartbeatSent.Store(true)
	return nil
}

// logRefusedHeartbeat says, at most once per heartbeatRefusedLogEvery, which fields the server named when it refused
// the heartbeat with 422. The heartbeat is never reduced to get past a refusal: the runner keeps sending the current
// body on its normal schedule, so without the line a runner this server does not accept would only show a status.
// Only the pointers and codes refusedFields lets through are logged. A clock that stepped back counts as due.
func (r *runner) logRefusedHeartbeat(err error) {
	var refused *statusError
	if !errors.As(err, &refused) || refused.status != http.StatusUnprocessableEntity {
		return
	}
	now := r.nowFunc()()
	r.checkMu.Lock()
	last := r.heartbeatRefusedLogged
	due := last.IsZero() || now.Sub(last) >= heartbeatRefusedLogEvery || now.Before(last)
	if due {
		r.heartbeatRefusedLogged = now
	}
	r.checkMu.Unlock()
	if due {
		if refused.code == codeRunnerProtocolTooOld {
			log.Printf("the server refused the heartbeat (422, code %q, fields %q): this runner is older than the server accepts, so the server records nothing from it; upgrade this runner to the release that matches the server (logged at most every %s)", refused.code, refused.problems, heartbeatRefusedLogEvery)
			return
		}
		log.Printf("the server refused the heartbeat (422, code %q, fields %q); the runner keeps sending the current heartbeat (logged at most every %s)", refused.code, refused.problems, heartbeatRefusedLogEvery)
	}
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
