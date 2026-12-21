package ledger

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/jackc/pgx/v5"
)

func connect(t *testing.T) *pgx.Conn {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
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
	author, reviewer := uuid.New(), uuid.New()
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	for _, id := range ids {
		execSQL(t, tx, `INSERT INTO cronhub.runners (id,scope_id,name,env) VALUES ($1,$2,$3,'test')`, id, ref.ScopeID, id.String())
	}
	execSQL(t, tx, `INSERT INTO cronhub.jobs (id,scope_id,env,slug,created_by,created_at,create_reason)
        VALUES($1,$2,'test',$5,$3,$4,'test')`, ref.JobID, ref.ScopeID, author, tick, ref.JobID.String())
	execSQL(t, tx, `INSERT INTO cronhub.job_revisions (id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,
        schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason)
        VALUES($1,$2,1,'demo','1','policy','1',CASE WHEN $3<>'manual' THEN '* * * * *' END,
        CASE WHEN $3<>'manual' THEN 'UTC' END,$3,'fan_out',$4,$5,$6,'test')`, ref.RevisionID, ref.JobID, mode, ids, author, tick)
	execSQL(t, tx, `INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,$4,'test')`, ref.JobID, ref.RevisionID, author, tick)
	execSQL(t, tx, `INSERT INTO cronhub.job_approvals VALUES($1,$2,$3,'approve',$4,$5,'test')`, ref.JobID, ref.RevisionID, author, reviewer, tick)
	execSQL(t, tx, `INSERT INTO cronhub.job_publications VALUES($1,$2,'approve',$3,$4,'test')`, ref.JobID, ref.RevisionID, reviewer, tick)
	execSQL(t, tx, `UPDATE cronhub.jobs SET active_revision_id=$1 WHERE id=$2`, ref.RevisionID, ref.JobID)
	return ref, ids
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
		if err := Assign(ctx, tx, ref, id, tick, end, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Assign(ctx, tx, ref, ids[0], tick, end, time.Time{}); !errors.Is(err, ErrOwner) {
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
	if err := Assign(ctx, tx, ref, ids[0], end, end.Add(time.Hour), end); !errors.Is(err, ErrOwner) {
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
	if err := Assign(ctx, tx, ref, ids[0], end, end.Add(time.Hour), end); err != nil {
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
