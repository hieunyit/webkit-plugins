package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testJob      = "10000000-0000-4000-8000-0000000000a1"
	testRevision = "10000000-0000-4000-8000-0000000000a2"
)

// fakeCenter plays the server side of sync and report: it hands out the grants the test scripts and keeps what the
// runner reported, deduplicated by event id exactly like the real route.
type fakeCenter struct {
	mu       sync.Mutex
	now      func() time.Time
	skew     time.Duration
	state    string // grant state to answer for the job
	validFor int
	holdings [][]localHolding
	reports  []localReport
	seen     map[string]bool
	down     bool
	refuse   func(localReport) (int, string)
	// overlap, when set, makes the grant a snapshot in format 3 (run maximum and overlap policy).
	overlap *overlapFields
}

type overlapFields struct {
	policy   string
	parallel int
	maxRun   int
}

func (c *fakeCenter) handle(t *testing.T, r *runner) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.down {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		switch {
		case strings.HasSuffix(req.URL.Path, "/local/sync"):
			var body struct {
				Holdings []localHolding `json:"holdings"`
			}
			_ = json.NewDecoder(req.Body).Decode(&body)
			c.holdings = append(c.holdings, body.Holdings)
			server := c.now().Add(c.skew)
			grants := []localGrant{}
			if c.state != "" {
				g := localGrant{JobID: testJob, RevisionID: testRevision, State: c.state, Digest: "", Schedule: "* * * * *", Timezone: "UTC",
					Dialect: cronDialect, RulesVersion: cronRulesVersion, TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "1", OfflineTTL: 600}
				if o := c.overlap; o != nil {
					g.ConcurrencyPolicy, g.MaxParallel, g.MaxRunSeconds = &o.policy, &o.parallel, &o.maxRun
				}
				g.Digest = localDigestOf(g)
				if c.state != "stop" && c.state != "offer" {
					g.EffectiveFrom, g.ValidForSeconds = server, &c.validFor
				}
				if c.state == "stop" {
					g = localGrant{JobID: testJob, RevisionID: testRevision, State: "stop"}
				}
				grants = append(grants, g)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"protocol_version": 1, "server_time": server, "grants": grants})
		case strings.HasSuffix(req.URL.Path, "/local/report"):
			var report localReport
			if err := json.NewDecoder(req.Body).Decode(&report); err != nil {
				t.Error(err)
			}
			if c.refuse != nil {
				if status, code := c.refuse(report); status != 0 {
					w.Header().Set("Content-Type", "application/problem+json")
					w.WriteHeader(status)
					_ = json.NewEncoder(w).Encode(map[string]any{"code": code})
					return
				}
			}
			if c.seen[report.EventID] {
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "duplicate"})
				return
			}
			c.seen[report.EventID] = true
			c.reports = append(c.reports, report)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "recorded"})
		default:
			t.Errorf("unexpected path %s", req.URL.Path)
		}
	}
}

type localFixture struct {
	t       *testing.T
	clockMu sync.Mutex
	now     time.Time
	center  *fakeCenter
	r       *runner
	s       *localScheduler
	dir     string
	mu      sync.Mutex
	ran     []time.Time
	release chan struct{} // when set, runs block until it is closed
	// held receives once for every run blocked on release. Only crash() reads it: it is buffered and leftover tokens
	// are never drained (unbuffered, a run nobody waits for would block forever).
	held   chan struct{}
	result outcome
}

func newLocalFixture(t *testing.T) *localFixture {
	t.Helper()
	f := &localFixture{t: t, held: make(chan struct{}, 64), now: time.Date(2026, 3, 2, 10, 0, 20, 0, time.UTC), result: outcome{status: "succeeded", exitCode: ptrInt(0), log: "ok\n"}}
	f.center = &fakeCenter{now: f.nowT, seen: map[string]bool{}, validFor: 600}
	f.dir = t.TempDir()
	f.r = &runner{
		state: &stateStore{dir: f.dir}, now: f.nowT, jitter: func() float64 { return 0 },
		sleep:  func(context.Context, time.Duration) error { return nil },
		config: config{LogLimitBytes: 4096, LocalSchedule: true, Tasks: []task{{ID: "demo", Version: "1", PolicyID: "policy", PolicyVersion: "1", Executable: "/usr/bin/dash", WorkingDir: "/", TimeoutSeconds: 60}}},
	}
	f.r.runTask = func(ctx context.Context, _ task, _ int, _ []*regexp.Regexp) outcome {
		f.mu.Lock()
		f.ran = append(f.ran, f.nowT())
		release := f.release
		f.mu.Unlock()
		if release != nil {
			f.held <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return outcome{status: "unknown"}
			}
		}
		return f.result
	}
	f.r.client = testHTTPS(t, f.center.handle(t, f.r))
	f.r.client.capabilities = []string{localCapability}
	f.restart()
	return f
}

func ptrInt(v int) *int { return &v }

// restart builds a fresh scheduler over the same state directory, as a process restart does.
func (f *localFixture) restart() {
	f.t.Helper()
	if f.s != nil {
		f.s.wg.Wait()
	}
	f.s = newLocalScheduler(f.r)
	if err := f.s.load(); err != nil {
		f.t.Fatal(err)
	}
}

// crash replaces the scheduler with a fresh one over the same state directory while the old scheduler's run is still
// blocked on f.release, as a process death does. The abandoned goroutine is released and awaited by a cleanup that is
// registered after t.TempDir, so it runs first and nothing writes into the state directory once the test returns.
func (f *localFixture) crash() {
	f.t.Helper()
	// tick only starts the run's goroutine: wait until it is really in flight (blocked on release), or with a single
	// CPU it would only get going after the swap below and run unblocked.
	if f.release == nil {
		f.t.Fatal("crash needs a run held on f.release")
	}
	<-f.held
	old, release := f.s, f.release
	f.mu.Lock()
	f.release = nil // runs started by the new scheduler are not held back
	f.mu.Unlock()
	f.t.Cleanup(func() {
		close(release)
		old.wg.Wait()
	})
	f.s = newLocalScheduler(f.r)
	if err := f.s.load(); err != nil {
		f.t.Fatal(err)
	}
}

func (f *localFixture) nowT() time.Time {
	f.clockMu.Lock()
	defer f.clockMu.Unlock()
	return f.now
}

func (f *localFixture) advance(d time.Duration) {
	f.clockMu.Lock()
	f.now = f.now.Add(d)
	f.clockMu.Unlock()
}

func (f *localFixture) sync() {
	f.t.Helper()
	f.s.sync(f.t.Context())
}

func (f *localFixture) tick() {
	f.t.Helper()
	f.s.mu.Lock()
	if now := f.nowT(); now.After(f.s.st.LastSeen) {
		f.s.st.LastSeen = now
	}
	f.s.tickLocked(f.t.Context(), f.nowT())
	f.s.mu.Unlock()
}

func (f *localFixture) settle() {
	f.t.Helper()
	f.s.wg.Wait()
	f.s.flush(f.t.Context())
}

func (f *localFixture) own() {
	f.t.Helper()
	f.center.state = "offer"
	f.sync()
	f.center.state = "run"
	f.sync()
	if job := f.s.st.Jobs[testJob]; job == nil || job.Phase != phaseOwned {
		f.t.Fatalf("not owned: %+v", job)
	}
}

func (f *localFixture) statuses() []string {
	f.center.mu.Lock()
	defer f.center.mu.Unlock()
	var out []string
	for _, r := range f.center.reports {
		out = append(out, r.ScheduledFor.Format("15:04")+":"+r.Status)
	}
	return out
}

func TestLocalRunsOnlyInsideTheGrantAndReportsEveryTick(t *testing.T) {
	f := newLocalFixture(t)
	// The snapshot is offered first and held, not run (two-phase handover).
	f.center.state = "offer"
	f.sync()
	if job := f.s.st.Jobs[testJob]; job == nil || job.Phase != phaseOffered {
		t.Fatalf("offered snapshot is persisted: %+v", job)
	}
	f.advance(40 * time.Second) // 10:01:00
	f.tick()
	f.settle()
	if len(f.ran) != 0 {
		t.Fatal("an offer is not a grant")
	}
	f.center.state = "run"
	f.sync()
	if holdings := f.center.holdings[len(f.center.holdings)-1]; len(holdings) != 1 || holdings[0].Status != "active" || holdings[0].Digest == "" {
		t.Fatalf("the snapshot was acknowledged: %+v", holdings)
	}
	// Ownership began at 10:01:00; the first tick that is clear of the skew guard is 10:02:00.
	for _, step := range []time.Duration{30 * time.Second, 30 * time.Second, 60 * time.Second, 60 * time.Second} {
		f.advance(step)
		f.tick()
		f.settle()
	}
	if got := f.statuses(); strings.Join(got, ",") != "10:03:succeeded,10:04:succeeded" && strings.Join(got, ",") != "10:02:succeeded,10:03:succeeded,10:04:succeeded" {
		t.Fatalf("reports: %v", got)
	}
	if f.s.spoolCount() != 0 {
		t.Fatal("delivered reports leave the spool")
	}
	// Each report carries its own event id and the run instants.
	f.center.mu.Lock()
	defer f.center.mu.Unlock()
	ids := map[string]bool{}
	for _, r := range f.center.reports {
		if ids[r.EventID] || r.StartedAt == nil || r.FinishedAt == nil || r.Log != "ok\n" || r.JobID != testJob {
			t.Fatalf("report %+v", r)
		}
		ids[r.EventID] = true
	}
}

func TestLocalStopsAtExpiryWhileOffline(t *testing.T) {
	f := newLocalFixture(t)
	f.own() // valid for 600 s from 10:00:20
	f.center.down = true
	for i := 0; i < 20; i++ {
		f.advance(time.Minute)
		f.tick()
		f.settle()
	}
	for _, s := range f.statuses() {
		if s > "10:09" {
			t.Fatalf("a run was reported after the expiry: %v", f.statuses())
		}
	}
	if len(f.ran) == 0 || len(f.ran) > 9 {
		t.Fatalf("it ran offline inside the window only: %d", len(f.ran))
	}
	before := len(f.ran)
	f.advance(time.Hour)
	f.tick()
	f.settle()
	if len(f.ran) != before {
		t.Fatal("an expired runner starts nothing")
	}
	if got := f.s.holdingsLocked(f.nowT())[0].Status; got != "expired" {
		t.Fatalf("holding status %s", got)
	}
	// Back online with a fresh grant: running resumes, the hour in between is not replayed.
	f.center.down = false
	f.sync()
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	if len(f.ran) != before+1 {
		t.Fatalf("exactly one new run, no catch-up: %d -> %d", before, len(f.ran))
	}
}

func TestLocalStateSurvivesARestartWithoutACatchUpBurst(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	ran := len(f.ran)
	before := f.s.st.Jobs[testJob]
	f.restart()
	after := f.s.st.Jobs[testJob]
	if after == nil || after.Digest != before.Digest || after.Phase != phaseOwned || !after.ValidUntil.Equal(before.ValidUntil) {
		t.Fatalf("state lost: %+v", after)
	}
	// A restart never extends the window.
	if !after.ValidUntil.Equal(before.ValidUntil) {
		t.Fatal("validity is absolute")
	}
	f.advance(5 * time.Minute) // the process was down for five minutes
	f.tick()
	f.settle()
	if len(f.ran) != ran+1 {
		t.Fatalf("only the current minute runs after a restart: %d -> %d", ran, len(f.ran))
	}
	missed := 0
	for _, s := range f.statuses() {
		if strings.HasSuffix(s, ":missed") {
			missed++
		}
	}
	if missed != 4 {
		t.Fatalf("the skipped minutes are reported missed, not run: %v", f.statuses())
	}
}

func TestLocalRunInFlightAtRestartIsReportedUnknownOnce(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.release = make(chan struct{})
	f.advance(2 * time.Minute)
	f.tick() // a run starts and is still going when the process dies
	job := f.s.st.Jobs[testJob]
	if len(job.Runs) != 1 {
		t.Fatal("the run is durable before it starts")
	}
	run := job.Runs[0]
	// Simulate the crash: the goroutine never gets to write a result, a new process loads the state.
	f.crash()
	f.s.flush(t.Context())
	f.center.mu.Lock()
	defer f.center.mu.Unlock()
	var unknown []localReport
	for _, r := range f.center.reports {
		if r.Status == "unknown" {
			unknown = append(unknown, r)
		}
	}
	if len(unknown) != 1 || unknown[0].EventID != run.EventID || !unknown[0].ScheduledFor.Equal(run.Tick) || unknown[0].FinishedAt != nil {
		t.Fatalf("unknown report: %+v", unknown)
	}
	if len(f.s.st.Jobs[testJob].Runs) != 0 {
		t.Fatal("the marker is cleared")
	}
}

func TestLocalPauseStopsFiringWithoutReplay(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.advance(2 * time.Minute)
	f.center.state = "pause"
	f.sync()
	if got := f.s.holdingsLocked(f.nowT())[0].Status; got != "paused" {
		t.Fatalf("pause is acknowledged by status: %s", got)
	}
	ran := len(f.ran)
	for i := 0; i < 5; i++ {
		f.advance(time.Minute)
		f.tick()
		f.settle()
	}
	if len(f.ran) != ran {
		t.Fatal("a paused job fires nothing")
	}
	f.center.state = "run"
	f.sync()
	f.tick()
	f.settle()
	if len(f.ran) != ran || len(f.statuses()) != ran {
		t.Fatalf("resume replays nothing and records no missed ticks: %v", f.statuses())
	}
}

func TestLocalSuspendsOnClockAnomaly(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	// The center's clock differs by five minutes: no new run is started and nothing is extended.
	f.center.skew = 5 * time.Minute
	f.sync()
	if f.s.st.Suspended == "" {
		t.Fatal("suspended on skew")
	}
	if got := f.s.holdingsLocked(f.nowT())[0].Status; got != "suspended" {
		t.Fatalf("status %s", got)
	}
	ran := len(f.ran)
	f.advance(3 * time.Minute)
	f.tick()
	f.settle()
	if len(f.ran) != ran {
		t.Fatal("a suspended runner runs nothing")
	}
	f.center.skew = 0
	f.sync()
	if f.s.st.Suspended != "" {
		t.Fatal("resumed once the clocks agree")
	}
	// A clock that jumps backwards also suspends, and the suspension survives a restart.
	f.advance(-10 * time.Minute)
	f.s.mu.Lock()
	f.s.st.LastSeen = f.nowT().Add(10 * time.Minute)
	f.s.mu.Unlock()
	f.s.step(t.Context())
	if f.s.st.Suspended == "" {
		t.Fatal("suspended on a backwards clock")
	}
}

func TestLocalRefusesGrantsItCannotTrust(t *testing.T) {
	f := newLocalFixture(t)
	f.center.state = "offer"
	for name, mutate := range map[string]func(*localGrant){
		"digest":  func(g *localGrant) { g.Schedule = "* * * * 1" },
		"dialect": func(g *localGrant) { g.Dialect = "other"; g.Digest = localDigestOf(*g) },
		"task":    func(g *localGrant) { g.TaskID = "ghost"; g.Digest = localDigestOf(*g) },
		"zone":    func(g *localGrant) { g.Timezone = "Not/AZone"; g.Digest = localDigestOf(*g) },
	} {
		g := localGrant{JobID: testJob, RevisionID: testRevision, State: "offer", Schedule: "* * * * *", Timezone: "UTC", Dialect: cronDialect, RulesVersion: 1,
			TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "1", OfflineTTL: 600}
		g.Digest = localDigestOf(g)
		mutate(&g)
		f.s.mu.Lock()
		f.s.applyLocked(g, f.nowT(), f.nowT(), true)
		held := len(f.s.st.Jobs)
		f.s.mu.Unlock()
		if held != 0 {
			t.Fatalf("%s: an untrusted grant was accepted", name)
		}
	}
}

func TestLocalSkipsOverlapAndHonoursStop(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.release = make(chan struct{})
	f.advance(2 * time.Minute)
	f.tick() // run in flight
	f.advance(time.Minute)
	f.tick() // the next tick finds it still running
	f.center.state = "stop"
	f.sync()
	if job := f.s.st.Jobs[testJob]; job == nil || job.Phase != phaseStopping {
		t.Fatal("a stop waits for the run in flight")
	}
	close(f.release)
	f.s.wg.Wait()
	f.sync()
	if f.s.st.Jobs[testJob] != nil {
		t.Fatal("dropped once idle")
	}
	f.s.flush(t.Context())
	var overlap bool
	f.center.mu.Lock()
	for _, r := range f.center.reports {
		overlap = overlap || r.Status == "skipped_overlap"
	}
	f.center.mu.Unlock()
	if !overlap {
		t.Fatalf("overlap is recorded: %v", f.statuses())
	}
}

func TestLocalReportDeliveryOrderRetryAndRejection(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.center.down = true
	for i := 0; i < 3; i++ {
		f.advance(time.Minute)
		f.tick()
		f.s.wg.Wait()
	}
	if f.s.spoolCount() < 2 {
		t.Fatal("results wait in the durable spool while the center is unreachable")
	}
	f.s.flush(t.Context())
	if f.s.sendFail == 0 {
		t.Fatal("a transient failure backs off")
	}
	f.center.down = false
	first := true
	f.center.refuse = func(r localReport) (int, string) {
		if first {
			first = false
			return http.StatusConflict, "local_report_not_due" // transient: kept
		}
		return 0, ""
	}
	f.s.flush(t.Context())
	if f.s.spoolCount() == 0 {
		t.Fatal("not-due is retried, so the entry stays only for that round")
	}
	f.s.flush(t.Context())
	if f.s.spoolCount() != 0 {
		t.Fatal("delivered")
	}
	got := f.statuses()
	for i := 1; i < len(got); i++ {
		if got[i] < got[i-1] {
			t.Fatalf("oldest first: %v", got)
		}
	}
	// A permanent refusal moves the report aside as an audit copy and unblocks the queue.
	f.center.refuse = func(localReport) (int, string) { return http.StatusConflict, "local_report_refused" }
	f.advance(time.Minute)
	f.tick()
	f.s.wg.Wait()
	f.s.flush(t.Context())
	if f.s.spoolCount() != 0 {
		t.Fatal("refused report left the spool")
	}
	entries, _ := os.ReadDir(filepath.Join(f.dir, localDir, rejectedDir))
	if len(entries) != 1 {
		t.Fatalf("audit copy: %v", entries)
	}
}

func TestLocalSpoolFullStopsStartingRuns(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.center.down = true
	f.s.mu.Lock()
	job := f.s.st.Jobs[testJob]
	for i := 0; i < localMaxSpool; i++ {
		rep := f.s.baseReport(job, f.nowT().Add(-time.Duration(i+1)*time.Hour).Truncate(time.Minute), fmt.Sprintf("10000000-0000-4000-8000-%012d", i), "missed")
		if err := f.s.spool(rep); err != nil {
			t.Fatal(err)
		}
	}
	f.s.mu.Unlock()
	f.advance(2 * time.Minute)
	f.tick()
	f.s.wg.Wait()
	if len(f.ran) != 0 {
		t.Fatal("no run can start when its result could not be kept")
	}
}

// The same vector is pinned by backend TestLocalDigestIsStable: both sides must hash a snapshot identically.
func TestLocalDigestMatchesTheServerVector(t *testing.T) {
	g := localGrant{JobID: "11111111-1111-1111-1111-111111111111", RevisionID: "22222222-2222-2222-2222-222222222222", Dialect: cronDialect, RulesVersion: cronRulesVersion,
		Schedule: "*/5 * * * *", Timezone: "Asia/Ho_Chi_Minh", TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "2", OfflineTTL: 600}
	if got := localDigestOf(g); got != "dd32cc1e3aa82bb1da28da646ff2ccde19c0252a35abb93eb5a0d0b6adc6d66d" {
		t.Fatal(got)
	}
}

// Review finding (single owner on release): the runner trusts a clock up to a minute off, so it may fire a tick label
// before the center's clock reaches it. It must stop at the stop grant, and report the last tick it handled so the
// center never ticks that label itself.
func TestLocalStopReportsTheLastTickAndNothingFiresAfterIt(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.advance(2 * time.Minute) // 10:02:20, ticks 10:02 fires
	f.tick()
	f.settle()
	if len(f.ran) != 1 {
		t.Fatalf("one run: %d", len(f.ran))
	}
	job := f.s.st.Jobs[testJob]
	if !job.LastFired.Equal(time.Date(2026, 3, 2, 10, 2, 0, 0, time.UTC)) {
		t.Fatalf("last fired tick: %v", job.LastFired)
	}
	f.center.state = "stop"
	f.sync()
	if job = f.s.st.Jobs[testJob]; job == nil || job.Phase != phaseStopped {
		t.Fatalf("the stop is applied when received: %+v", job)
	}
	f.advance(2 * time.Minute) // later ticks would fire if the job were still owned
	f.tick()
	f.settle()
	if len(f.ran) != 1 {
		t.Fatal("nothing fires after the stop was received")
	}
	// The acknowledgement carries the last tick; only the answer to it drops the snapshot.
	f.sync()
	f.center.mu.Lock()
	last := f.center.holdings[len(f.center.holdings)-1]
	f.center.mu.Unlock()
	if len(last) != 1 || last[0].Status != "stopped" || last[0].LastFiredTick == nil || !last[0].LastFiredTick.Equal(time.Date(2026, 3, 2, 10, 2, 0, 0, time.UTC)) {
		t.Fatalf("stopped holding: %+v", last)
	}
	if f.s.st.Jobs[testJob] != nil {
		t.Fatal("dropped once the center answered the stopped holding")
	}
	// The tick is also durable across a restart, so a crash between stop and acknowledgement loses nothing.
	f.own()
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	f.restart()
	if got := f.s.st.Jobs[testJob].LastFired; got.IsZero() {
		t.Fatal("the last fired tick survives a restart")
	}
}

// Review finding (restart): an in-flight run becomes unknown, which blocks the machine at the center, so the job must
// not fire before the center answers run again (a tick fired now would be refused and lost, plan line 48).
func TestLocalRestartWithARunInFlightHoldsUntilTheCenterSaysRun(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.release = make(chan struct{})
	f.advance(2 * time.Minute)
	f.tick() // run in flight at the crash
	if job := f.s.st.Jobs[testJob]; job == nil || len(job.Runs) != 1 {
		t.Fatal("the run is durable before it starts")
	}
	f.crash()
	if job := f.s.st.Jobs[testJob]; job == nil || job.Phase != phaseHold {
		t.Fatalf("hold after a restart with a run in flight: %+v", job)
	}
	ran := f.runs()
	f.advance(time.Minute)
	f.tick() // the next minute arrives before the first sync
	f.s.wg.Wait()
	if f.runs() != ran {
		t.Fatal("no tick fires before the first sync")
	}
	f.center.state = "hold" // the unknown attempt is unresolved at the center
	f.sync()
	f.advance(time.Minute)
	f.tick()
	f.s.wg.Wait()
	if f.runs() != ran {
		t.Fatal("still held while the center says hold")
	}
	f.s.flush(t.Context()) // the unknown report is delivered: the center holds the job and later answers run
	f.center.state = "run"
	f.sync()
	f.advance(2 * time.Minute) // the fake center restarts the window at every run grant
	f.tick()
	f.s.wg.Wait()
	if f.runs() != ran+1 {
		t.Fatalf("fires again once the center says run: %d -> %d", ran, f.runs())
	}
}

func (f *localFixture) runs() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.ran)
}

// The center learns the catalog and the capabilities only from a heartbeat, and the first cycle waits a random start
// offset before it. A sync sent in that window grants nothing, and it marks the runner as seen with an empty catalog
// (the e2e "advertises its local catalog" flake), so the schedule does not sync before the first accepted heartbeat.
func TestLocalDoesNotSyncBeforeTheFirstHeartbeat(t *testing.T) {
	f := newLocalFixture(t)
	syncs := func() int {
		f.center.mu.Lock()
		defer f.center.mu.Unlock()
		return len(f.center.holdings)
	}
	f.s.step(t.Context())
	if n := syncs(); n != 0 {
		t.Fatalf("synced %d times before any heartbeat", n)
	}
	f.r.heartbeatSent.Store(true)
	f.s.step(t.Context())
	if n := syncs(); n != 1 {
		t.Fatalf("syncs after the first heartbeat = %d, want 1", n)
	}
}
