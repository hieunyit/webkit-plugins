// Command cronhub-loadgen drives N simulated hosts against a real Webkit + CronHub stack (CH14).
//
// It enrolls every fake host through the real machine-auth flow (one-use token, CSR, TLS 1.3 + mTLS), then speaks the
// runner protocol (heartbeat, claim, start, check, renew, result) with the real cadence while simulating the task. It
// creates Central jobs through the public API (two humans: one writes, the other approves and publishes), applies
// scheduled chaos to the Compose stack, and finally reconciles the ledger and evaluates the run against
// docs/load/thresholds.md. It never executes a command and never touches anything outside the Compose project it is
// pointed at. scripts/load.sh builds the stack and calls it.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const version = "ch14-4"

type cfg struct {
	endpoints      []string
	ca             string
	inviteAdmin    string
	inviteReviewer string
	pg             string
	hosts          int
	setupOnly      bool
	setupPar       int
	warmup         time.Duration
	duration       time.Duration
	drain          time.Duration
	poll           time.Duration
	slowFrac       float64
	dropFrac       float64
	out            string
	compose        []string
	project        string
	chaos          string
	label          string
	webkitRef      string
	pluginSHA      string
	skipBurst      bool
	runnerJitter   bool
	renewTestAfter time.Duration
	seedOld        int64
	tamper         string
	cpuLimits      string
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "incident-bench" {
		if err := incidentBench(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	c := &cfg{}
	var base, composeStr string
	flag.StringVar(&base, "base", "", "comma separated HTTPS origins of the Webkit replicas")
	flag.StringVar(&c.ca, "ca", "", "server CA file")
	flag.StringVar(&c.inviteAdmin, "invite-admin", "", "invitation URL of the author (from `webkit create-admin`)")
	flag.StringVar(&c.inviteReviewer, "invite-reviewer", "", "invitation URL of the approver")
	flag.StringVar(&c.pg, "pg", "", "PostgreSQL URL reachable from this host (checks, and the seed of -seed-old-attempts)")
	flag.IntVar(&c.hosts, "hosts", 100, "number of fake hosts")
	flag.IntVar(&c.setupPar, "setup-par", 16, "concurrent registrations in setup (the pre-0.5 plugin wedges its 4 connection pool above 3, see docs/load)")
	flag.BoolVar(&c.setupOnly, "setup-only", false, "enroll the fleet and publish the jobs, pause them and stop (data for incident-bench)")
	flag.DurationVar(&c.warmup, "warmup", 3*time.Minute, "warm-up before the measured window")
	flag.DurationVar(&c.duration, "duration", 30*time.Minute, "measured window")
	flag.DurationVar(&c.drain, "drain", 6*time.Minute, "longest wait for the ledger to settle after the jobs are paused")
	flag.DurationVar(&c.poll, "poll", 5*time.Second, "runner poll_seconds")
	flag.BoolVar(&c.runnerJitter, "runner-jitter", true, "model the runner's burst smoothing: poll jitter and Retry-After on 429/503 (false: fixed poll, as before)")
	flag.DurationVar(&c.renewTestAfter, "renew-test-after", 0, "test aid: every runner renews its credential this long after enrollment (0: when 11 h are left, as the real runner)")
	flag.Int64Var(&c.seedOld, "seed-old-attempts", 0, "before the warm-up, seed about this many finished attempts 31-61 days old (a retention workload; trigger_kind manual, so the run checks do not count them)")
	flag.Float64Var(&c.slowFrac, "slow", 0.10, "fraction of slow hosts")
	flag.Float64Var(&c.dropFrac, "drop", 0.05, "fraction of hosts that drop the connection mid-run")
	flag.StringVar(&c.out, "out", "", "output directory")
	flag.StringVar(&composeStr, "compose", "", "Compose command line of the stack, e.g. `docker compose -p x -f a.yml`")
	flag.StringVar(&c.project, "project", "", "Compose project name (resource sampling)")
	flag.StringVar(&c.chaos, "chaos", "", "offset:action:service,... relative to the start of the measured window")
	flag.StringVar(&c.label, "label", "run", "label in the output")
	flag.StringVar(&c.webkitRef, "webkit-ref", "", "recorded in the summary")
	flag.StringVar(&c.pluginSHA, "plugin-sha", "", "recorded in the summary")
	flag.StringVar(&c.tamper, "tamper-evidence", tamperNone, "audit.tamper_evidence the stack runs with (none or hash_chain); recorded, and checked against the events at the end")
	flag.StringVar(&c.cpuLimits, "cpu-limits", "", "container CPU limits, recorded in the summary")
	flag.Parse()
	if c.tamper != tamperNone && c.tamper != tamperHashChain {
		log.Fatalf("-tamper-evidence %q is not none or hash_chain", c.tamper)
	}
	c.endpoints = strings.Split(base, ",")
	if strings.Contains(composeStr, "\x1f") {
		c.compose = strings.Split(composeStr, "\x1f") // load.sh separates the words with US so a path may hold spaces
	} else {
		c.compose = strings.Fields(composeStr)
	}
	if len(c.endpoints) == 0 || c.endpoints[0] == "" || c.inviteAdmin == "" || c.inviteReviewer == "" || c.pg == "" || c.out == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, c); err != nil {
		log.Fatalf("loadgen: %v", err)
	}
}

func profileOf(c *cfg) func(int) profile {
	// Deterministic spread: every host index maps to a profile by its position in a repeating pattern.
	return func(i int) profile {
		slow := int(1 / max(c.slowFrac, 1e-9))
		drop := int(1 / max(c.dropFrac, 1e-9))
		switch {
		case c.dropFrac > 0 && i%drop == drop/2:
			return profDrop
		case c.slowFrac > 0 && i%slow == 1:
			return profSlow
		}
		return profFast
	}
}

func run(ctx context.Context, c *cfg) error {
	if err := os.MkdirAll(c.out, 0o755); err != nil {
		return err
	}
	steps, err := parseChaos(c.chaos)
	if err != nil {
		return err
	}
	// A step after the end of the measured window would only hold the run open.
	inWindow := steps[:0]
	for _, st := range steps {
		if st.Offset < c.duration {
			inWindow = append(inWindow, st)
		} else {
			log.Printf("chaos step %s:%s:%s is after the measured window and is skipped", st.Offset, st.Action, st.Service)
		}
	}
	steps = inWindow
	db, err := pgxpool.New(ctx, c.pg)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err = db.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pg_stat_statements`); err != nil {
		log.Printf("pg_stat_statements unavailable: %v", err)
	}
	w := &world{rec: newRecorder(), endpoints: c.endpoints, caFile: c.ca, poll: c.poll, runnerJitter: c.runnerJitter, renewBefore: renewBefore, renewTestAfter: c.renewTestAfter, dropFor: 150 * time.Second,
		slowMin: 35 * time.Second, slowMax: 100 * time.Second,
		owner: map[string]string{}, started: map[string]int{}, targets: map[string]int{}, dropIDs: map[string]bool{}}
	prof := profileOf(c)
	logf := func(f string, a ...any) { log.Printf("[%s] "+f, append([]any{c.label}, a...)...) }

	logf("bootstrap: %d hosts against %d replica(s)", c.hosts, len(c.endpoints))
	t := time.Now()
	fx, err := bootstrap(ctx, c, w, c.hosts, prof)
	if err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}
	logf("bootstrap done in %s (%d enrolled)", fmtDur(time.Since(t)), w.enrolled.Load())

	runCtx, stopRunners := context.WithCancel(ctx)
	var wg sync.WaitGroup
	profiles := map[string]profile{}
	for _, r := range fx.runners {
		profiles[r.id] = r.prof
		wg.Add(1)
		go func(r *fakeRunner) { defer wg.Done(); r.run(runCtx) }(r)
	}
	mw, mwErr := newMinuteWriter(w.rec, filepath.Join(c.out, "latency-by-minute.csv"))
	if mwErr != nil {
		stopRunners()
		return mwErr
	}
	mwCtx, stopMW := context.WithCancel(ctx)
	defer stopMW()
	defer mw.close()
	go mw.run(mwCtx)
	if err = waitHeartbeats(ctx, db, fx, c.hosts, 3*time.Minute); err != nil {
		stopRunners()
		return err
	}
	if err = fx.setCatalog(ctx); err != nil {
		stopRunners()
		return fmt.Errorf("catalog: %w", err)
	}
	if err = fx.createJobs(ctx); err != nil {
		stopRunners()
		return fmt.Errorf("jobs: %w", err)
	}
	logf("%d jobs published", len(fx.jobs))
	if c.setupOnly {
		if err = fx.pauseJobs(ctx); err != nil {
			logf("pause: %v", err)
		}
		stopRunners()
		return nil
	}
	if err = fx.admin.elevate(ctx); err != nil {
		logf("re-elevate: %v", err)
	}

	if c.seedOld > 0 {
		if err = seedOldLedger(ctx, db, fx.scopeID, c.seedOld, c.out, logf); err != nil {
			stopRunners()
			return fmt.Errorf("seed-old: %w", err)
		}
	}

	// Timeline: warm-up, then the measured window starts on a minute boundary so burst classes line up.
	start := time.Now()
	measureFrom := start.Add(c.warmup).Truncate(time.Minute).Add(time.Minute)
	measureTo := measureFrom.Add(c.duration)
	logf("measured window %s .. %s", measureFrom.UTC().Format("15:04:05"), measureTo.UTC().Format("15:04:05"))

	bgCtx, stopBG := context.WithCancel(ctx)
	smp := &sampler{}
	var maxLive, maxConn atomic.Int64
	go smp.run(bgCtx, c.project, 5*time.Second)
	go dbSampler(bgCtx, db, &maxLive, &maxConn)
	audit := &auditMonitor{}
	go audit.run(bgCtx, db, time.Second)
	go operator(bgCtx, fx, w)
	go prober(bgCtx, fx, w)
	var events []chaosEvent
	var chaosDone = make(chan struct{})
	go func() {
		defer close(chaosDone)
		if len(steps) > 0 && len(c.compose) > 0 {
			events = runChaos(bgCtx, c.compose, measureFrom, steps, func(ctx context.Context, action string) error {
				if action == "pause" {
					return fx.pauseJobs(ctx)
				}
				return fx.resumeJobs(ctx)
			})
		}
	}()
	if d := time.Until(measureFrom); d > 0 {
		sleepCtx(ctx, d)
	}
	oldStart := countOldAttempts(ctx, db) // before the reset: this scan is not part of the statements the gate reads
	_, _ = db.Exec(ctx, `SELECT pg_stat_statements_reset()`)
	dl0, _ := one[int64](ctx, db, `SELECT deadlocks FROM pg_stat_database WHERE datname=current_database()`)
	cpu0, cpuFrom := selfCPU(), time.Now()
	sleepCtx(ctx, time.Until(measureTo))
	loadgenCPU := float64(selfCPU()-cpu0) / float64(max(time.Since(cpuFrom), time.Millisecond)) * 100
	if ctx.Err() != nil {
		stopBG()
		stopRunners()
		return ctx.Err()
	}
	// pg_stat_statements is read at the end of the window, before the drain and the reconciliation queries of this tool.
	rawStmts, stmtErr := readStatements(context.Background(), db)
	if stmtErr != nil {
		logf("pg_stat_statements unavailable: %v", stmtErr)
	}
	oldEnd := countOldAttempts(context.Background(), db)
	logf("window finished: pausing %d jobs and draining", len(fx.jobs))
	<-chaosDone
	if err = fx.pauseJobs(ctx); err != nil {
		logf("pause: %v", err)
	}
	drainStart := time.Now()
	drained := waitDrain(ctx, db, fx, c.drain)
	logf("drain: settled=%v after %s", drained, fmtDur(time.Since(drainStart)))
	// Let the runners flush their last reports before they stop.
	sleepCtx(ctx, 20*time.Second)
	waitAuditEmpty(ctx, db, c.drain)
	stopBG()
	stopRunners()
	wg.Wait()
	end := time.Now()
	stopMW()
	mw.close()

	dropped := w.droppedAttempts()
	var paused []window
	for i, ev := range events {
		if ev.Action != "pause" {
			continue
		}
		to := end
		for _, later := range events[i+1:] {
			if later.Action == "resume" {
				to = later.Done.Add(time.Minute)
				break
			}
		}
		paused = append(paused, window{ev.At.Add(-time.Minute), to})
	}
	rep, err := reconcile(context.Background(), db, fx, w, start, dropped, profiles, paused, measureTo)
	if err != nil {
		return fmt.Errorf("reconcile: %w", err)
	}
	rep.MaxLiveLeases = maxLive.Load()
	rep.setStatements(splitStatements(rawStmts, 8))
	rep.Retention.OldStart, rep.Retention.OldEnd = oldStart, oldEnd
	if dl, e := one[int64](context.Background(), db, `SELECT deadlocks FROM pg_stat_database WHERE datname=current_database()`); e == nil {
		rep.Deadlocks = dl - dl0
	}
	sum := buildSummary(c, w, rep, smp, events, steps, start, measureFrom, measureTo, end, maxConn.Load(), drained, db)
	samples, sampleErrs := audit.snapshot()
	sum.Audit = &auditReport{Mode: c.tamper, HostCPUs: runtime.NumCPU(), Limits: c.cpuLimits, LoadgenCPUPct: loadgenCPU,
		Window: summarizeAudit(samples, measureFrom, measureTo), Statements: auditStatements(rawStmts), SampleErrors: sampleErrs,
		RefusedWrites: logCount(c.compose, "db", "audit entries queued"), DrainWarnings: logCount(c.compose, "webkit", "plugin audit entries not chained yet")}
	if len(c.endpoints) > 1 {
		sum.Audit.DrainWarnings += max(logCount(c.compose, "webkit2", "plugin audit entries not chained yet"), 0)
	}
	if proof, e := readChainProof(context.Background(), db); e == nil {
		sum.Audit.Proof = &proof
	} else {
		logf("audit chain proof: %v", e)
	}
	auditChecks(sum, sum.Audit)
	if err := audit.writeCSV(filepath.Join(c.out, "audit-samples.csv")); err != nil {
		return err
	}
	if err := writeOutputs(c, sum, w, smp); err != nil {
		return err
	}
	logf("done: %d passed, %d failed, %d not measured; see %s", sum.pass, sum.fail, sum.nm, filepath.Join(c.out, "summary.md"))
	if sum.fail > 0 {
		return errors.New("one or more thresholds failed")
	}
	return nil
}

func (w *world) droppedAttempts() map[string]bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make(map[string]bool, len(w.dropIDs))
	for id := range w.dropIDs {
		out[id] = true
	}
	return out
}

func waitHeartbeats(ctx context.Context, db *pgxpool.Pool, f *fixture, n int, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		got, err := one[int64](ctx, db, `SELECT count(*) FROM cronhub.runners WHERE scope_id=$1 AND last_seen_at IS NOT NULL`, f.scopeID)
		if err == nil && int(got) >= n {
			return nil
		}
		if !sleepCtx(ctx, 2*time.Second) {
			return ctx.Err()
		}
	}
	return fmt.Errorf("not all %d hosts heartbeated within %s", n, limit)
}

// waitDrain returns once no attempt of the run is queued, claimed, running or cancel_requested.
func waitDrain(ctx context.Context, db *pgxpool.Pool, f *fixture, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		n, err := one[int64](ctx, db, `SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 WHERE t.scope_id=$1 AND a.status IN ('queued','claimed','running','cancel_requested')`, f.scopeID)
		if err == nil && n == 0 {
			return true
		}
		if !sleepCtx(ctx, 3*time.Second) {
			return false
		}
	}
	return false
}

// dbSampler watches for a host with two live leases and for the connection count.
func dbSampler(ctx context.Context, db *pgxpool.Pool, live, conns *atomic.Int64) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := one[int64](ctx, db, `SELECT count(*) FROM (SELECT t.runner_id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 WHERE a.status IN ('claimed','running','cancel_requested') AND a.lease_until>clock_timestamp() GROUP BY 1 HAVING count(*)>1) x`); err == nil && n > live.Load() {
				live.Store(n)
			}
			if n, err := one[int64](ctx, db, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database()`); err == nil && n > conns.Load() {
				conns.Store(n)
			}
		}
	}
}

// operator is the human in the UI: job list, run history and overview once a second, for the whole window.
func operator(ctx context.Context, f *fixture, w *world) {
	paths := map[string]string{
		"ui_jobs":     "/cronhub/jobs" + f.scopeQuery() + "&page_size=50",
		"ui_runs":     "/cronhub/runs" + f.scopeQuery() + "&page_size=50",
		"ui_overview": "/cronhub/overview" + f.scopeQuery(),
	}
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for op, p := range paths {
			start := time.Now()
			res, err := f.admin.do(ctx, "GET", p, nil, nil)
			ms := float32(time.Since(start).Microseconds()) / 1000
			if ctx.Err() != nil {
				return
			}
			s := sample{at: start.UnixMilli(), ms: ms}
			if err != nil {
				s.code = "transport"
			} else {
				s.status = int16(res.Status)
				if res.Status >= 300 {
					var pr struct {
						Code string `json:"code"`
					}
					_ = json.Unmarshal(res.Body, &pr)
					s.code = pr.Code
				}
			}
			w.rec.add(op, s)
		}
	}
}

// prober fires the cross-host probes (threshold C4) every 20 s.
func prober(ctx context.Context, f *fixture, w *world) {
	if len(f.runners) < 2 {
		return
	}
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		a, b := rand.IntN(len(f.runners)), rand.IntN(len(f.runners))
		if a != b {
			w.probe(ctx, f.runners[a], f.runners[b])
		}
	}
}
