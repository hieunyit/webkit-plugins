package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Tests of the Local overlap policy (docs/architecture/managed-scripts.md 3.2 and 3.3, PR R2). They run on the fake
// clock and the fake center of local_linux_test.go; nothing here waits for wall time.

// runGates replaces the task of the fixture with one whose runs the test finishes one by one. Runs are numbered in the
// order they start. started and ended carry one token per run, so a test waits on a channel, never on a timer.
type runGates struct {
	mu      sync.Mutex
	gates   []chan outcome
	done    map[int]bool
	started chan int
	ended   chan struct{}
}

func (f *localFixture) gateRuns() *runGates {
	g := &runGates{started: make(chan int, 64), ended: make(chan struct{}, 64), done: map[int]bool{}}
	f.t.Cleanup(g.finishAll) // runs a failed test left blocked end here, before the state directory is removed
	f.r.runTask = func(ctx context.Context, _ task, _ int, _ []*regexp.Regexp) outcome {
		ch := make(chan outcome, 1)
		g.mu.Lock()
		n := len(g.gates)
		g.gates = append(g.gates, ch)
		g.mu.Unlock()
		g.started <- n
		select {
		case out := <-ch:
			return out
		case <-ctx.Done():
			return outcome{status: "unknown"}
		}
	}
	f.s.runEnded = func(string) { g.ended <- struct{}{} }
	return g
}

func (g *runGates) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.gates)
}

// wait blocks until the next run has started and returns its number.
func (g *runGates) wait(t *testing.T) int {
	t.Helper()
	return <-g.started
}

// finish ends run n with the result and waits until its goroutine is done with the scheduler state.
func (g *runGates) finish(n int, out outcome) {
	g.mu.Lock()
	ch := g.gates[n]
	g.done[n] = true
	g.mu.Unlock()
	ch <- out
	<-g.ended
}

// finishAll ends every run that is still blocked.
func (g *runGates) finishAll() {
	for n := 0; n < g.count(); n++ {
		g.mu.Lock()
		done := g.done[n]
		g.mu.Unlock()
		if !done {
			g.finish(n, ok())
		}
	}
}

func ok() outcome { return outcome{status: "succeeded", exitCode: ptrInt(0), log: "ok\n"} }

func (f *localFixture) overlapJob(policy string, parallel, maxRun int) *runGates {
	f.t.Helper()
	f.center.overlap = &overlapFields{policy: policy, parallel: parallel, maxRun: maxRun}
	f.own()
	return f.gateRuns()
}

// at moves the fake clock to the given minute and second of 10:xx and runs one scheduler pass.
func (f *localFixture) at(minute, second int) {
	f.t.Helper()
	target := time.Date(2026, 3, 2, 10, minute, second, 0, time.UTC)
	f.advance(target.Sub(f.nowT()))
	f.tick()
}

func (f *localFixture) reportsOf(status string) []localReport {
	f.s.flush(f.t.Context())
	f.center.mu.Lock()
	defer f.center.mu.Unlock()
	var out []localReport
	for _, r := range f.center.reports {
		if r.Status == status {
			out = append(out, r)
		}
	}
	return out
}

func minuteOf(t time.Time) string { return t.Format("15:04") }

func TestLocalSkipPolicyInFormat3SkipsTheOverlappingTick(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("skip", 1, 3600)
	f.at(2, 20)
	g.wait(t)
	f.at(3, 20) // the run is still going: skipped, never queued
	if job := f.s.st.Jobs[testJob]; job.Pending != nil || len(job.Runs) != 1 {
		t.Fatalf("skip keeps no pending tick: %+v", job)
	}
	g.finish(0, ok())
	f.at(4, 20)
	g.wait(t)
	g.finish(1, ok())
	f.settle()
	if got := strings.Join(f.statuses(), ","); got != "10:02:succeeded,10:03:skipped_overlap,10:04:succeeded" {
		t.Fatalf("reports: %s", got)
	}
}

// queue keeps the oldest pending tick, skips the later ones, and starts the pending one when its predecessor ends.
func TestLocalQueueKeepsTheOldestPendingTickAndStartsItAfterThePredecessor(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("queue", 1, 3600)
	f.at(2, 20)
	g.wait(t)
	f.at(3, 20)
	job := f.s.st.Jobs[testJob]
	p := job.Pending
	if p == nil || minuteOf(p.Tick) != "10:03" || !p.NotAfter.Equal(p.Tick.Add(3600*time.Second+300*time.Second)) {
		t.Fatalf("the first overlapping tick is pending until tick + max run + 300 s: %+v", p)
	}
	f.at(4, 20)
	f.at(5, 20)
	if job.Pending == nil || minuteOf(job.Pending.Tick) != "10:03" {
		t.Fatal("the oldest pending tick is kept")
	}
	if len(job.Runs) != 1 {
		t.Fatal("nothing starts behind a run in flight")
	}
	g.finish(0, ok()) // promotes the pending tick at the clock of the end of run 0
	g.wait(t)
	if len(job.Runs) != 1 || minuteOf(job.Runs[0].Tick) != "10:03" || job.Pending != nil {
		t.Fatalf("the pending tick started: %+v", job)
	}
	g.finish(1, ok())
	f.settle()
	if got := strings.Join(f.statuses(), ","); got != "10:02:succeeded,10:03:succeeded,10:04:skipped_overlap,10:05:skipped_overlap" {
		t.Fatalf("reports: %s", got)
	}
	reports := f.reportsOf("succeeded")
	// scheduled_for stays the tick, started_at is the real start of the pending run.
	if got := reports[1]; minuteOf(got.ScheduledFor) != "10:03" || !got.StartedAt.Equal(time.Date(2026, 3, 2, 10, 5, 20, 0, time.UTC)) {
		t.Fatalf("the pending run reports its tick and its real start: %+v", got)
	}
}

func TestLocalQueuePendingTickIsMissedAtItsDeadline(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("queue", 1, 60) // not_after = tick + 60 + 300 s
	f.at(2, 20)
	g.wait(t)
	f.at(3, 20)
	if p := f.s.st.Jobs[testJob].Pending; p == nil || !p.NotAfter.Equal(time.Date(2026, 3, 2, 10, 9, 0, 0, time.UTC)) {
		t.Fatalf("pending: %+v", p)
	}
	for m := 4; m <= 8; m++ {
		f.at(m, 20)
	}
	if f.s.st.Jobs[testJob].Pending == nil {
		t.Fatal("the pending tick waits until not_after")
	}
	f.at(9, 20) // 10:09:20 is past not_after: 10:03 is missed and the freed place takes the current tick
	missed := f.reportsOf("missed")
	if len(missed) != 1 || minuteOf(missed[0].ScheduledFor) != "10:03" || missed[0].StartedAt != nil {
		t.Fatalf("the expired pending tick is reported missed: %+v", missed)
	}
	if p := f.s.st.Jobs[testJob].Pending; p == nil || minuteOf(p.Tick) != "10:09" {
		t.Fatalf("a later tick can be pending again once the place is free: %+v", p)
	}
	g.finish(0, ok())
	g.wait(t)
	g.finish(1, ok())
}

// The offline window is checked when the pending tick would start: past it, the tick is missed even though the
// predecessor ends and its own deadline is far away.
func TestLocalQueuePendingTickIsMissedWhenTheOfflineWindowEnds(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("queue", 1, 3600)
	f.at(2, 20)
	g.wait(t)
	f.at(3, 20)
	for m := 4; m <= 9; m++ {
		f.at(m, 20)
	}
	if f.s.st.Jobs[testJob].Pending == nil {
		t.Fatal("still pending inside the window")
	}
	f.at(10, 20) // window 10:00:20 + 600 s, minus the 5 s margin: over
	if f.s.st.Jobs[testJob].Pending != nil {
		t.Fatal("the expired window drops the pending tick")
	}
	g.finish(0, ok())
	f.s.wg.Wait()
	if n := f.runs(); n != 0 && g.count() != 1 {
		t.Fatalf("nothing starts after the window: %d", g.count())
	}
	missed := f.reportsOf("missed")
	if len(missed) != 1 || minuteOf(missed[0].ScheduledFor) != "10:03" {
		t.Fatalf("missed: %+v", missed)
	}
}

// A predecessor that ends after the window is over must not start the pending tick (the check is at that moment).
func TestLocalQueuePendingTickDoesNotStartAfterTheWindowWhenThePredecessorEndsLate(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("queue", 1, 3600)
	f.at(2, 20)
	g.wait(t)
	f.at(3, 20)
	f.advance(8*time.Minute + 30*time.Second) // 10:11:50, no scheduler pass in between
	g.finish(0, ok())
	if g.count() != 1 || f.s.st.Jobs[testJob].Pending != nil || len(f.s.st.Jobs[testJob].Runs) != 0 {
		t.Fatalf("the pending tick was dropped, not started: %+v", f.s.st.Jobs[testJob])
	}
	if missed := f.reportsOf("missed"); len(missed) != 1 || minuteOf(missed[0].ScheduledFor) != "10:03" {
		t.Fatalf("missed: %+v", missed)
	}
}

func TestLocalStopDropsThePendingTickAndLetsTheRunFinish(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("queue", 1, 3600)
	f.at(2, 20)
	g.wait(t)
	f.at(3, 20)
	if f.s.st.Jobs[testJob].Pending == nil {
		t.Fatal("pending")
	}
	f.center.state = "stop"
	f.sync()
	job := f.s.st.Jobs[testJob]
	if job.Pending != nil || job.Phase != phaseStopping || len(job.Runs) != 1 {
		t.Fatalf("a stop drops the pending tick and waits for the run: %+v", job)
	}
	g.finish(0, ok())
	if g.count() != 1 {
		t.Fatal("the pending tick is never started after a stop")
	}
	if job.Phase != phaseStopped {
		t.Fatalf("idle after the run: %s", job.Phase)
	}
	f.sync() // the stopped holding goes out and the center answers stop to it
	if f.s.st.Jobs[testJob] != nil {
		t.Fatal("snapshot dropped")
	}
	last := f.center.holdings[len(f.center.holdings)-1]
	_ = last
	var stopped *localHolding
	for _, hs := range f.center.holdings {
		for i := range hs {
			if hs[i].Status == "stopped" {
				stopped = &hs[i]
			}
		}
	}
	if stopped == nil || stopped.LastFiredTick == nil || minuteOf(*stopped.LastFiredTick) != "10:03" {
		t.Fatalf("the dropped tick counts as handled in last_fired_tick: %+v", stopped)
	}
	if missed := f.reportsOf("missed"); len(missed) != 1 || minuteOf(missed[0].ScheduledFor) != "10:03" {
		t.Fatalf("missed: %+v", missed)
	}
}

func TestLocalPauseAndHoldDropThePendingTick(t *testing.T) {
	for _, state := range []string{"pause", "hold"} {
		t.Run(state, func(t *testing.T) {
			f := newLocalFixture(t)
			g := f.overlapJob("queue", 1, 3600)
			f.at(2, 20)
			g.wait(t)
			f.at(3, 20)
			f.center.state = state
			f.sync()
			if f.s.st.Jobs[testJob].Pending != nil {
				t.Fatalf("%s drops the pending tick", state)
			}
			g.finish(0, ok())
			if g.count() != 1 {
				t.Fatal("nothing starts while the job does not own its schedule")
			}
			if missed := f.reportsOf("missed"); len(missed) != 1 || minuteOf(missed[0].ScheduledFor) != "10:03" {
				t.Fatalf("missed: %+v", missed)
			}
		})
	}
}

func TestLocalDrainDropsThePendingTick(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("queue", 1, 3600)
	f.at(2, 20)
	g.wait(t)
	f.at(3, 20)
	f.r.draining.Store(true)
	f.at(3, 40)
	if f.s.st.Jobs[testJob].Pending != nil {
		t.Fatal("a draining runner starts nothing, so the pending tick is dropped")
	}
	g.finish(0, ok())
	if missed := f.reportsOf("missed"); len(missed) != 1 {
		t.Fatalf("missed: %+v", missed)
	}
}

// An unknown run blocks every policy: the job holds, the pending tick is reported missed and nothing starts behind it.
func TestLocalUnknownRunBlocksEveryPolicy(t *testing.T) {
	for _, policy := range []string{"skip", "queue", "parallel"} {
		t.Run(policy, func(t *testing.T) {
			f := newLocalFixture(t)
			parallel := 1
			if policy == "parallel" {
				parallel = 3
			}
			g := f.overlapJob(policy, parallel, 3600)
			f.at(2, 20)
			g.wait(t)
			f.at(3, 20)
			if policy == "parallel" {
				g.wait(t)
			}
			f.at(4, 20)
			if policy == "parallel" {
				g.wait(t)
			}
			g.finish(0, outcome{status: "unknown"})
			job := f.s.st.Jobs[testJob]
			if job.Phase != phaseHold || job.Pending != nil {
				t.Fatalf("hold and no pending tick after an unknown run: %+v", job)
			}
			started := g.count()
			f.at(5, 20)
			f.at(6, 20)
			if g.count() != started {
				t.Fatal("nothing starts while an unknown run is unresolved")
			}
			if len(f.reportsOf("unknown")) != 1 {
				t.Fatalf("the unknown run is reported once: %v", f.statuses())
			}
			if policy == "queue" {
				if missed := f.reportsOf("missed"); len(missed) != 1 || minuteOf(missed[0].ScheduledFor) != "10:03" {
					t.Fatalf("the pending tick behind the unknown run is missed: %+v", missed)
				}
			}
			// The center resolves the attempt and answers run again.
			f.center.state = "run"
			f.sync()
			f.at(8, 20)
			g.wait(t)
			g.finish(g.count()-1, ok())
		})
	}
}

func TestLocalParallelStartsUpToMaxParallelThenSkips(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("parallel", 3, 3600)
	for m := 2; m <= 4; m++ {
		f.at(m, 20)
		g.wait(t)
	}
	if n := len(f.s.st.Jobs[testJob].Runs); n != 3 {
		t.Fatalf("three runs in flight: %d", n)
	}
	f.at(5, 20) // the fourth: over max_parallel
	if n := len(f.s.st.Jobs[testJob].Runs); n != 3 {
		t.Fatalf("never more than max_parallel: %d", n)
	}
	g.finish(1, ok())
	f.at(6, 20)
	g.wait(t)
	if n := len(f.s.st.Jobs[testJob].Runs); n != 3 {
		t.Fatalf("a freed place is used by the next tick: %d", n)
	}
	for _, n := range []int{0, 2, 3} {
		g.finish(n, ok())
	}
	f.settle()
	if got := strings.Join(f.statuses(), ","); got != "10:02:succeeded,10:03:succeeded,10:04:succeeded,10:05:skipped_overlap,10:06:succeeded" {
		t.Fatalf("reports: %s", got)
	}
}

func TestLocalParallelStaysInsideTheLocalPoolAndMaxTasks(t *testing.T) {
	for name, exec := range map[string]executionConfig{
		"local_slots": {LocalSlots: 2},
		"max_tasks":   {LocalSlots: 8, MaxTasks: 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLocalFixture(t)
			f.r.config.Execution = exec
			g := f.overlapJob("parallel", 4, 3600)
			f.at(2, 20)
			g.wait(t)
			f.at(3, 20)
			g.wait(t)
			f.at(4, 20) // inside max_parallel, but no free token in the pool
			if n := len(f.s.st.Jobs[testJob].Runs); n != 2 {
				t.Fatalf("the pool caps the runs: %d", n)
			}
			g.finish(0, ok())
			g.finish(1, ok())
			f.settle()
			if got := strings.Join(f.statuses(), ","); got != "10:02:succeeded,10:03:succeeded,10:04:skipped_overlap" {
				t.Fatalf("reports: %s", got)
			}
		})
	}
}

// A pending tick that finds the pool full waits for a token, up to its deadline, and is not dropped meanwhile.
func TestLocalQueuePendingTickWaitsForAPoolToken(t *testing.T) {
	f := newLocalFixture(t)
	f.r.config.Execution = executionConfig{LocalSlots: 1}
	g := f.overlapJob("queue", 1, 3600)
	if !f.r.pools().tryAcquire(poolLocal) { // another job holds the only token
		t.Fatal("the pool starts empty")
	}
	f.at(3, 20)
	f.s.mu.Lock()
	job := f.s.st.Jobs[testJob]
	job.Pending = &localPending{Tick: time.Date(2026, 3, 2, 10, 3, 0, 0, time.UTC), EventID: "10000000-0000-4000-8000-0000000000e2", NotAfter: time.Date(2026, 3, 2, 11, 8, 0, 0, time.UTC)}
	f.s.mu.Unlock()
	f.at(4, 20)
	if job.Pending == nil || len(job.Runs) != 0 {
		t.Fatalf("the pending tick waits for a token: %+v", job)
	}
	f.r.pools().release(poolLocal)
	f.at(4, 40)
	g.wait(t)
	if job.Pending != nil || len(job.Runs) != 1 || minuteOf(job.Runs[0].Tick) != "10:03" {
		t.Fatalf("it starts once a token is free: %+v", job)
	}
	g.finish(0, ok())
}

// With a single Local slot the pending tick takes the very token its predecessor gives back, at once (not one pass later).
func TestLocalQueuePendingTickTakesThePredecessorsToken(t *testing.T) {
	f := newLocalFixture(t)
	f.r.config.Execution = executionConfig{LocalSlots: 1}
	g := f.overlapJob("queue", 1, 3600)
	f.at(2, 20)
	g.wait(t)
	f.at(3, 20)
	g.finish(0, ok())
	g.wait(t) // started by the end of run 0, with no scheduler pass in between
	if job := f.s.st.Jobs[testJob]; job.Pending != nil || len(job.Runs) != 1 || minuteOf(job.Runs[0].Tick) != "10:03" {
		t.Fatalf("the pending tick started on the freed token: %+v", job)
	}
	g.finish(1, ok())
}

// A suspended runner (clock anomaly) cannot trust its clock: the pending tick is dropped, not started later.
func TestLocalSuspensionDropsThePendingTick(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("queue", 1, 3600)
	f.at(2, 20)
	g.wait(t)
	f.at(3, 20)
	f.s.mu.Lock()
	f.s.st.Suspended = "the clock differs from the server by 5m0s"
	f.s.mu.Unlock()
	f.at(3, 40)
	if f.s.st.Jobs[testJob].Pending != nil {
		t.Fatal("suspension drops the pending tick")
	}
	g.finish(0, ok())
	if g.count() != 1 {
		t.Fatal("nothing starts while suspended")
	}
	if missed := f.reportsOf("missed"); len(missed) != 1 || minuteOf(missed[0].ScheduledFor) != "10:03" {
		t.Fatalf("missed: %+v", missed)
	}
}

// A snapshot that replaces the held one never makes a waiting pending tick vanish without its report.
func TestLocalReplacedSnapshotReportsThePendingTickMissed(t *testing.T) {
	f := newLocalFixture(t)
	f.overlapJob("queue", 1, 3600)
	f.s.mu.Lock()
	f.s.st.Jobs[testJob].Pending = &localPending{Tick: time.Date(2026, 3, 2, 10, 3, 0, 0, time.UTC), EventID: "10000000-0000-4000-8000-0000000000e3", NotAfter: time.Date(2026, 3, 2, 11, 8, 0, 0, time.UTC)}
	f.s.mu.Unlock()
	f.center.overlap = &overlapFields{policy: "queue", parallel: 1, maxRun: 7200} // another revision of the job
	f.center.state = "offer"
	f.sync()
	job := f.s.st.Jobs[testJob]
	if job.Pending != nil || job.MaxRunSeconds != 7200 || job.Phase != phaseOffered {
		t.Fatalf("the new snapshot is held and the pending tick is gone: %+v", job)
	}
	if missed := f.reportsOf("missed"); len(missed) != 1 || missed[0].EventID != "10000000-0000-4000-8000-0000000000e3" {
		t.Fatalf("missed: %+v", missed)
	}
}

func TestLocalRestartTurnsRunsIntoUnknownAndThePendingTickIntoMissed(t *testing.T) {
	f := newLocalFixture(t)
	f.center.overlap = &overlapFields{policy: "queue", parallel: 1, maxRun: 3600}
	f.own()
	f.release = make(chan struct{})
	f.at(2, 20)
	f.at(3, 20) // pending behind the run in flight
	job := f.s.st.Jobs[testJob]
	if len(job.Runs) != 1 || job.Pending == nil {
		t.Fatalf("run and pending are durable: %+v", job)
	}
	run, pending := job.Runs[0], *job.Pending
	f.crash()
	if job := f.s.st.Jobs[testJob]; job.Phase != phaseHold || job.Pending != nil || len(job.Runs) != 0 {
		t.Fatalf("hold, nothing in flight: %+v", job)
	}
	unknown, missed := f.reportsOf("unknown"), f.reportsOf("missed")
	if len(unknown) != 1 || unknown[0].EventID != run.EventID || len(missed) != 1 || missed[0].EventID != pending.EventID || !missed[0].ScheduledFor.Equal(pending.Tick) {
		t.Fatalf("unknown %+v missed %+v", unknown, missed)
	}
}

// A state file of the runner before R2 has a single "running" marker and no policy: it loads as one unknown run, and the
// job behaves as skip.
func TestLocalStateFileOfAnEarlierRunnerLoads(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.s.mu.Lock()
	job := f.s.st.Jobs[testJob]
	job.Runs = nil
	job.Running = &localRun{Tick: time.Date(2026, 3, 2, 10, 2, 0, 0, time.UTC), EventID: "10000000-0000-4000-8000-0000000000e1", StartedAt: time.Date(2026, 3, 2, 10, 2, 1, 0, time.UTC)}
	err := f.s.saveLocked()
	f.s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(f.dir, localDir, localStateFile))
	if !strings.Contains(string(data), `"running"`) || strings.Contains(string(data), `"concurrency_policy"`) {
		t.Fatalf("the legacy shape: %s", data)
	}
	f.restart()
	got := f.s.st.Jobs[testJob]
	if got.Phase != phaseHold || got.Running != nil || len(got.Runs) != 0 || got.policy() != policySkip || got.maxRuns() != 1 {
		t.Fatalf("loaded: %+v", got)
	}
	if unknown := f.reportsOf("unknown"); len(unknown) != 1 || unknown[0].EventID != "10000000-0000-4000-8000-0000000000e1" {
		t.Fatalf("unknown: %+v", unknown)
	}
	if strings.Contains(readFile(t, filepath.Join(f.dir, localDir, localStateFile)), `"running"`) {
		t.Fatal("the legacy marker is never written again")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The deadline of a Local run: the smallest of the catalog timeout, the grant's maximum and the machine cap, counted
// from the start. A grant without the field (format 1) is capped at 3600 s.
func TestLocalRunDeadline(t *testing.T) {
	cases := []struct {
		name             string
		overlap          *overlapFields
		catalog, machine int
		want             time.Duration
	}{
		{"grant below catalog", &overlapFields{"skip", 1, 120}, 3600, 21600, 120 * time.Second},
		{"catalog below grant", &overlapFields{"skip", 1, 7200}, 600, 21600, 600 * time.Second},
		{"long grant", &overlapFields{"queue", 1, 10800}, 21600, 21600, 3 * time.Hour},
		{"machine cap below grant", &overlapFields{"skip", 1, 7200}, 7200, 1800, 1800 * time.Second},
		// No maximum in the grant: capped at 3600 s, the value the center assumes for format 1 in its sibling horizon.
		{"format 1 is capped at 3600 s", nil, 7200, 21600, time.Hour},
		{"format 1 below the cap keeps the catalog timeout", nil, 600, 21600, 600 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newLocalFixture(t)
			f.r.config.Tasks[0].TimeoutSeconds = c.catalog
			f.r.config.Execution = executionConfig{MaxRunSeconds: c.machine}
			f.center.overlap = c.overlap
			f.own()
			var mu sync.Mutex
			var armed []time.Duration
			f.s.afterFunc = func(d time.Duration, fn func()) *time.Timer {
				mu.Lock()
				armed = append(armed, d)
				mu.Unlock()
				return time.AfterFunc(24*time.Hour, fn) // stopped when the run ends, never fires
			}
			f.at(2, 20)
			f.settle()
			mu.Lock()
			defer mu.Unlock()
			if len(armed) != 1 || armed[0] != c.want {
				t.Fatalf("armed %v, want %v", armed, c.want)
			}
		})
	}
}

// A long run is never cut by the offline window: expiry only stops new starts (local-mode.md 2.3).
func TestLocalLongRunOutlivesTheOfflineWindow(t *testing.T) {
	f := newLocalFixture(t)
	g := f.overlapJob("skip", 1, 21600)
	f.at(2, 20)
	g.wait(t)
	f.advance(3 * time.Hour)
	f.tick()
	if len(f.s.st.Jobs[testJob].Runs) != 1 {
		t.Fatal("the run in flight survives the expiry")
	}
	g.finish(0, outcome{status: "timed_out", exitCode: ptrInt(-1)})
	if got := f.reportsOf("timed_out"); len(got) != 1 || minuteOf(got[0].ScheduledFor) != "10:02" || got[0].FinishedAt == nil {
		t.Fatalf("the late result is reported with its tick: %+v", got)
	}
}

func TestLocalDigestFormat3MatchesTheServerVector(t *testing.T) {
	queue, one, par, three, seven2, hour := "queue", 1, "parallel", 3, 7200, 3600
	g := localGrant{JobID: "11111111-1111-1111-1111-111111111111", RevisionID: "22222222-2222-2222-2222-222222222222", Dialect: cronDialect, RulesVersion: cronRulesVersion,
		Schedule: "*/5 * * * *", Timezone: "Asia/Ho_Chi_Minh", TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "2", OfflineTTL: 600,
		MaxRunSeconds: &seven2, ConcurrencyPolicy: &queue, MaxParallel: &one}
	if got := localDigestOf(g); got != "33864191d55013f9ac03cecd8ac182be799a614998e5ee67464dbf37fa13cf01" {
		t.Fatal(got)
	}
	g.MaxRunSeconds, g.ConcurrencyPolicy, g.MaxParallel = &hour, &par, &three
	if got := localDigestOf(g); got != "9cf88189dfedfb117ced7198203abed476563f72771871a6806a96199046f9a1" {
		t.Fatal(got)
	}
	// Format 1 is untouched and a partial format 3 has no digest at all.
	g.MaxRunSeconds, g.ConcurrencyPolicy, g.MaxParallel = nil, nil, nil
	if got := localDigestOf(g); got != "dd32cc1e3aa82bb1da28da646ff2ccde19c0252a35abb93eb5a0d0b6adc6d66d" {
		t.Fatal(got)
	}
	g.ConcurrencyPolicy = &par
	if got := localDigestOf(g); got != "" {
		t.Fatalf("half a format 3 grant: %q", got)
	}
}

func TestLocalRefusesAMalformedOrTamperedOverlapSnapshot(t *testing.T) {
	f := newLocalFixture(t)
	build := func(policy string, parallel, maxRun int) localGrant {
		g := localGrant{JobID: testJob, RevisionID: testRevision, State: "offer", Schedule: "* * * * *", Timezone: "UTC", Dialect: cronDialect, RulesVersion: cronRulesVersion,
			TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "1", OfflineTTL: 600, MaxRunSeconds: &maxRun, ConcurrencyPolicy: &policy, MaxParallel: &parallel}
		g.Digest = localDigestOf(g)
		return g
	}
	for name, g := range map[string]localGrant{"queue": build("queue", 1, 3600), "parallel": build("parallel", 8, 60), "skip": build("skip", 1, 21600)} {
		if !f.s.acceptSnapshot(g) {
			t.Fatalf("%s is a valid snapshot", name)
		}
	}
	refused := map[string]localGrant{
		"unknown policy":          build("allow", 1, 3600),
		"parallel with one":       build("parallel", 1, 3600),
		"queue with two":          build("queue", 2, 3600),
		"parallel above eight":    build("parallel", 9, 3600),
		"maximum below a minute":  build("skip", 1, 59),
		"maximum above six hours": build("skip", 1, 21601),
	}
	tampered := build("skip", 1, 3600)
	q := "queue"
	tampered.ConcurrencyPolicy = &q // the digest was computed for skip
	refused["policy changed after the digest"] = tampered
	stripped := build("queue", 1, 3600)
	stripped.ConcurrencyPolicy, stripped.MaxParallel, stripped.MaxRunSeconds = nil, nil, nil // a format 3 digest on a format 1 body
	refused["fields stripped"] = stripped
	half := build("queue", 1, 3600)
	half.MaxParallel = nil
	refused["a field missing"] = half
	for name, g := range refused {
		if f.s.acceptSnapshot(g) {
			t.Errorf("%s must be refused", name)
		}
	}
}

func TestLocalAdvertisesTheOverlapCapabilityOnlyWithLocalSchedule(t *testing.T) {
	if caps := advertisedCapabilities(config{}); strings.Join(caps, ",") != "slots/1,long_run/1,cancel_signal/1" {
		t.Fatalf("without Local: %v", caps)
	}
	if caps := advertisedCapabilities(config{LocalSchedule: true}); strings.Join(caps, ",") != "slots/1,long_run/1,cancel_signal/1,local_schedule/1,local_overlap/1,local_run_as/1" {
		t.Fatalf("with Local: %v", caps)
	}
}

// The drain probe counts the runs of the new state shape and of the old one.
func TestInFlightCountsLocalRunsOfBothStateShapes(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, localDir), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, localDir, localStateFile), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"version":1,"jobs":{"a":{"runs":[{"tick":"2026-03-02T10:02:00Z"},{"tick":"2026-03-02T10:03:00Z"}]},"b":{"running":{"tick":"2026-03-02T10:02:00Z"}},"c":{"pending":{}}}}`)
	if _, local, err := inFlight(dir); err != nil || local != 3 {
		t.Fatalf("in flight: %d %v", local, err)
	}
	write(`{"version":1,"jobs":{"a":{"pending":{}}}}`)
	if _, local, err := inFlight(dir); err != nil || local != 0 {
		t.Fatalf("a pending tick is not work in flight: %d %v", local, err)
	}
}

// Wire compatibility. New runner, old server: the requests carry no member an older server would refuse (its bodies are
// decoded strictly), and a grant in format 1 (no overlap members) is accepted as before. Old runner, new server: the
// grant decoder here is strict, which is why the center never sends the new members without the capability.
func TestLocalRequestsKeepTheirShapeForOlderServers(t *testing.T) {
	now := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	keys := func(v any) map[string]bool {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for k := range m {
			out[k] = true
		}
		return out
	}
	allowed := func(got map[string]bool, names ...string) {
		t.Helper()
		ok := map[string]bool{}
		for _, n := range names {
			ok[n] = true
		}
		for k := range got {
			if !ok[k] {
				t.Errorf("a member an older server refuses: %s", k)
			}
		}
	}
	exit := 0
	report := localReport{JobID: testJob, RevisionID: testRevision, EventID: "e", ScheduledFor: now, StartedAt: &now, FinishedAt: &now, Status: "succeeded", ExitCode: &exit, Log: "x", LogTruncated: true}
	allowed(keys(report), "protocol_version", "runner_id", "scope_id", "environment", "job_id", "revision_id", "event_id", "scheduled_for", "started_at", "finished_at", "status", "exit_code", "log", "log_truncated")
	last := now
	allowed(keys(localHolding{JobID: testJob, RevisionID: testRevision, Digest: "d", Status: "active", LastFiredTick: &last}), "job_id", "revision_id", "digest", "status", "last_fired_tick")
}

func TestLocalGrantDecodingIsStrictAndTakesTheOverlapMembers(t *testing.T) {
	reply := func(member string) string {
		return `{"protocol_version":1,"server_time":"2026-03-02T10:00:00Z","grants":[{"job_id":"` + testJob + `","state":"offer"` + member + `}]}`
	}
	var out localSyncReply
	if err := decodeJSON(strings.NewReader(reply(`,"max_run_seconds":3600,"concurrency_policy":"queue","max_parallel":1`)), &out); err != nil {
		t.Fatalf("the overlap members are part of the grant: %v", err)
	}
	if g := out.Grants[0]; *g.MaxRunSeconds != 3600 || *g.ConcurrencyPolicy != "queue" || *g.MaxParallel != 1 {
		t.Fatalf("decoded: %+v", g)
	}
	if err := decodeJSON(strings.NewReader(reply(`,"concurrency_mode":"queue"`)), &localSyncReply{}); err == nil {
		t.Fatal("an unknown member of a grant must be refused")
	}
	if err := decodeJSON(strings.NewReader(reply(``)), &localSyncReply{}); err != nil {
		t.Fatalf("a format 1 grant: %v", err)
	}
}

// Shutdown: the predecessor of a pending tick ends on its own as the scheduler context is cancelled. The pending tick
// never started, so it is reported missed, not promoted into an unknown run.
func TestLocalShutdownDoesNotPromoteThePendingTick(t *testing.T) {
	f := newLocalFixture(t)
	f.center.overlap = &overlapFields{policy: "queue", parallel: 1, maxRun: 3600}
	f.own()
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	started := make(chan struct{}, 4)
	var mu sync.Mutex
	calls := 0
	f.r.runTask = func(c context.Context, _ task, _ int, _ []*regexp.Regexp) outcome {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		started <- struct{}{}
		if n == 1 {
			<-release
			return ok()
		}
		if c.Err() != nil {
			return outcome{status: "unknown"}
		}
		return ok()
	}
	at := func(m, sec int) {
		f.advance(time.Date(2026, 3, 2, 10, m, sec, 0, time.UTC).Sub(f.nowT()))
		f.s.mu.Lock()
		f.s.tickLocked(ctx, f.nowT())
		f.s.mu.Unlock()
	}
	at(2, 20)
	<-started
	at(3, 20)
	if f.s.st.Jobs[testJob].Pending == nil {
		t.Fatal("no pending tick")
	}
	cancel()
	close(release)
	f.settle()
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(f.statuses(), ","); got != "10:02:succeeded,10:03:missed" || calls != 1 {
		t.Fatalf("reports %s, runs started %d", got, calls)
	}
	if f.s.st.Jobs[testJob].Phase != phaseOwned {
		t.Fatalf("no unknown run, so no hold: %s", f.s.st.Jobs[testJob].Phase)
	}
}

// The center may answer run (it has not seen the unknown attempt yet) while the unknown report still waits in the
// spool: the hold stays until the report is delivered.
func TestLocalHoldStaysWhileAnUnknownReportIsUndelivered(t *testing.T) {
	f := newLocalFixture(t)
	f.release = make(chan struct{})
	f.own()
	f.at(2, 20)
	f.crash() // the run in flight becomes an unknown report in the spool and the job is held
	f.center.state = "run"
	f.sync()
	if got := f.s.st.Jobs[testJob].Phase; got != phaseHold {
		t.Fatalf("an undelivered unknown report keeps the hold: %s", got)
	}
	f.at(5, 20)
	if f.runs() != 1 {
		t.Fatalf("nothing starts: %d runs", f.runs())
	}
	f.s.flush(t.Context()) // delivered: the center now holds the job until it is resolved
	f.sync()
	if got := f.s.st.Jobs[testJob].Phase; got != phaseOwned {
		t.Fatalf("after delivery run is honoured: %s", got)
	}
}
