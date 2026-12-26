package ledger

import (
	"context"
	"errors"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/jackc/pgx/v5"
)

var reset sync.Map

func connect(t *testing.T) *pgx.Conn {
	t.Helper()
	// Reset the schema once per top-level test; a test opens several connections to the same data.
	root, _, _ := strings.Cut(t.Name(), "/")
	dsn := testdb.DSN(t)
	if _, done := reset.LoadOrStore(root, true); !done {
		testdb.Reset(t)
	}
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func execSQL(t *testing.T, tx pgx.Tx, q string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, tx pgx.Tx, mode governance.Mode) (Revision, []uuid.UUID) {
	t.Helper()
	// Share an existing test scope so the committed rows in the replica
	// test never change the parallel scope provider test's scope count.
	ref := Revision{uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1"), uuid.New(), uuid.New(), mode}
	author := uuid.New()
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	for _, id := range ids {
		execSQL(t, tx, `INSERT INTO cronhub.runners (id,scope_id,name,env) VALUES ($1,$2,$3,'test')`, id, ref.ScopeID, id.String())
	}
	execSQL(t, tx, `INSERT INTO cronhub.jobs (id,scope_id,env,slug,created_by,created_at,create_reason)
        VALUES($1,$2,'test',$5,$3,$4,'test')`, ref.JobID, ref.ScopeID, author, tick, ref.JobID.String())
	publishFixture(t, tx, ref, 1, ids)
	return ref, ids
}

func publishFixture(t *testing.T, tx pgx.Tx, ref Revision, number int, ids []uuid.UUID) {
	t.Helper()
	author, reviewer := uuid.New(), uuid.New()
	execSQL(t, tx, `INSERT INTO cronhub.job_revisions (id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,
        schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason)
        VALUES($1,$2,$7,'demo','1','policy','1',CASE WHEN $3<>'manual' THEN '* * * * *' END,
        CASE WHEN $3<>'manual' THEN 'UTC' END,$3,'fan_out',$4,$5,$6,'test')`, ref.RevisionID, ref.JobID, ref.Mode, ids, author, tick, number)
	execSQL(t, tx, `INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,$4,'test')`, ref.JobID, ref.RevisionID, author, tick)
	execSQL(t, tx, `INSERT INTO cronhub.job_approvals VALUES($1,$2,$3,'approve',$4,$5,'test')`, ref.JobID, ref.RevisionID, author, reviewer, tick)
	execSQL(t, tx, `INSERT INTO cronhub.job_publications VALUES($1,$2,'approve',$3,$4,'test')`, ref.JobID, ref.RevisionID, reviewer, tick)
	execSQL(t, tx, `UPDATE cronhub.jobs SET active_revision_id=$1 WHERE id=$2`, ref.RevisionID, ref.JobID)
}

func transaction(t *testing.T, conn *pgx.Conn) pgx.Tx {
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

func TestManualReplayAndValidation(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	ref, ids := fixture(t, tx, governance.Manual)
	req := Request{Revision: ref, ActorID: uuid.New(), Key: uuid.New(), Ready: ids}
	execSQL(t, tx, `UPDATE cronhub.runners SET env='other' WHERE id=$1`, ids[1])
	if _, _, err := Record(ctx, tx, req, tick); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1`, ref.JobID).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	execSQL(t, tx, `UPDATE cronhub.runners SET env='test' WHERE id=$1`, ids[1])
	id, created, err := Record(ctx, tx, req, tick)
	if err != nil || !created {
		t.Fatal(created, err)
	}
	slices.Reverse(req.Ready)
	if replay, newRecord, err := Record(ctx, tx, req, tick.Add(time.Hour)); err != nil || newRecord || replay != id {
		t.Fatal(replay, newRecord, err)
	}
	req.Ready = ids[:1]
	if _, _, err := Record(ctx, tx, req, tick); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	req.Ready = []uuid.UUID{ids[0], ids[0]}
	if _, _, err := Record(ctx, tx, req, tick); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func removeFixture(t *testing.T, conn *pgx.Conn, ref Revision) {
	// This test needs committed rows for two independent connections.
	// Delete only its own randomly generated job and runners.
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		for _, stmt := range []string{
			`DELETE FROM cronhub.attempt_lease_renewals WHERE attempt_id IN (SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.revision_id=$1)`,
			`DELETE FROM cronhub.execution_events WHERE attempt_id IN (SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.revision_id=$1)`,
			`DELETE FROM cronhub.execution_attempts WHERE target_id IN (SELECT id FROM cronhub.execution_targets WHERE revision_id=$1)`,
			`DELETE FROM cronhub.execution_targets WHERE revision_id=$1`,
			`DELETE FROM cronhub.job_executions WHERE revision_id=$1`,
			`DELETE FROM cronhub.runners WHERE id IN (SELECT unnest(target_ids) FROM cronhub.job_revisions WHERE id=$1)`,
			`UPDATE cronhub.jobs SET active_revision_id=NULL WHERE active_revision_id=$1`,
		} {
			if _, err := tx.Exec(ctx, stmt, ref.RevisionID); err != nil {
				return err
			}
		}
		for _, stmt := range []string{
			`DELETE FROM cronhub.schedule_assignments WHERE job_id=$1`,
			`DELETE FROM cronhub.job_publications WHERE job_id=$1`,
			`DELETE FROM cronhub.job_approvals WHERE job_id=$1`,
			`DELETE FROM cronhub.job_submissions WHERE job_id=$1`,
			`DELETE FROM cronhub.job_revisions WHERE job_id=$1`,
			`DELETE FROM cronhub.jobs WHERE id=$1`,
		} {
			if _, err := tx.Exec(ctx, stmt, ref.JobID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}

func TestReplicasAndReconciliation(t *testing.T) {
	ctx := t.Context()
	c1, c2 := connect(t), connect(t)
	tx := transaction(t, c1)
	ref, ids := fixture(t, tx, governance.Local)
	end := tick.Add(time.Hour)
	for _, id := range ids {
		if err := Assign(ctx, tx, ref, id, tick, end, time.Time{}, tick); err != nil {
			t.Fatal(err)
		}
	}
	if err := Assign(ctx, tx, ref, ids[0], tick, end, time.Time{}, tick); !errors.Is(err, ErrOwner) {
		t.Fatal(err)
	}
	if _, _, err := Record(ctx, tx, Request{Revision: ref, ScheduledFor: end}, end); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeFixture(t, c1, ref) })

	type result struct {
		id      uuid.UUID
		created bool
		err     error
	}
	ch := make(chan result, 2)
	for i, conn := range []*pgx.Conn{c1, c2} {
		go func() {
			var res result
			res.err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
				var err error
				req := Request{Revision: ref, ScheduledFor: tick.In(time.FixedZone("local", i*7*3600))}
				res.id, res.created, err = Record(ctx, tx, req, tick.Add(time.Duration(i)*time.Minute))
				return err
			})
			ch <- res
		}()
	}
	one, two := <-ch, <-ch
	if one.err != nil || two.err != nil || one.id != two.id || one.created == two.created {
		t.Fatalf("replicas: %+v %+v", one, two)
	}
	tx = transaction(t, c2)
	key := Address{ScopeID: ref.ScopeID, RevisionID: ref.RevisionID, ExecutionID: one.id, RunnerID: ids[0], Environment: "test"}
	execSQL(t, tx, `UPDATE cronhub.runners SET name='renamed' WHERE id=$1`, key.RunnerID)
	var name string
	err := tx.QueryRow(ctx, `SELECT t.id,a.id,t.runner_name FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
        WHERE t.execution_id=$1 AND t.runner_id=$2 AND a.attempt_no=1`, key.ExecutionID, key.RunnerID).Scan(&key.TargetID, &key.AttemptID, &name)
	if err != nil || name != key.RunnerID.String() {
		t.Fatal(name, err)
	}
	claim := evidence(Claimed, tick.Add(123*time.Nanosecond))
	for _, e := range []Event{claim, evidence(Running, tick), evidence(Unknown, tick.Add(time.Minute))} {
		if added, err := Ingest(ctx, tx, key, e, e.At); err != nil || !added {
			t.Fatalf("ingest %s: %t %v", e.Status, added, err)
		}
		if e.Status == Running {
			at := tick.Add(time.Second)
			if err := Assign(ctx, tx, ref, ids[0], at, end, at, at); !errors.Is(err, ErrOwner) {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c2.Close(ctx); err != nil {
		t.Fatal(err)
	}

	tx = transaction(t, connect(t))
	if added, err := Ingest(ctx, tx, key, claim, end); err != nil || added {
		t.Fatal(added, err)
	}
	other := key
	other.ScopeID = uuid.New()
	if _, err := Ingest(ctx, tx, other, claim, end); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	claim.LeaseUntil = end
	if _, err := Ingest(ctx, tx, key, claim, end); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := Ingest(ctx, tx, key, evidence(Claimed, end), end); !errors.Is(err, ErrTransition) {
		t.Fatal(err)
	}
	handoff := tick.Add(time.Minute)
	if err := Assign(ctx, tx, ref, ids[0], handoff, end, handoff, handoff); !errors.Is(err, ErrOwner) {
		t.Fatal(err)
	}
	child := Request{Revision: ref, ActorID: uuid.New(), Key: uuid.New(), ParentID: one.id, Ready: ids[:1]}
	if _, _, err := Record(ctx, tx, child, end); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	s, err := SummaryFor(ctx, tx, ref.ScopeID, one.id)
	if err != nil || s.Status != "unknown" || s.Pending != 1 || s.Total != 2 {
		t.Fatal(s, err)
	}
	if added, err := Ingest(ctx, tx, key, evidence(Failed, tick.Add(time.Second)), end); err != nil || !added {
		t.Fatal(added, err)
	}
	if _, err := Ingest(ctx, tx, key, evidence(Succeeded, end), end); !errors.Is(err, ErrTransition) {
		t.Fatal(err)
	}
	if err := Assign(ctx, tx, ref, ids[0], handoff, end, time.Time{}, handoff); !errors.Is(err, ErrOwner) {
		t.Fatal(err)
	}
	if err := Assign(ctx, tx, ref, ids[0], handoff, end, handoff, handoff); err != nil {
		t.Fatal(err)
	}
	if id, created, err := Record(ctx, tx, child, end); err != nil || !created || id == one.id {
		t.Fatal(id, created, err)
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.execution_events WHERE attempt_id=$1`, key.AttemptID).Scan(&count); err != nil || count != 4 {
		t.Fatal(count, err)
	}
}

func TestConfirmedHandoffWindows(t *testing.T) {
	for _, tc := range []struct {
		name        string
		stop, start time.Duration
	}{
		{"early", time.Minute, time.Minute},
		{"gap", time.Minute, 2 * time.Minute},
		{"late", 4 * time.Minute, 4 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			tx := transaction(t, connect(t))
			old, ids := fixture(t, tx, governance.Central)
			expiry := tick.Add(3 * time.Minute)
			for _, id := range ids {
				if err := Assign(ctx, tx, old, id, tick, expiry, time.Time{}, tick); err != nil {
					t.Fatal(err)
				}
			}
			next := Revision{old.ScopeID, old.JobID, uuid.New(), governance.Local}
			publishFixture(t, tx, next, 2, ids)
			start, stop, end := tick.Add(tc.start), tick.Add(tc.stop), tick.Add(time.Hour)
			if err := Assign(ctx, tx, next, ids[0], start, end, start.Add(time.Second), start); !errors.Is(err, ErrInvalid) {
				t.Fatal(err)
			}
			if err := Assign(ctx, tx, next, ids[0], start, end, tick, start); !errors.Is(err, ErrOwner) {
				t.Fatal(err)
			}
			for _, id := range ids {
				if err := Assign(ctx, tx, next, id, start, end, stop, stop); err != nil {
					t.Fatal(err)
				}
				// A stale copy of the confirmation cannot fence the new owner.
				if err := Assign(ctx, tx, next, id, start.Add(time.Minute), end, stop, start); !errors.Is(err, ErrOwner) {
					t.Fatal(err)
				}
			}

			check := func(ref Revision, at time.Time, want error) {
				t.Helper()
				_, created, err := Record(ctx, tx, Request{Revision: ref, ScheduledFor: at}, end)
				if !errors.Is(err, want) || created != (want == nil) {
					t.Fatalf("%s at %v: created=%v, err=%v, want %v", ref.Mode, at, created, err, want)
				}
			}
			check(next, tick, ErrConflict)
			check(old, tick, nil)
			cutoff := stop
			if expiry.Before(cutoff) {
				cutoff = expiry
			}
			check(old, cutoff, ErrConflict)
			if cutoff.Before(start) {
				check(next, cutoff, ErrConflict)
			}
			check(next, start, nil)
			check(old, start, ErrConflict)
		})
	}
}

func TestRollingHandoffTargetRevisions(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	central, ids := fixture(t, tx, governance.Central)
	end := tick.Add(time.Hour)
	for _, id := range ids {
		if err := Assign(ctx, tx, central, id, tick, end, time.Time{}, tick); err != nil {
			t.Fatal(err)
		}
	}
	local := Revision{central.ScopeID, central.JobID, uuid.New(), governance.Local}
	publishFixture(t, tx, local, 2, []uuid.UUID{ids[1], ids[0]})
	cut := tick.Add(time.Minute)
	if err := Assign(ctx, tx, local, ids[0], cut, end, cut, cut); err != nil {
		t.Fatal(err)
	}
	for i, request := range []Revision{central, local} {
		at := cut.Add(time.Duration(i) * time.Minute)
		id, created, err := Record(ctx, tx, Request{Revision: request, ScheduledFor: at}, at)
		if err != nil || !created {
			t.Fatal(id, created, err)
		}
		for j, ref := range []Revision{local, central} {
			if replay, added, err := Record(ctx, tx, Request{Revision: ref, ScheduledFor: at}, at); err != nil || added || replay != id {
				t.Fatal(replay, added, err)
			}
			key := Address{ScopeID: ref.ScopeID, ExecutionID: id, RunnerID: ids[j], Environment: "test"}
			var parent uuid.UUID
			err := tx.QueryRow(ctx, `SELECT e.revision_id,t.id,t.revision_id,a.id FROM cronhub.job_executions e
                JOIN cronhub.execution_targets t ON t.execution_id=e.id JOIN cronhub.execution_attempts a ON a.target_id=t.id
                WHERE e.id=$1 AND t.runner_id=$2`, id, ids[j]).Scan(&parent, &key.TargetID, &key.RevisionID, &key.AttemptID)
			if err != nil || parent != local.RevisionID || key.RevisionID != ref.RevisionID {
				t.Fatal(parent, key, err)
			}
			event := evidence(PolicyDenied, at)
			if added, err := Ingest(ctx, tx, key, event, at); err != nil || !added {
				t.Fatal(added, err)
			}
			key.RevisionID = []uuid.UUID{central.RevisionID, local.RevisionID}[j]
			if _, err := Ingest(ctx, tx, key, event, at); !errors.Is(err, ErrNotFound) {
				t.Fatal(err)
			}
		}
	}
	// A changed set needs a separate rollout. Do not silently omit the
	// runner that still holds the previous publication.
	reduced := Revision{central.ScopeID, central.JobID, uuid.New(), governance.Local}
	publishFixture(t, tx, reduced, 3, ids[:1])
	at := cut.Add(2 * time.Minute)
	if err := Assign(ctx, tx, reduced, ids[0], at, end, at, at); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []Revision{reduced, central} {
		if _, _, err := Record(ctx, tx, Request{Revision: ref, ScheduledFor: at}, at); !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
}

func TestPartialFanOutFreezesEffectiveOwners(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	ref, ids := fixture(t, tx, governance.Local)
	expired := uuid.New()
	execSQL(t, tx, `INSERT INTO cronhub.runners (id,scope_id,name,env) VALUES ($1,$2,'third','test')`, expired, ref.ScopeID)
	ref.RevisionID = uuid.New()
	publishFixture(t, tx, ref, 2, append(ids, expired))
	at, end := tick.Add(time.Minute), tick.Add(time.Hour)
	for _, id := range ids {
		if err := Assign(ctx, tx, ref, id, tick, end, time.Time{}, tick); err != nil {
			t.Fatal(err)
		}
	}
	if err := Assign(ctx, tx, ref, expired, tick, at, time.Time{}, tick); err != nil {
		t.Fatal(err)
	}

	report := func(runner uuid.UUID) Request {
		return Request{Revision: ref, ScheduledFor: at, ReportingRunnerID: runner}
	}
	if _, _, err := Record(ctx, tx, report(expired), at); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	// Invalid active runners still fail the entire tick.
	execSQL(t, tx, `UPDATE cronhub.runners SET env='other' WHERE id=$1`, ids[1])
	if _, _, err := Record(ctx, tx, report(ids[0]), at); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	execSQL(t, tx, `UPDATE cronhub.runners SET env='test' WHERE id=$1`, ids[1])
	id, created, err := Record(ctx, tx, report(ids[0]), at)
	if err != nil || !created {
		t.Fatal(id, created, err)
	}

	// At the same instant a grant may change, but never the frozen tick.
	if err := Assign(ctx, tx, ref, expired, at, end, at, at); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Record(ctx, tx, report(expired), end); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	for _, runner := range []uuid.UUID{ids[1], ids[0], uuid.Nil} {
		if replay, added, err := Record(ctx, tx, report(runner), end); err != nil || added || replay != id {
			t.Fatal(replay, added, err)
		}
	}
	if s, err := SummaryFor(ctx, tx, ref.ScopeID, id); err != nil || s.Total != 2 || s.Pending != 2 {
		t.Fatal(s, err)
	}

	if _, _, err := Record(ctx, tx, Request{Revision: ref, ScheduledFor: end}, end); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1`, ref.JobID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestAssignmentClockAndFutureWindows(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	ref, ids := fixture(t, tx, governance.Local)
	at, cut, end := tick.Add(time.Minute), tick.Add(2*time.Minute), tick.Add(time.Hour)
	assign := func(runner uuid.UUID, from, until, stopped, now time.Time, want error) {
		t.Helper()
		if err := Assign(ctx, tx, ref, runner, from, until, stopped, now); !errors.Is(err, want) {
			t.Fatalf("Assign [%v,%v) at %v = %v, want %v", from, until, now, err, want)
		}
	}
	zero := time.Time{}
	assign(ids[0], at, end, zero, zero, ErrInvalid)
	assign(ids[0], at, at, zero, tick, ErrInvalid)
	assign(ids[0], at, end, zero, tick, nil)
	assign(ids[0], cut, end, cut, tick, ErrInvalid) // stop still in the future
	assign(ids[0], cut, end, zero, tick, ErrOwner)
	req := Request{Revision: ref, ScheduledFor: at, ReportingRunnerID: ids[0]}
	id, created, err := Record(ctx, tx, req, at)
	if err != nil || !created {
		t.Fatal(id, created, err)
	}
	now := at.Add(time.Microsecond)
	assign(ids[1], at, end, zero, now, ErrInvalid)
	assign(ids[1], cut, end, zero, now, nil)
	if replay, created, err := Record(ctx, tx, req, now); err != nil || created || replay != id {
		t.Fatal(replay, created, err)
	}
	if s, err := SummaryFor(ctx, tx, ref.ScopeID, id); err != nil || s.Total != 1 {
		t.Fatal(s, err)
	}
	req.ScheduledFor = cut
	next, created, err := Record(ctx, tx, req, cut)
	if err != nil || !created {
		t.Fatal(next, created, err)
	}
	if s, err := SummaryFor(ctx, tx, ref.ScopeID, next); err != nil || s.Total != 2 {
		t.Fatal(s, err)
	}
	req.ScheduledFor = end
	if _, _, err := Record(ctx, tx, req, end); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}

func TestDelayedHandoffCannotOverlapPriorOwner(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	ref, ids := fixture(t, tx, governance.Local)
	end := tick.Add(time.Hour)
	if err := Assign(ctx, tx, ref, ids[0], tick, end, time.Time{}, tick); err != nil {
		t.Fatal(err)
	}

	start := tick.Add(time.Minute)
	stop := start.Add(time.Second)
	now := stop.Add(time.Second)
	if err := Assign(ctx, tx, ref, ids[0], start, end, stop, now); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	var unchanged bool
	err := tx.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(effective_from=$3 AND effective_until=$4 AND stopped_at IS NULL)
        FROM cronhub.schedule_assignments WHERE job_id=$1 AND runner_id=$2`, ref.JobID, ids[0], tick, end).Scan(&unchanged)
	if err != nil || !unchanged {
		t.Fatal(unchanged, err)
	}
}

func TestForecastCannotFreezeOwnersOrInventTicks(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	ref, ids := fixture(t, tx, governance.Local)
	// The fixture tick is 18:00 UTC, 01:00 in Ho Chi Minh City.
	execSQL(t, tx, `UPDATE cronhub.job_revisions SET schedule='5 1 * * *', timezone='Asia/Ho_Chi_Minh' WHERE id=$1`, ref.RevisionID)
	at, end := tick.Add(5*time.Minute), tick.Add(time.Hour)
	assign := func(id uuid.UUID, start time.Time) {
		t.Helper()
		if err := Assign(ctx, tx, ref, id, start, end, time.Time{}, start); err != nil {
			t.Fatal(err)
		}
	}
	assign(ids[0], tick)
	times, err := Forecast(ctx, tx, ref, tick, end, 10)
	if err != nil || len(times) != 1 || !times[0].Equal(at) {
		t.Fatal(times, err)
	}
	other := ref
	other.ScopeID = uuid.New()
	if _, err := Forecast(ctx, tx, other, tick, end, 1); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	for _, runner := range []uuid.UUID{uuid.Nil, ids[0]} {
		req := Request{Revision: ref, ScheduledFor: at, ReportingRunnerID: runner}
		if _, _, err := Record(ctx, tx, req, tick); !errors.Is(err, ErrInvalid) {
			t.Fatalf("future occurrence: %v", err)
		}
		req.ScheduledFor = tick
		if _, _, err := Record(ctx, tx, req, at); !errors.Is(err, ErrConflict) {
			t.Fatalf("off-calendar occurrence: %v", err)
		}
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1`, ref.JobID).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	assign(ids[1], tick.Add(time.Minute))
	req := Request{Revision: ref, ScheduledFor: at, ReportingRunnerID: ids[1]}
	id, created, err := Record(ctx, tx, req, at)
	if err != nil || !created {
		t.Fatal(id, created, err)
	}
	if s, err := SummaryFor(ctx, tx, ref.ScopeID, id); err != nil || s.Total != 2 {
		t.Fatal(s, err)
	}
	req.ReportingRunnerID = uuid.New()
	if _, _, err := Record(ctx, tx, req, end); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}

func TestClaimLifecycleAndChronology(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   governance.Mode
		change string
		block  bool
	}{
		{"paused", governance.Central, "pause", true},
		{"archived", governance.Central, "archive", true},
		{"disabled", governance.Central, "disable", true},
		{"rolling", governance.Central, "publish", false},
		{"local evidence", governance.Local, "pause", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			tx := transaction(t, connect(t))
			ref, ids := fixture(t, tx, tc.mode)
			if err := Assign(ctx, tx, ref, ids[0], tick, tick.Add(time.Hour), time.Time{}, tick); err != nil {
				t.Fatal(err)
			}
			id, _, err := Record(ctx, tx, Request{Revision: ref, ScheduledFor: tick}, tick)
			if err != nil {
				t.Fatal(err)
			}
			key := Address{ScopeID: ref.ScopeID, RevisionID: ref.RevisionID, ExecutionID: id, RunnerID: ids[0], Environment: "test"}
			if err := tx.QueryRow(ctx, `SELECT t.id,a.id FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE t.execution_id=$1`, id).Scan(&key.TargetID, &key.AttemptID); err != nil {
				t.Fatal(err)
			}
			switch tc.change {
			case "pause":
				execSQL(t, tx, `UPDATE cronhub.jobs SET pause_requested_at=$2,pause_requested_by=created_by,pause_reason='test' WHERE id=$1`, ref.JobID, tick)
			case "archive":
				execSQL(t, tx, `UPDATE cronhub.jobs SET archived_at=$2,archived_by=created_by,archive_reason='test' WHERE id=$1`, ref.JobID, tick)
			case "disable":
				execSQL(t, tx, `UPDATE cronhub.jobs SET active_revision_id=NULL WHERE id=$1`, ref.JobID)
			case "publish":
				publishFixture(t, tx, Revision{ref.ScopeID, ref.JobID, uuid.New(), governance.Local}, 2, ids)
			}
			now := tick.Add(10 * time.Second)
			ingest := func(status Status, at time.Time, want error) {
				t.Helper()
				created, err := Ingest(ctx, tx, key, evidence(status, at), now)
				if !errors.Is(err, want) || created != (want == nil) {
					t.Fatalf("%s at %s: created=%t err=%v, want %v", status, at, created, err, want)
				}
			}
			ingest(Claimed, tick.Add(-time.Second), ErrTransition)
			if tc.block {
				ingest(Claimed, now, ErrOwner)
				if s, err := SummaryFor(ctx, tx, ref.ScopeID, id); err != nil || s.Pending != 1 {
					t.Fatal(s, err)
				}
				return
			}
			if tc.mode == governance.Central {
				expired := evidence(Claimed, tick)
				expired.LeaseUntil = now
				if added, err := Ingest(ctx, tx, key, expired, now); added || !errors.Is(err, ErrOwner) {
					t.Fatal("expired central claim", added, err)
				}
			}
			ingest(Claimed, tick.Add(time.Second), nil)
			ingest(Running, tick, ErrTransition)
			ingest(Running, tick.Add(2*time.Second), nil)
			ingest(CancelRequested, tick.Add(time.Second), ErrTransition)
			ingest(Succeeded, now.Add(time.Second), ErrTransition)
			ingest(Succeeded, now, nil)
		})
	}
}

// The result path mirrors every finished attempt into the incident state tables in its own transaction (CH14 F7): a
// failure is an event, a success moves the last success of the (job, runner) forward and never back, and an attempt
// that is not finished writes nothing.
func TestIngestMirrorsFinishedAttemptsForIncidents(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	ref, ids := fixture(t, tx, governance.Local)
	if err := Assign(ctx, tx, ref, ids[0], tick, tick.Add(time.Hour), time.Time{}, tick); err != nil {
		t.Fatal(err)
	}
	now := tick.Add(10 * time.Minute)
	run := func(minute int, final Status, at time.Time) uuid.UUID {
		t.Helper()
		start := tick.Add(time.Duration(minute) * time.Minute)
		id, _, err := Record(ctx, tx, Request{Revision: ref, ScheduledFor: start}, now)
		if err != nil {
			t.Fatal(err)
		}
		key := Address{ScopeID: ref.ScopeID, RevisionID: ref.RevisionID, ExecutionID: id, RunnerID: ids[0], Environment: "test"}
		if err := tx.QueryRow(ctx, `SELECT t.id,a.id FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE t.execution_id=$1`, id).Scan(&key.TargetID, &key.AttemptID); err != nil {
			t.Fatal(err)
		}
		started := []Event{evidence(Claimed, start.Add(time.Second)), evidence(Running, start.Add(2*time.Second))}
		if final == Missed {
			started = nil // a missed tick never started
		}
		for _, e := range started {
			if _, err := Ingest(ctx, tx, key, e, now); err != nil {
				t.Fatal(err)
			}
		}
		var events int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.incident_events WHERE attempt_id=$1`, key.AttemptID).Scan(&events); err != nil || events != 0 {
			t.Fatalf("an unfinished attempt left %d events (%v)", events, err)
		}
		if _, err := Ingest(ctx, tx, key, evidence(final, at), now); err != nil {
			t.Fatal(err)
		}
		return key.AttemptID
	}
	failedAt, okAt := tick.Add(3*time.Minute), tick.Add(5*time.Minute)
	failed := run(1, Failed, failedAt)
	var kind string
	var finished time.Time
	if err := tx.QueryRow(ctx, `SELECT kind, finished_at FROM cronhub.incident_events WHERE attempt_id=$1 AND job_id=$2 AND runner_id=$3`, failed, ref.JobID, ids[0]).Scan(&kind, &finished); err != nil || kind != "attempt_failed" || !finished.Equal(failedAt) {
		t.Fatalf("failed attempt: kind %q finished %v err %v", kind, finished, err)
	}
	var pairs int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.incident_pair_state WHERE job_id=$1`, ref.JobID).Scan(&pairs); err != nil || pairs != 0 {
		t.Fatalf("a failure wrote %d pair rows (%v)", pairs, err)
	}
	run(2, Succeeded, okAt)
	var left int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.incident_events WHERE attempt_id=$1`, failed).Scan(&left); err != nil || left != 0 {
		t.Fatalf("a later success left %d events of the failure it ended (%v)", left, err)
	}
	// A failure that commits late, older than the last success, can never count again and is not recorded.
	late := run(0, Failed, tick.Add(4*time.Minute))
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.incident_events WHERE attempt_id=$1`, late).Scan(&left); err != nil || left != 0 {
		t.Fatalf("a failure older than the last success was recorded (%d, %v)", left, err)
	}
	var last time.Time
	if err := tx.QueryRow(ctx, `SELECT last_success_at FROM cronhub.incident_pair_state WHERE job_id=$1 AND runner_id=$2`, ref.JobID, ids[0]).Scan(&last); err != nil || !last.Equal(okAt) {
		t.Fatalf("last success %v err %v, want %v", last, err, okAt)
	}
	// A success that commits late with an older finished_at never moves the last success back.
	run(3, Succeeded, tick.Add(4*time.Minute))
	if err := tx.QueryRow(ctx, `SELECT last_success_at FROM cronhub.incident_pair_state WHERE job_id=$1 AND runner_id=$2`, ref.JobID, ids[0]).Scan(&last); err != nil || !last.Equal(okAt) {
		t.Fatalf("a late older success moved the last success to %v (%v)", last, err)
	}
	run(4, Missed, tick.Add(6*time.Minute))
	var missed int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.incident_events WHERE job_id=$1 AND kind='tick_missed'`, ref.JobID).Scan(&missed); err != nil || missed != 1 {
		t.Fatalf("missed events = %d (%v)", missed, err)
	}
}

// A rerun of an execution that no longer exists (deleted by the ledger retention) is not found, not a conflict and not a
// foreign key violation at insert; one whose parent exists keeps the old rules.
func TestRerunOfAMissingParentIsNotFound(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	ref, ids := fixture(t, tx, governance.Manual)
	req := Request{Revision: ref, ActorID: uuid.New(), Key: uuid.New(), ParentID: uuid.New(), Ready: ids[:1]}
	if _, _, err := Record(ctx, tx, req, tick); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rerun of a missing parent: %v", err)
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1`, ref.JobID).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
