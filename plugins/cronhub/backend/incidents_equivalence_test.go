package backend

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The incremental derivation (incidentReconcileSQL over the state tables) must give exactly the incidents of the full
// derivation of CH12 (incidentFullReconcileSQL over the attempts). These tests drive both over randomized attempt
// streams and compare the whole incidents table after every pass.

var equivalenceSeed atomic.Uint64

// equivalenceSeeds are the seeds of the randomized tests. By default a fixed list, so a run is reproducible and a
// failure can be replayed; CRONHUB_EQUIV_SEED=<n> runs only that seed (to replay a failure printed by a run);
// CRONHUB_EQUIV_RANDOM=1 draws a fresh seed per run, which is how -count=N explores more streams.
func equivalenceSeeds(t *testing.T) []uint64 {
	t.Helper()
	if v := os.Getenv("CRONHUB_EQUIV_SEED"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			t.Fatalf("CRONHUB_EQUIV_SEED: %v", err)
		}
		return []uint64{n}
	}
	if os.Getenv("CRONHUB_EQUIV_RANDOM") != "" {
		return []uint64{equivalenceSeed.Add(1)*7919 + uint64(time.Now().UnixNano())}
	}
	return []uint64{1, 2, 3, 4, 5, 6}
}

// incidentDump is the incidents table in a form two runs can be compared on: every column that carries meaning, none
// that is random (the id) or owned by the notifier (notified_at).
func incidentDump(ctx context.Context, q pgx.Tx) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT jsonb_build_object('scope',scope_id,'env',env,'kind',kind,'severity',severity,'subject_type',subject_type,
 'subject_key',subject_key,'job',job_id,'runner',runner_id,'label',subject_label,'status',status,'first',first_seen_at,'last',last_seen_at,
 'event',last_event_at,'n',occurrences,'detail',detail,'version',version,'ack',acknowledged_at,'resolved',resolved_at,'resolution',resolution)::text
 FROM cronhub.incidents ORDER BY scope_id, kind, subject_key, first_seen_at, coalesce(resolved_at,'infinity'), 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// passResult is what one pass leaves behind.
type passResult struct {
	stats incidentStats
	dump  []string
}

// run executes one pass in its own transaction, commits or rolls it back, and reads the incidents inside it.
func (f *incidentFixture) run(full, commit bool) passResult {
	f.t.Helper()
	ctx := f.t.Context()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var r passResult
	if full {
		r.stats, err = reconcileIncidentsFull(ctx, tx, f.now)
	} else {
		r.stats, err = reconcileIncidents(ctx, tx, f.now, nil)
	}
	if err != nil {
		f.t.Fatal(err)
	}
	if r.dump, err = incidentDump(ctx, tx); err != nil {
		f.t.Fatal(err)
	}
	if commit {
		if err = tx.Commit(ctx); err != nil {
			f.t.Fatal(err)
		}
	}
	return r
}

// both runs the oracle and the incremental pass from the same database state: the first in a transaction that is rolled
// back, the second committed. Which one is committed is random, so the history continues from either and both must keep
// agreeing with it.
func (f *incidentFixture) both(rng *rand.Rand, label string) passResult {
	f.t.Helper()
	oracleLeads := rng.IntN(2) == 0
	var oracle, incr passResult
	if oracleLeads {
		incr = f.run(false, false)
		oracle = f.run(true, true)
	} else {
		oracle = f.run(true, false)
		incr = f.run(false, true)
	}
	if incr.stats.Opened != oracle.stats.Opened || incr.stats.Refreshed != oracle.stats.Refreshed || incr.stats.Resolved != oracle.stats.Resolved {
		f.t.Fatalf("%s: stats incremental %+v, full %+v", label, incr.stats, oracle.stats)
	}
	if strings.Join(incr.dump, "\n") != strings.Join(oracle.dump, "\n") {
		f.t.Fatalf("%s: incidents differ\nincremental:\n%s\nfull:\n%s", label, strings.Join(incr.dump, "\n"), strings.Join(oracle.dump, "\n"))
	}
	return incr
}

// stateDrift runs the rebuild in a rolled back transaction and returns how many state rows it would have repaired.
func (f *incidentFixture) stateDrift() int64 {
	f.t.Helper()
	ctx := f.t.Context()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var c [6]int64
	if err = tx.QueryRow(ctx, incidentRebuildSQL, f.now.Add(-incidentStateHorizon)).Scan(&c[0], &c[1], &c[2], &c[3], &c[4], &c[5]); err != nil {
		f.t.Fatal(err)
	}
	var n int64
	for _, v := range c {
		n += v
	}
	return n
}

var randomStatuses = []string{"failed", "failed", "timed_out", "missed", "missed", "succeeded", "succeeded", "succeeded", "cancelled", "skipped_overlap", "unknown"}

func TestIncidentIncrementalPassEqualsFullDerivation(t *testing.T) {
	for _, seed := range equivalenceSeeds(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { incrementalEqualsFull(t, seed) })
	}
}

func incrementalEqualsFull(t *testing.T, seed uint64) {
	t.Logf("seed %d (replay with CRONHUB_EQUIV_SEED=%d)", seed, seed)
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	// Reconcile about every 6 simulated hours, so most passes are incremental and some start with a rebuild.
	prev := incidentReconcileEvery
	incidentReconcileEvery = 6 * time.Hour
	t.Cleanup(func() { incidentReconcileEvery = prev })

	f := newIncidentFixture(t)
	scopes := []uuid.UUID{uuid.New(), uuid.New()}
	type pair struct {
		scope uuid.UUID
		job   fxJob
		run   fxRunner
	}
	var pairs []pair
	for _, sc := range scopes {
		runners := []fxRunner{f.runner(sc, "r1", ptr(f.at(1000*time.Hour))), f.runner(sc, "r2", ptr(f.at(1000*time.Hour)))}
		for j := 0; j < 3; j++ {
			job := f.job(sc, fmt.Sprintf("job-%d", j), runners[0])
			for _, r := range runners {
				pairs = append(pairs, pair{sc, job, r})
			}
		}
	}
	var unknown []uuid.UUID
	finishes := map[int][]time.Time{}
	f.both(rng, "empty")
	for step := 0; step < 90; step++ {
		switch rng.IntN(8) {
		case 0:
			f.now = f.now.Add(time.Duration(2+rng.IntN(30)) * time.Hour) // windows expire, floors age out, holds lapse
		default:
			f.now = f.now.Add(time.Duration(1+rng.IntN(75)) * time.Minute)
		}
		// Attempts commit in any order: a finished_at anywhere in the last 26 hours, also older than what an earlier pass
		// already looked at (late commits), also the same instant as another attempt of the pair.
		for n := rng.IntN(7); n > 0; n-- {
			pi := rng.IntN(len(pairs))
			p := pairs[pi]
			status := randomStatuses[rng.IntN(len(randomStatuses))]
			at := f.now.Add(-time.Duration(1+rng.IntN(26*60*60)) * time.Second)
			if seen := finishes[pi]; len(seen) > 0 && rng.IntN(3) == 0 {
				at = seen[rng.IntN(len(seen))] // the same instant as an earlier attempt of the pair: success and failure tie
			}
			finishes[pi] = append(finishes[pi], at)
			id := f.attempt(p.scope, p.job, p.run, status, at)
			if status == "unknown" {
				unknown = append(unknown, id)
			}
		}
		// A reconciled unknown attempt finishes now: the result path moves it to a terminal status.
		if len(unknown) > 0 && rng.IntN(4) == 0 {
			i := rng.IntN(len(unknown))
			id := unknown[i]
			unknown = append(unknown[:i], unknown[i+1:]...)
			f.exec(`UPDATE cronhub.execution_attempts SET status=$2,lease_until=NULL,finished_at=$3 WHERE id=$1`, id,
				[]string{"failed", "succeeded", "missed", "timed_out"}[rng.IntN(4)], f.now.Add(-time.Second))
			f.mirror(id)
		}
		// People acknowledge and resolve incidents between passes.
		switch rng.IntN(5) {
		case 0:
			f.exec(`UPDATE cronhub.incidents SET status='resolved',resolved_at=$1,resolution='manual',version=version+1
 WHERE id=(SELECT id FROM cronhub.incidents WHERE status<>'resolved' ORDER BY random() LIMIT 1)`, f.now)
		case 1:
			f.exec(`UPDATE cronhub.incidents SET status='acknowledged',acknowledged_at=$1,version=version+1
 WHERE id=(SELECT id FROM cronhub.incidents WHERE status='open' ORDER BY random() LIMIT 1)`, f.now)
		}
		f.both(rng, fmt.Sprintf("step %d", step))
		if rng.IntN(4) == 0 {
			if n := f.stateDrift(); n != 0 {
				t.Fatalf("step %d: the state tables drifted from the attempts by %d rows", step, n)
			}
		}
		// A second pass over an unchanged database never changes anything.
		if s := f.run(false, true).stats; s.Opened+s.Refreshed+s.Resolved != 0 {
			t.Fatalf("step %d: a repeated pass changed %+v", step, s)
		}
	}
	var opened int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM cronhub.incidents`).Scan(&opened); err != nil || opened == 0 {
		t.Fatalf("the stream produced no incidents (%d, %v): the test proves nothing", opened, err)
	}
}

// A state table that lost, gained or changed rows (a replica of an older build, a restore, a manual change) is repaired
// by the next reconciliation, and the pass that repairs it already derives what the full derivation does.
func TestIncidentReconciliationRepairsDrift(t *testing.T) {
	for _, seed := range equivalenceSeeds(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { reconciliationRepairsDrift(t, seed) })
	}
}

func reconciliationRepairsDrift(t *testing.T, seed uint64) {
	t.Logf("seed %d (replay with CRONHUB_EQUIV_SEED=%d)", seed, seed)
	rng := rand.New(rand.NewPCG(seed, seed^0xdeadbeef))
	prev := incidentReconcileEvery
	incidentReconcileEvery = time.Hour
	t.Cleanup(func() { incidentReconcileEvery = prev })

	f := newIncidentFixture(t)
	scope := uuid.New()
	r := f.runner(scope, "r1", ptr(f.at(1000*time.Hour)))
	var jobs []fxJob
	for i := 0; i < 4; i++ {
		jobs = append(jobs, f.job(scope, fmt.Sprintf("job-%d", i), r))
	}
	for i := 0; i < 60; i++ {
		status := []string{"failed", "missed", "succeeded", "timed_out"}[rng.IntN(4)]
		f.attempt(scope, jobs[rng.IntN(len(jobs))], r, status, f.now.Add(-time.Duration(1+rng.IntN(20*60))*time.Minute))
	}
	first := f.run(false, true)
	if !first.stats.Reconciled || first.stats.Repaired != 0 {
		t.Fatalf("first pass %+v: it builds the state and reports no drift", first.stats)
	}
	if n := f.stateDrift(); n != 0 {
		t.Fatalf("state after the first pass drifts by %d", n)
	}
	// Break the state in every way: lose rows, invent rows, move values.
	f.exec(`DELETE FROM cronhub.incident_events WHERE attempt_id IN (SELECT attempt_id FROM cronhub.incident_events ORDER BY random() LIMIT 5)`)
	f.exec(`DELETE FROM cronhub.incident_pair_state WHERE (job_id, runner_id) IN (SELECT job_id, runner_id FROM cronhub.incident_pair_state ORDER BY random() LIMIT 2)`)
	f.exec(`UPDATE cronhub.incident_events SET finished_at=finished_at - interval '3 hours' WHERE attempt_id IN (SELECT attempt_id FROM cronhub.incident_events ORDER BY random() LIMIT 3)`)
	f.exec(`UPDATE cronhub.incident_pair_state SET last_success_at=$1 WHERE (job_id, runner_id) IN (SELECT job_id, runner_id FROM cronhub.incident_pair_state ORDER BY random() LIMIT 2)`, f.now.Add(-time.Minute))
	f.exec(`INSERT INTO cronhub.incident_events SELECT gen_random_uuid(), scope_id, env, job_id, runner_id, 'attempt_failed', execution_id, runner_name, $1
 FROM cronhub.incident_events LIMIT 3`, f.now.Add(-time.Minute))
	f.exec(`INSERT INTO cronhub.incident_pair_state VALUES($1,$2,$3)`, uuid.New(), r.id, f.now.Add(-time.Minute))
	if f.stateDrift() == 0 {
		t.Fatal("the damage was not detected")
	}
	// Before the interval a pass trusts the state, so it differs from the oracle; the reconciling pass does not.
	f.now = f.now.Add(2 * time.Hour)
	got := f.run(false, true)
	want := f.run(true, false)
	if !got.stats.Reconciled || got.stats.Repaired == 0 {
		t.Fatalf("pass after the interval %+v: want a reconciliation that repaired rows", got.stats)
	}
	if strings.Join(got.dump, "\n") != strings.Join(want.dump, "\n") {
		t.Fatalf("incidents after the repair differ from the full derivation\n%s\n--\n%s", strings.Join(got.dump, "\n"), strings.Join(want.dump, "\n"))
	}
	if n := f.stateDrift(); n != 0 {
		t.Fatalf("drift remains after the repair: %d", n)
	}
	if next := f.run(false, true); next.stats.Reconciled {
		t.Fatalf("the pass right after a reconciliation reconciled again: %+v", next.stats)
	}
}

// The derivation is the same statement text in both forms except for how the failing attempts are found.
func TestIncidentIncrementalAndFullSQLShareTheirTail(t *testing.T) {
	const marker = "), floors AS ("
	i, j := strings.Index(incidentReconcileSQL, marker), strings.Index(incidentFullReconcileSQL, marker)
	if i < 0 || j < 0 {
		t.Fatal("marker missing")
	}
	if incidentReconcileSQL[i:] != incidentFullReconcileSQL[j:] {
		t.Fatal("the incremental and the full derivation differ after the ev CTE: change both or neither")
	}
	if strings.Contains(incidentReconcileSQL, "execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id\n  WHERE a.finished_at") {
		t.Fatal("the incremental derivation scans the finished attempts again")
	}
}

// A replica of the previous build finishes a failure without mirroring it and its full pass opens the incident; the next
// pass of this build must not read "no event in the state" as "the failure is over".
func TestIncidentOldReplicaFailureIsNotResolvedByTheNewBuild(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 7))
	f := newIncidentFixture(t)
	scope := uuid.New()
	r := f.runner(scope, "r1", ptr(f.at(1000*time.Hour)))
	j := f.job(scope, "nightly", r)
	f.attempt(scope, j, r, "succeeded", f.at(-time.Hour))
	f.run(false, true) // this build builds the state
	f.now = f.now.Add(time.Minute)
	f.attemptMirrored(scope, j, r, "failed", f.at(-30*time.Second), false) // finished by an old replica: no state
	f.now = f.now.Add(time.Minute)
	if s := f.run(true, true).stats; s.Opened != 1 { // the old replica's pass
		t.Fatalf("old replica pass %+v, want the failure opened", s)
	}
	f.now = f.now.Add(time.Minute)
	got := f.both(rng, "after the old replica") // the new build's pass equals what an all-old fleet derives
	if !got.stats.Reconciled || got.stats.Resolved != 0 {
		t.Fatalf("new pass %+v: want a rebuild instead of a resolution", got.stats)
	}
	if inc := f.only(scope, "attempt_failed", "open"); inc.Occurrences != 1 {
		t.Fatalf("incident %+v", inc)
	}
	// A real success still resolves it without a rebuild.
	f.now = f.now.Add(time.Minute)
	f.attempt(scope, j, r, "succeeded", f.at(-time.Second))
	if s := f.both(rng, "success").stats; s.Resolved != 1 || s.Reconciled {
		t.Fatalf("after a success %+v, want one resolution and no rebuild", s)
	}
}

// A process distrusts the state for its first minutes (an older replica may still be writing without mirroring), and a
// pass in that window rebuilds every time, then no more until the hourly reconciliation is due.
func TestIncidentYoungProcessRebuildsOnEveryPass(t *testing.T) {
	f := newIncidentFixture(t)
	policy := &incidentRebuildPolicy{}
	policy.start(f.now)
	pass := func() incidentStats {
		var s incidentStats
		if err := f.p.deps.Tx.WithTx(t.Context(), func(tx pgx.Tx) (err error) {
			s, err = reconcileIncidents(t.Context(), tx, f.now, policy)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	for i := 0; i < 3; i++ {
		if s := pass(); !s.Reconciled {
			t.Fatalf("pass %d of a young process did not rebuild", i)
		}
		f.now = f.now.Add(5 * time.Minute)
	}
	f.now = f.now.Add(incidentYoungWindow)
	if s := pass(); s.Reconciled {
		t.Fatalf("a process past its young window rebuilt again before the hourly reconciliation: %+v", s)
	}
	f.now = f.now.Add(time.Hour)
	if s := pass(); !s.Reconciled {
		t.Fatal("the hourly reconciliation did not run")
	}
}

// The success that ends a failure is the success of the same job and runner. A success of another runner of the job does
// not, so the guard must not be satisfied by it.
func TestIncidentOldReplicaFailureNotEndedByAnotherRunnersSuccess(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 9))
	f := newIncidentFixture(t)
	scope := uuid.New()
	r1 := f.runner(scope, "r1", ptr(f.at(1000*time.Hour)))
	r2 := f.runner(scope, "r2", ptr(f.at(1000*time.Hour)))
	j := f.job(scope, "nightly", r1)
	f.run(false, true)
	f.now = f.now.Add(time.Minute)
	f.attemptMirrored(scope, j, r1, "failed", f.at(-30*time.Second), false) // old replica, no state
	f.attempt(scope, j, r2, "succeeded", f.at(-10*time.Second))             // another runner of the job, mirrored
	f.now = f.now.Add(time.Minute)
	if s := f.run(true, true).stats; s.Opened != 1 {
		t.Fatalf("old replica pass %+v, want the failure opened", s)
	}
	f.now = f.now.Add(time.Minute)
	got := f.both(rng, "other runner succeeded")
	if !got.stats.Reconciled || got.stats.Resolved != 0 {
		t.Fatalf("new pass %+v: want a rebuild instead of a resolution", got.stats)
	}
	f.only(scope, "attempt_failed", "open")
}

// A reconciliation that fails (a statement timeout, a lock timeout) must not stop the pass: the pass derives from the
// state it has, backs off, and a later pass rebuilds again once the cause is gone.
func TestIncidentFailedRebuildDoesNotFreezeThePass(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	r := f.runner(scope, "r1", ptr(f.at(1000*time.Hour)))
	j := f.job(scope, "nightly", r)
	f.run(false, true)
	prev := incidentRebuildStmt
	incidentRebuildStmt = `SELECT 1/0, 0::bigint, 0::bigint, 0::bigint, 0::bigint, 0::bigint` // fails the way a timeout would
	t.Cleanup(func() { incidentRebuildStmt = prev })
	f.now = f.now.Add(2 * time.Hour) // due
	f.attempt(scope, j, r, "failed", f.at(-time.Minute))
	s := f.run(false, true).stats
	if s.RebuildErr == nil || s.Reconciled || s.Opened != 1 {
		t.Fatalf("pass with a failing rebuild %+v: want the error reported and the failure still opened", s)
	}
	f.now = f.now.Add(time.Minute)
	if s := f.run(false, true).stats; s.RebuildErr != nil {
		t.Fatalf("a failed rebuild was retried a minute later: %+v", s)
	}
	f.now = f.now.Add(5 * time.Minute)
	if s := f.run(false, true).stats; s.RebuildErr == nil {
		t.Fatalf("the rebuild was not retried after the back-off: %+v", s)
	}
	incidentRebuildStmt = prev
	f.now = f.now.Add(6 * time.Minute)
	if s := f.run(false, true).stats; s.RebuildErr != nil || !s.Reconciled {
		t.Fatalf("the rebuild did not recover: %+v", s)
	}
}
