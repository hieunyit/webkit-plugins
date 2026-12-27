package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Concurrent Central attempts (docs/architecture/managed-scripts.md 2.1, 2.2 and 3.4).
//
// The main loop (run, cycle) never waits for a task. It sends the heartbeat, renews the credential, reports finished
// attempts and claims new ones; every claimed attempt runs in a worker goroutine of its own that owns its start
// request, its task, its lease renewals and the recording of its outcome. One checker goroutine asks the center, for
// all running attempts together, whether any was cancelled.

// attemptWorker is the in-process side of one claimed attempt.
type attemptWorker struct {
	id  string
	ref attemptRef

	mu sync.Mutex
	// started is the runner-clock instant the task began; zero until then (and again after it ended), so the checker
	// only asks about attempts with a process. nextCheck is when the checker asks next.
	started   time.Time
	nextCheck time.Time
	pending   checkVerdict
	// notify wakes the worker when a verdict arrived. A verdict is merged into pending and never dropped.
	notify chan struct{}
}

// checkVerdict is what the checker learned about an attempt. canceled and lost are sticky.
type checkVerdict struct {
	// canceled: the center asks to stop the attempt (cancel, archive, a lease that is no longer valid for the run).
	canceled bool
	// lost: the center does not know the attempt for this runner, or refused the check for good.
	lost bool
	// ceiling is the smallest ceiling the checker saw: the runner-clock instant the server's lease ceiling minus
	// ceilingMargin falls on. Zero when no check carried one.
	ceiling time.Time
}

func newAttemptWorker(ref attemptRef) *attemptWorker {
	return &attemptWorker{id: ref.AttemptID, ref: ref, notify: make(chan struct{}, 1)}
}

func (w *attemptWorker) post(v checkVerdict) {
	w.mu.Lock()
	w.pending.canceled = w.pending.canceled || v.canceled
	w.pending.lost = w.pending.lost || v.lost
	if !v.ceiling.IsZero() && (w.pending.ceiling.IsZero() || v.ceiling.Before(w.pending.ceiling)) {
		w.pending.ceiling = v.ceiling
	}
	w.mu.Unlock()
	select {
	case w.notify <- struct{}{}:
	default:
	}
}

func (w *attemptWorker) take() checkVerdict {
	w.mu.Lock()
	defer w.mu.Unlock()
	v := w.pending
	w.pending = checkVerdict{}
	return v
}

func (w *attemptWorker) setStarted(at time.Time) {
	w.mu.Lock()
	w.started, w.nextCheck = at, at
	w.mu.Unlock()
}

func (w *attemptWorker) setStopped() {
	w.mu.Lock()
	w.started = time.Time{}
	w.mu.Unlock()
}

// pools returns the slot pools, built from the configuration on first use.
func (r *runner) pools() *slotPools {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.slots == nil {
		r.slots = newSlotPools(r.config.Execution)
	}
	return r.slots
}

// centralSlots is how many Central attempts this runner may hold: the configured number when the server takes the
// slots protocol (held_attempt_ids, batched check), otherwise one, exactly as in earlier releases.
func (r *runner) centralSlots() int {
	if !r.api().slotsAccepted() {
		return 1
	}
	return min(r.config.Execution.central(), maxCentralSlots)
}

func (r *runner) wakeChannel() chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.woken == nil {
		r.woken = make(chan struct{}, 1)
	}
	return r.woken
}

// wakeUp makes the main loop run a cycle now, for example to report an attempt that just finished.
func (r *runner) wakeUp() {
	select {
	case r.wakeChannel() <- struct{}{}:
	default:
	}
}

func (r *runner) register(w *attemptWorker) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil {
		r.active = map[string]*attemptWorker{}
	}
	r.active[w.id] = w
}

func (r *runner) deregister(id string) {
	r.mu.Lock()
	delete(r.active, id)
	r.mu.Unlock()
}

// activeIDs is the set of attempts that have a worker in this process.
func (r *runner) activeIDs() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make(map[string]bool, len(r.active))
	for id := range r.active {
		ids[id] = true
	}
	return ids
}

// wait blocks until every worker has recorded its outcome. Tests use it to observe a settled runner.
func (r *runner) wait() { r.workers.Wait() }

func (r *runner) saveOutcome(record *attemptRecord, result outcome) error {
	id, err := newEventID()
	if err != nil {
		return err
	}
	record.Result = &resultReport{
		attemptRef: record.Offer.attemptRef, EventID: id, Status: result.status,
		ExitCode: result.exitCode, Log: result.log, LogTruncated: result.logTruncated, Reason: result.reason,
	}
	if err := r.state.writeAttempt(record); err != nil {
		return fmt.Errorf("persist attempt result: %w", err)
	}
	return nil
}

// cycle is one pass of the main loop: heartbeat, report what finished, claim more work when a slot is free. It
// returns quickly, whatever the workers are doing.
//
// Nothing here ends the runner for a problem with one record or one write: a fatal result would cancel every task in
// flight, so such failures are returned as a retry and the record concerned is set aside (see readAttempts).
func (r *runner) cycle(ctx context.Context) (retry, fatal error) {
	// A drain asked for must be seen even while the server cannot be reached.
	r.checkDrainFile()
	if err := r.heartbeat(ctx); err != nil {
		return fmt.Errorf("heartbeat: %w", err), nil
	}
	// The workers are listed before the records are read. A worker that finished before the listing has written its
	// result, so the read sees it; a worker listed here is left alone this pass even if it finishes meanwhile.
	busy := r.activeIDs()
	records, err := r.state.readAttempts(r.api().runner, busy)
	if err != nil {
		return fmt.Errorf("read attempt spool: %w", err), nil
	}
	held := make([]string, 0, len(records))
	reported := false
	for _, record := range records {
		id := record.Offer.AttemptID
		if busy[id] {
			held = append(held, id)
			continue
		}
		if record.Result == nil {
			// An interruption between claim and durable completion leaves execution uncertain. Reconcile the attempt
			// from disk without invoking the task.
			if err := r.saveOutcome(record, outcome{status: "unknown"}); err != nil {
				if retry == nil {
					retry = err
				}
				held = append(held, id)
				continue
			}
		}
		if ctx.Err() != nil {
			return nil, nil
		}
		done, rerr, ferr := r.reportRecord(ctx, record)
		if ferr != nil {
			rerr = ferr
		}
		if rerr != nil && retry == nil {
			retry = rerr
		}
		if done {
			reported = true
		} else {
			held = append(held, id)
		}
	}
	// A cycle that acknowledged results claims on the next pass: the runner never claims in the pass that settled work.
	if reported || ctx.Err() != nil || r.draining.Load() || len(held) >= r.centralSlots() {
		return retry, nil
	}
	cerr, ferr := r.claimNew(ctx, held)
	if ferr != nil {
		cerr = ferr
	}
	if cerr != nil && retry == nil {
		retry = cerr
	}
	return retry, nil
}

// reportRecord delivers one finished attempt. done is true when the record is gone (acknowledged or permanently
// refused); retry is a transient failure to be retried; fatal is a state failure.
func (r *runner) reportRecord(ctx context.Context, record *attemptRecord) (done bool, retry, fatal error) {
	if err := r.api().report(ctx, *record.Result); err != nil {
		status, ok := rejected(err)
		switch {
		case ok && r.unknownMayStillBeAccepted(*record, status):
			return false, fmt.Errorf("report unknown attempt %s before its lease expired (status %d); keeping the spool entry until the lease has expired", record.Offer.AttemptID, status), nil
		case ok:
			// The server will never accept this result (for example 409 after a cancel or reconcile, 404, 412).
			// Retrying would block a slot for good.
			log.Printf("server permanently rejected the result for attempt %s with status %d; dropping it (audit copy kept in %s/)",
				record.Offer.AttemptID, status, rejectedDir)
			if err := r.state.reject(*record, status, time.Now()); err != nil {
				return false, nil, fmt.Errorf("retire rejected attempt: %w", err)
			}
			return true, nil, nil
		}
		return false, fmt.Errorf("report durable attempt: %w", err), nil
	}
	if err := r.state.clearAttempt(record.Offer.AttemptID); err != nil {
		return false, nil, fmt.Errorf("clear acknowledged attempt: %w", err)
	}
	return true, nil, nil
}

// claimNew asks for one attempt and starts its worker. The pool token is taken before the request, so a claim is
// never made that could not be started.
func (r *runner) claimNew(ctx context.Context, held []string) (retry, fatal error) {
	pools := r.pools()
	if !pools.tryAcquire(poolCentral) {
		return nil, nil
	}
	handedOver := false
	defer func() {
		if !handedOver {
			pools.release(poolCentral)
		}
	}()
	offer, err := r.api().claim(ctx, held)
	if err != nil {
		return fmt.Errorf("claim: %w", err), nil
	}
	if offer == nil {
		return nil, nil
	}
	if r.activeIDs()[offer.AttemptID] || slices.Contains(held, offer.AttemptID) {
		// The server replayed an attempt this runner already holds or runs (it should have skipped it, see
		// held_attempt_ids). Starting it twice would run the task twice.
		log.Printf("the server offered attempt %s again although it is held; ignoring the offer", offer.AttemptID)
		return nil, nil
	}
	startEvent, err := newEventID()
	if err != nil {
		return err, nil
	}
	record := &attemptRecord{Offer: *offer, StartEventID: startEvent}
	if err := r.state.writeAttempt(record); err != nil {
		// Not started, so nothing ran: the claim stays with the server, which replays it (the lease ends otherwise).
		return fmt.Errorf("persist claimed attempt: %w", err), nil
	}
	w := newAttemptWorker(record.Offer.attemptRef)
	r.register(w)
	handedOver = true
	r.workers.Add(1)
	go r.work(ctx, record, w)
	return nil, nil
}

// work runs one attempt from start to a durable outcome. The main loop reports it afterwards.
func (r *runner) work(ctx context.Context, record *attemptRecord, w *attemptWorker) {
	defer r.workers.Done()
	result := r.runAssignment(ctx, record, w)
	if err := r.saveOutcome(record, result); err != nil {
		// The record stays without a result; once this worker is gone the main loop records it as unknown.
		log.Printf("unable to persist the outcome of attempt %s: %v", record.Offer.AttemptID, err)
	}
	r.pools().release(poolCentral)
	r.deregister(w.id)
	r.wakeUp()
}

// runLimit is the longest this attempt may run from its start: the smallest of the catalog entry, the revision's
// maximum (sent by a server that knows long_run/1) and this machine's cap. A server that sends no maximum has the
// older lease ceiling of one hour from the claim, so the limit stays at one hour there.
// startedOutcome adapts a managed outcome to an attempt the center already counts as started: policy_denied (the
// launcher could not be reached, or refused the configuration) is no longer possible there, so it ends failed,
// without the reason (none goes with failed) but with the log that says why.
func startedOutcome(o outcome) outcome {
	if o.status == "policy_denied" {
		return outcome{status: "failed", log: o.log}
	}
	return o
}

// scriptLimit is runLimit for a script: the revision's maximum and the machine cap (a script has no catalog timeout).
func (r *runner) scriptLimit(offer assignment) time.Duration {
	limit := r.config.Execution.maxRun()
	if offer.MaxRunSeconds > 0 {
		limit = min(limit, offer.MaxRunSeconds)
	} else {
		limit = min(limit, legacyMaxRunSeconds)
	}
	return time.Duration(limit) * time.Second
}

func (r *runner) runLimit(t task, offer assignment) time.Duration {
	limit := min(t.TimeoutSeconds, r.config.Execution.maxRun())
	if offer.MaxRunSeconds > 0 {
		limit = min(limit, offer.MaxRunSeconds)
	} else {
		limit = min(limit, legacyMaxRunSeconds)
	}
	return time.Duration(limit) * time.Second
}

func (r *runner) runAssignment(ctx context.Context, record *attemptRecord, w *attemptWorker) outcome {
	offer := record.Offer
	var catalogTask task
	var limit time.Duration
	var run func(context.Context) outcome
	if offer.script() {
		// A managed script (managed-scripts.md 6.5, 6.6): checked, fetched and verified before the start, so a refusal is
		// policy_denied and nothing ran.
		args, err := parseArguments(offer.Arguments)
		if err != nil {
			return outcome{status: "policy_denied"}
		}
		limit = r.scriptLimit(offer)
		q, refused := r.prepareManaged(ctx, managedPlan{id: offer.AttemptID, jobID: offer.JobID, script: offer.Script, runAs: offer.RunAs,
			args: args, ids: scriptIDs(offer), limit: limit, memory: offer.memoryMax(),
			fetchUntil: earliest(offer.ExpiresAt, r.nowFunc()().Add(scriptFetchBudget))})
		if refused != nil {
			return *refused
		}
		run = func(ctx context.Context) outcome { return startedOutcome(r.runManagedTask(ctx, q)) }
	} else {
		t, err := r.catalogTask(offer)
		if err != nil {
			return outcome{status: "policy_denied"}
		}
		if refused := r.refusedEntry(offer.AttemptID, t); refused != nil {
			return *refused
		}
		catalogTask, limit = t, r.runLimit(t, offer)
		if r.catalogViaLauncher(t) {
			// A root catalog entry runs through the launcher like a script (4.4), under the same opt-in and kill switch;
			// with catalog_exec "launcher" every entry does, through launcher/2 (runner-privilege.md 2.1).
			q, refused := r.prepareManaged(ctx, managedPlan{id: offer.AttemptID, jobID: offer.JobID, runAs: catalogRunAs(t), catalog: &t, limit: limit})
			if refused != nil {
				return *refused
			}
			run = func(ctx context.Context) outcome { return startedOutcome(r.runManagedTask(ctx, q)) }
		}
	}
	if ctx.Err() != nil || !r.nowFunc()().Before(offer.ExpiresAt) {
		return outcome{status: "unknown"}
	}
	sent := r.nowFunc()()
	active, err := r.api().start(ctx, offer.attemptRef, record.StartEventID)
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
	plan := monitorPlan{leaseExpires: leaseExpires, limit: limit, run: run}
	if active.CeilingRemainingSeconds != nil {
		// The ceiling counts from the claim and the timer from the start: kill at the earlier of the two
		// (docs/architecture/managed-scripts.md 2.1), a minute before the ceiling so the result still fits the grace.
		plan.ceiling = sent.Add(time.Duration(*active.CeilingRemainingSeconds)*time.Second - ceilingMargin)
		if !plan.ceiling.After(now) {
			// A start so late that the ceiling is already within the margin: the task is not launched, and the
			// attempt ends as the timeout it is, not as unknown.
			log.Printf("attempt %s reached its lease ceiling before the task could start; not starting it", offer.AttemptID)
			return outcome{status: "timed_out"}
		}
	}
	plan.onRenewed = func() {
		record.Renewed = true
		if err := r.state.writeAttempt(record); err != nil {
			log.Printf("unable to persist the lease renewal marker: %v", err)
		}
		if r.onFirstRenewal != nil {
			r.onFirstRenewal()
		}
	}
	return r.monitor(ctx, catalogTask, w, plan)
}

// monitorPlan is what monitor needs to know about one attempt.
type monitorPlan struct {
	leaseExpires time.Time
	// limit is the task's own maximum counted from its start; zero selects the catalog entry's timeout.
	limit time.Duration
	// ceiling is the runner-clock instant to kill at because of the server's lease ceiling, zero when unknown.
	ceiling time.Time
	// onRenewed is called once, after the first successful lease renewal.
	onRenewed func()
	// run runs the task instead of runTask (managed scripts and root tasks, through the launcher).
	run func(context.Context) outcome
}

func (r *runner) monitorInterval() time.Duration {
	if r.monitorTick > 0 {
		return r.monitorTick
	}
	return checkInterval
}

// monitor runs the task and keeps its lease. It stops the task at the earlier of its own maximum and the server's
// ceiling (reported as timed_out), when the center cancels it (cancelled) and when the lease is lost (unknown).
func (r *runner) monitor(ctx context.Context, t task, w *attemptWorker, plan monitorPlan) outcome {
	processCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	limit := plan.limit
	if limit <= 0 {
		limit = time.Duration(t.TimeoutSeconds) * time.Second
	}
	localTimer := time.AfterFunc(limit, func() { cancel(errTimedOut) })
	defer localTimer.Stop()
	var ceilingTimer *time.Timer
	var ceilingAt time.Time
	defer func() {
		if ceilingTimer != nil {
			ceilingTimer.Stop()
		}
	}()
	arm := func(at time.Time) {
		if at.IsZero() || (!ceilingAt.IsZero() && !at.Before(ceilingAt)) {
			return // the ceiling only ever moves earlier
		}
		ceilingAt = at
		wait := at.Sub(r.nowFunc()())
		if ceilingTimer == nil {
			ceilingTimer = time.AfterFunc(wait, func() { cancel(errTimedOut) })
		} else {
			ceilingTimer.Reset(wait)
		}
	}
	arm(plan.ceiling)
	renewer := newLeaseRenewer(r, w.ref, plan.leaseExpires)
	leaseTimer := time.AfterFunc(renewer.deadline.Sub(r.nowFunc()()), func() { cancel(errLease) })
	defer leaseTimer.Stop()

	results := make(chan outcome, 1)
	w.setStarted(r.nowFunc()())
	defer w.setStopped()
	go func() {
		if plan.run != nil {
			results <- plan.run(processCtx)
			return
		}
		results <- r.runTask(processCtx, t, r.config.LogLimitBytes, r.patterns)
	}()
	poll := time.NewTicker(r.monitorInterval())
	defer poll.Stop()
	renewed := false
	for {
		select {
		case result := <-results:
			return result
		case <-processCtx.Done():
			return <-results
		case <-w.notify:
			v := w.take()
			switch {
			case v.lost:
				cancel(errLease)
				return <-results
			case v.canceled:
				cancel(errCancelled)
				return <-results
			}
			arm(v.ceiling)
		case <-poll.C:
			changed, err := renewer.step(processCtx, func(event string, number int) (lease, error) {
				return r.api().renew(processCtx, w.ref, event, number)
			})
			if err != nil {
				log.Printf("stopping the task of attempt %s: %v", w.id, err)
				cancel(r.causeOfRefusedRenewal(ctx, w, err))
				return <-results
			}
			if changed && !renewed {
				renewed = true
				if plan.onRenewed != nil {
					plan.onRenewed()
				}
			}
			leaseTimer.Reset(renewer.deadline.Sub(r.nowFunc()()))
		}
	}
}

// preKillCheckTimeout caps the one check made before a task is killed on a refused renewal.
const preKillCheckTimeout = 3 * time.Second

// causeOfRefusedRenewal picks why a task stops after the server refused its renewal. An operator cancel puts the
// attempt in cancel_requested, where check answers canceled but renew answers 409 lease_lost; which of the two the
// runner polls first is a race. For that refusal alone, one immediate check settles it. A server that knows
// cancel_signal/1 answers cancel_requested there, true only for an explicit cancel: that ends the attempt as
// cancelled and anything else keeps the lease-loss outcome (a lease_lost for an attempt that reconcile already made
// unknown, or a revocation, also answers canceled and must not become cancelled). A server that does not send the
// field is treated as before: canceled alone ends cancelled. If the check fails the lease-loss outcome stays. Other
// refusals (lease_expired, revocations, ...) never consult the check. The check has no retries and runs before the
// kill, bounded by preKillCheckTimeout.
func (r *runner) causeOfRefusedRenewal(ctx context.Context, w *attemptWorker, err error) error {
	if !errors.Is(err, errRenewalCancelable) {
		return errLease
	}
	checkCtx, stop := context.WithTimeout(ctx, preKillCheckTimeout)
	defer stop()
	active, checkErr := r.api().check(checkCtx, w.ref)
	if checkErr != nil {
		return errLease
	}
	if active.CancelRequested != nil {
		if *active.CancelRequested {
			return errCancelled
		}
		return errLease
	}
	if active.Canceled != nil && *active.Canceled {
		return errCancelled
	}
	return errLease
}

// checkLoop asks about the running attempts until ctx ends.
func (r *runner) checkLoop(ctx context.Context) {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.checkRound(ctx)
		}
	}
}

// dueChecks lists the running attempts whose turn it is and schedules their next one: every checkInterval while a
// run is young, every longRunCheckInterval once it is older than youngRunAge (batched servers only; an older
// server keeps the two-second cadence it always had).
func (r *runner) dueChecks(now time.Time, slow bool) []*attemptWorker {
	r.mu.Lock()
	workers := make([]*attemptWorker, 0, len(r.active))
	for _, w := range r.active {
		workers = append(workers, w)
	}
	r.mu.Unlock()
	var due []*attemptWorker
	for _, w := range workers {
		w.mu.Lock()
		// Due up to half a tick early: nextCheck counts from when the previous round read the clock, a little after its
		// tick, so without the slack a round that reads the clock a little sooner after the next tick skips it and
		// the attempt is checked every second tick (4 s) instead of every tick.
		if !w.started.IsZero() && !now.Add(checkInterval/2).Before(w.nextCheck) {
			interval := checkInterval
			if slow && now.Sub(w.started) >= youngRunAge {
				interval = longRunCheckInterval
			}
			w.nextCheck = now.Add(interval)
			due = append(due, w)
		}
		w.mu.Unlock()
	}
	return due
}

// checkRound does one pass of the checker: one batched request for every attempt that is due when the server has
// the route, one request per attempt otherwise. A failure that says nothing about an attempt (network, 5xx, 429, a
// credential problem) changes nothing: the lease is the authority and its renewal ends a run that has lost it.
func (r *runner) checkRound(ctx context.Context) {
	if r.checksPaused() {
		return // the server asked (Retry-After) to be left alone for a moment; the lease renewal is the authority
	}
	client := r.api()
	batched := client.slotsAccepted() && !client.noBatchCheck.Load()
	sentAt := r.nowFunc()()
	due := r.dueChecks(sentAt, batched)
	if len(due) == 0 {
		return
	}
	if batched {
		refs := make([]attemptRef, 0, len(due))
		for _, w := range due {
			refs = append(refs, w.ref)
		}
		items, err := client.checkBatch(ctx, refs)
		switch {
		case err == nil:
			for _, w := range due {
				if item, ok := items[w.id]; ok {
					w.post(verdictOf(item.Canceled, item.Code != "", item.CeilingRemainingSeconds, sentAt))
				}
			}
			return
		case ctx.Err() != nil:
			return
		case routeMissing(err):
			client.noBatchCheck.Store(true)
			log.Printf("the server has no batched check route; checking attempts one at a time")
		case retryable(err):
			var body *bodyError
			if errors.As(err, &body) {
				r.logUnreadableCheck("batched check answer")
			}
			r.pauseChecks(err)
			return
		default:
			// A refusal of the batch says nothing about one attempt: ask one by one this round.
			if errors.Is(err, errInvalidBatchedCheck) {
				r.logUnreadableCheck("batched check answer (it does not describe the attempts asked about)")
			}
		}
	}
	for _, w := range due {
		active, err := client.check(ctx, w.ref)
		switch {
		case err == nil:
			w.post(verdictOf(active.Canceled, false, active.CeilingRemainingSeconds, sentAt))
		case ctx.Err() != nil:
			return
		default:
			var body *bodyError
			if errors.As(err, &body) {
				r.logUnreadableCheck("check answer")
			}
			if _, definitive := rejected(err); definitive {
				w.post(checkVerdict{lost: true})
			} else if r.pauseChecks(err) {
				return
			}
		}
	}
}

// logUnreadableCheck logs, at most once per checkUnreadLogEvery (one budget for every kind of check answer), that the
// server answered a check with something this runner cannot use. The round then changes nothing for that answer (the
// lease renewal stays the authority), so without the line an incompatible answer would silently leave cancels to the
// next renewal. A clock that stepped back (now before the last line) counts as due, so a step cannot silence the line.
func (r *runner) logUnreadableCheck(what string) {
	now := r.nowFunc()()
	r.checkMu.Lock()
	last := r.checkUnreadLogged
	due := last.IsZero() || now.Sub(last) >= checkUnreadLogEvery || now.Before(last)
	if due {
		r.checkUnreadLogged = now
	}
	r.checkMu.Unlock()
	if due {
		log.Printf("the server's %s could not be used; while that lasts, running attempts are stopped only by their lease renewal (logged at most every %s)", what, checkUnreadLogEvery)
	}
}

// pauseChecks honours a Retry-After on a refused check: no round starts before it ends. It is bounded by
// retryAfterCap and only delays the cancellation check; renewals are scheduled by the lease renewer, which keeps its
// own deadline. It reports whether it paused.
func (r *runner) pauseChecks(err error) bool {
	d := retryAfterDelay(err, r.jitterFunc())
	if d <= 0 {
		return false
	}
	r.checkMu.Lock()
	r.checkResume = r.nowFunc()().Add(d)
	r.checkMu.Unlock()
	return true
}

// checksPaused: a pause longer than the longest one pauseChecks sets (the clock stepped back) is dropped.
func (r *runner) checksPaused() bool {
	now := r.nowFunc()()
	r.checkMu.Lock()
	defer r.checkMu.Unlock()
	left := r.checkResume.Sub(now)
	if left > time.Duration(float64(retryAfterCap)*(1+retryAfterSpread)) {
		r.checkResume = time.Time{}
		return false
	}
	return left > 0
}

func verdictOf(canceled *bool, missing bool, ceilingRemaining *int, sent time.Time) checkVerdict {
	v := checkVerdict{lost: missing, canceled: canceled != nil && *canceled}
	if ceilingRemaining != nil {
		v.ceiling = sent.Add(time.Duration(*ceilingRemaining)*time.Second - ceilingMargin)
	}
	return v
}

// routeMissing: the server has no such route (404 or 405 without the stable not_found code of a missing record).
func routeMissing(err error) bool {
	var refused *statusError
	return errors.As(err, &refused) && (refused.status == http.StatusNotFound || refused.status == http.StatusMethodNotAllowed) && refused.code != codeNotFound
}
