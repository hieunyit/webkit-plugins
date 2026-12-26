package ledger

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/calendar"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/jackc/pgx/v5"
)

type Revision struct {
	ScopeID, JobID, RevisionID uuid.UUID
	Mode                       governance.Mode
}

type Request struct {
	Revision
	// The trusted adapter sets ReportingRunnerID for a local report.
	// Central ticks and due Local expectations leave it empty.
	ScheduledFor      time.Time
	ReportingRunnerID uuid.UUID
	// Manual requests include the exact set of authorized, ready
	// runners and optionally a parent.
	ActorID, Key, ParentID uuid.UUID
	Ready                  []uuid.UUID
	// NotAfter is the claim deadline stored on every new attempt of the execution (overlap policy queue, ADR 3.3).
	// Zero stores NULL: the end of the tick's minute for a schedule execution, no deadline for a Manual one.
	NotAfter time.Time
}

type publication struct {
	env         string
	active      bool
	publishedAt time.Time
	targets     []uuid.UUID
}

func scopedError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Lock the job before inspecting assignments, unresolved work or an
// idempotency key. All writers that can create new work use this lock.
func lockPublication(ctx context.Context, tx pgx.Tx, ref Revision) (publication, error) {
	var p publication
	var mode governance.Mode
	if ref.ScopeID == uuid.Nil || ref.JobID == uuid.Nil || ref.RevisionID == uuid.Nil {
		return p, ErrInvalid
	}
	err := tx.QueryRow(ctx, `
        SELECT j.env, j.active_revision_id IS NOT DISTINCT FROM r.id
            AND j.archived_at IS NULL AND j.pause_requested_at IS NULL,
            p.published_at, r.mode, r.target_ids
        FROM cronhub.jobs j
        JOIN cronhub.job_publications p ON p.job_id = j.id
        JOIN cronhub.job_revisions r ON r.id = p.revision_id
        WHERE j.scope_id=$1 AND j.id=$2 AND r.id=$3
        FOR UPDATE OF j`, ref.ScopeID, ref.JobID, ref.RevisionID).
		Scan(&p.env, &p.active, &p.publishedAt, &mode, &p.targets)
	if err != nil {
		return p, scopedError(err)
	}
	if mode != ref.Mode {
		return p, ErrConflict
	}
	return p, nil
}

// Assign installs one acknowledged owner for [from,until). The trusted
// clock fences backdated grants and future stop confirmations. A successor
// can start only after its predecessor has confirmed stopping, even when
// that predecessor's grant expired. Handoffs never resolve unknowns.
func Assign(ctx context.Context, tx pgx.Tx, ref Revision, runner uuid.UUID, from, until, priorStoppedAt, now time.Time) error {
	if priorStoppedAt.After(from) || now.IsZero() || from.Before(now) || priorStoppedAt.After(now) {
		return ErrInvalid
	}
	from, until, priorStoppedAt = instant(from), instant(until), instant(priorStoppedAt)
	if runner == uuid.Nil || ref.Mode == governance.Manual || from.IsZero() || !from.Before(until) {
		return ErrInvalid
	}
	p, err := lockPublication(ctx, tx, ref)
	if err != nil {
		return err
	}
	if !p.active || from.Before(p.publishedAt) || !slices.Contains(p.targets, runner) {
		return ErrOwner
	}
	var previousStart time.Time
	err = tx.QueryRow(ctx, `SELECT effective_from FROM cronhub.schedule_assignments
        WHERE job_id=$1 AND runner_id=$2 AND stopped_at IS NULL`, ref.JobID, runner).Scan(&previousStart)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if !priorStoppedAt.IsZero() {
			return ErrOwner
		}
	case err != nil:
		return err
	default:
		if priorStoppedAt.IsZero() || !priorStoppedAt.After(previousStart) {
			return ErrOwner
		}
		tag, err := tx.Exec(ctx, `UPDATE cronhub.schedule_assignments SET stopped_at=$3,version=version+1
            WHERE job_id=$1 AND runner_id=$2 AND stopped_at IS NULL
              AND NOT EXISTS (
                SELECT FROM cronhub.job_executions e
                JOIN cronhub.execution_targets t ON t.execution_id=e.id
                JOIN cronhub.execution_attempts a ON a.target_id=t.id
                WHERE e.job_id=$1 AND t.runner_id=$2 AND a.finished_at IS NULL
              )`, ref.JobID, runner, priorStoppedAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrOwner
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO cronhub.schedule_assignments
        (job_id,revision_id,runner_id,effective_from,valid_until) VALUES($1,$2,$3,$4,$5)`,
		ref.JobID, ref.RevisionID, runner, from, until)
	return err
}

func (r Request) kind() (string, error) {
	if r.ReportingRunnerID != uuid.Nil && (r.ScheduledFor.IsZero() || r.Mode != governance.Local) {
		return "", ErrInvalid
	}
	if !r.ScheduledFor.IsZero() {
		if r.Mode == governance.Manual || r.ActorID != uuid.Nil || r.Key != uuid.Nil || r.ParentID != uuid.Nil ||
			len(r.Ready) != 0 || !r.ScheduledFor.Equal(r.ScheduledFor.Truncate(time.Minute)) {
			return "", ErrInvalid
		}
		return "schedule", nil
	}
	if r.ActorID == uuid.Nil || r.Key == uuid.Nil || len(r.Ready) == 0 {
		return "", ErrInvalid
	}
	if r.ParentID != uuid.Nil {
		return "rerun", nil
	}
	if r.Mode != governance.Manual {
		return "", ErrInvalid
	}
	return "manual", nil
}

func validSet(ids []uuid.UUID) bool {
	if len(ids) == 0 {
		return false
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

type snapshot struct {
	revision       uuid.UUID
	ids, revisions []uuid.UUID
}

// A tick covers the approved runners with an effective assignment at that
// instant. Validate every active owner before writing any target. Rolling
// handoff requires the same approved target set and calendar.
func scheduledSnapshot(ctx context.Context, tx pgx.Tx, r Request, approved []uuid.UUID) (snapshot, error) {
	rows, err := tx.Query(ctx, `WITH compatible AS MATERIALIZED (
            SELECT owned.id,owned.revision_number
            FROM cronhub.job_revisions owned
            JOIN cronhub.job_revisions requested ON requested.id=$2
            WHERE owned.job_id=$1 AND owned.schedule=requested.schedule
              AND owned.timezone=requested.timezone AND owned.target_ids @> requested.target_ids
              AND cardinality(owned.target_ids)=cardinality(requested.target_ids)
        )
        SELECT s.runner_id,s.revision_id,owned.id IS NOT NULL
        FROM cronhub.schedule_assignments s
        LEFT JOIN compatible owned ON owned.id=s.revision_id
        WHERE s.job_id=$1 AND s.effective_from <= $3 AND $3 < s.effective_until
        ORDER BY owned.revision_number DESC,s.runner_id`, r.JobID, r.RevisionID, r.ScheduledFor.UTC())
	if err != nil {
		return snapshot{}, err
	}
	defer rows.Close()
	var targets snapshot
	var requestedOwner bool
	eligible := make(map[uuid.UUID]bool, len(approved))
	for _, id := range approved {
		eligible[id] = true
	}
	for rows.Next() {
		var runner, revision uuid.UUID
		var compatible bool
		if err := rows.Scan(&runner, &revision, &compatible); err != nil {
			return snapshot{}, err
		}
		if !eligible[runner] || !compatible {
			return snapshot{}, ErrConflict
		}
		delete(eligible, runner)
		if targets.revision == uuid.Nil {
			targets.revision = revision
		}
		if revision == r.RevisionID && (r.ReportingRunnerID == uuid.Nil || r.ReportingRunnerID == runner) {
			requestedOwner = true
		}
		targets.ids = append(targets.ids, runner)
		targets.revisions = append(targets.revisions, revision)
	}
	if err := rows.Err(); err != nil {
		return snapshot{}, err
	}
	if !requestedOwner {
		return snapshot{}, ErrConflict
	}
	return targets, nil
}

// Forecast previews a published calendar without locking the job, writing
// executions or fixing any targets. A forecast is not a grant to run.
func Forecast(ctx context.Context, tx pgx.Tx, ref Revision, from, until time.Time, limit int) ([]time.Time, error) {
	if ref.Mode != governance.Central && ref.Mode != governance.Local {
		return nil, ErrInvalid
	}
	var expression, timezone string
	err := tx.QueryRow(ctx, `SELECT r.schedule,r.timezone
        FROM cronhub.jobs j JOIN cronhub.job_publications p ON p.job_id=j.id
        JOIN cronhub.job_revisions r ON r.id=p.revision_id
        WHERE j.scope_id=$1 AND j.id=$2 AND r.id=$3 AND r.mode=$4`,
		ref.ScopeID, ref.JobID, ref.RevisionID, ref.Mode).Scan(&expression, &timezone)
	if err != nil {
		return nil, scopedError(err)
	}
	schedule, err := calendar.Parse(expression, timezone)
	if err != nil {
		return nil, ErrConflict
	}
	return schedule.Preview(from, until, limit)
}

// Record returns the durable execution ID and whether this transaction
// created it. Only due ticks can freeze effective owners. A local observation
// and the corresponding due expectation use the same path. A replay must
// match the original target snapshot even if assignments later changed.
func Record(ctx context.Context, tx pgx.Tx, r Request, now time.Time) (uuid.UUID, bool, error) {
	return record(ctx, tx, r, now, false)
}

// RecordOnlineTick records a due tick owned solely by the online control plane.
// Local and remote schedule owners must never coexist for this job.
func RecordOnlineTick(ctx context.Context, tx pgx.Tx, r Request, now time.Time) (uuid.UUID, bool, error) {
	if r.Mode != governance.Central || r.ScheduledFor.IsZero() {
		return uuid.Nil, false, ErrInvalid
	}
	return record(ctx, tx, r, now, true)
}
func record(ctx context.Context, tx pgx.Tx, r Request, now time.Time, online bool) (uuid.UUID, bool, error) {
	kind, err := r.kind()
	if err != nil || now.IsZero() || r.ScheduledFor.After(now) {
		return uuid.Nil, false, ErrInvalid
	}
	p, err := lockPublication(ctx, tx, r.Revision)
	if err != nil {
		return uuid.Nil, false, err
	}
	var id uuid.UUID
	if kind == "schedule" {
		due, forecastErr := Forecast(ctx, tx, r.Revision, r.ScheduledFor, r.ScheduledFor.Add(time.Nanosecond), 1)
		if forecastErr != nil {
			return uuid.Nil, false, forecastErr
		}
		if len(due) == 0 {
			return uuid.Nil, false, ErrConflict
		}
		var matched bool
		err = tx.QueryRow(ctx, `SELECT e.id, EXISTS (
                SELECT FROM cronhub.execution_targets t WHERE t.execution_id=e.id AND t.revision_id=$3
                AND ($4::uuid IS NULL OR t.runner_id=$4)
            ) FROM cronhub.job_executions e WHERE e.job_id=$1 AND e.scheduled_for_utc=$2 AND e.trigger_kind='schedule'`,
			r.JobID, r.ScheduledFor.UTC(), r.RevisionID, nullableID(r.ReportingRunnerID)).Scan(&id, &matched)
		if err == nil && !matched {
			return uuid.Nil, false, ErrConflict
		}
	} else {
		if !validSet(r.Ready) {
			return uuid.Nil, false, ErrInvalid
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT e.id, e.job_id=$5 AND e.revision_id=$6 AND e.parent_id IS NOT DISTINCT FROM $7
            AND (SELECT array_agg(runner_id ORDER BY runner_id) FROM cronhub.execution_targets t WHERE t.execution_id=e.id)
                = ARRAY(SELECT unnest($8::uuid[]) ORDER BY 1)
            FROM cronhub.job_executions e WHERE scope_id=$1 AND actor_id=$2 AND trigger_kind=$3 AND idempotency_key=$4`,
			r.ScopeID, r.ActorID, kind, r.Key, r.JobID, r.RevisionID, nullableID(r.ParentID), r.Ready).Scan(&id, &same)
		if err == nil && !same {
			return uuid.Nil, false, ErrConflict
		}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, false, err
	}

	if !validSet(p.targets) {
		return uuid.Nil, false, ErrInvalid
	}
	var targets snapshot
	if online {
		if !p.active || r.ScheduledFor.Before(p.publishedAt) {
			return uuid.Nil, false, ErrOwner
		}
		var owner bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM cronhub.schedule_assignments WHERE job_id=$1 AND stopped_at IS NULL)`, r.JobID).Scan(&owner); err != nil {
			return uuid.Nil, false, err
		}
		if owner {
			return uuid.Nil, false, ErrOwner
		}
		targets = snapshot{revision: r.RevisionID, ids: p.targets, revisions: make([]uuid.UUID, len(p.targets))}
		for i := range targets.revisions {
			targets.revisions[i] = r.RevisionID
		}
	} else if kind == "schedule" {
		targets, err = scheduledSnapshot(ctx, tx, r, p.targets)
		if err != nil {
			return uuid.Nil, false, err
		}
	} else {
		if !p.active || (kind == "manual" && len(r.Ready) != len(p.targets)) {
			return uuid.Nil, false, ErrConflict
		}
		for _, runner := range r.Ready {
			if !slices.Contains(p.targets, runner) {
				return uuid.Nil, false, ErrNotFound
			}
		}
		targets = snapshot{revision: r.RevisionID, ids: r.Ready, revisions: make([]uuid.UUID, len(r.Ready))}
		for i := range targets.revisions {
			targets.revisions[i] = r.RevisionID
		}
	}
	if r.ParentID != uuid.Nil {
		// A rerun starts from a finished (failed or timed out) execution. FOR SHARE keeps the ledger retention sweep off
		// the parent until this transaction ends (the sweep skips locked rows), and a parent the sweep already deleted is
		// not found, not a foreign key violation at insert.
		var parent uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM cronhub.job_executions WHERE id=$1 AND job_id=$2 AND scope_id=$3 FOR SHARE`,
			r.ParentID, r.JobID, r.ScopeID).Scan(&parent)
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, false, ErrNotFound
		}
		if err != nil {
			return uuid.Nil, false, err
		}
	}
	// Lock and validate the entire set before persisting even the parent.
	// Never substitute a new runner, including one reusing a former name.
	var count int
	err = tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT r.id FROM cronhub.runners r
        WHERE r.scope_id=$1 AND r.env=$2 AND r.id=ANY($3::uuid[]) AND btrim(r.name)<>''
          AND ($4::uuid IS NULL OR (
            SELECT a.status FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id
            JOIN cronhub.job_executions e ON e.id=t.execution_id
            WHERE e.job_id=$5 AND e.id=$4 AND t.runner_id=r.id
            ORDER BY a.attempt_no DESC LIMIT 1
          ) IN ('failed','timed_out'))
        ORDER BY r.id FOR SHARE OF r) locked`, r.ScopeID, p.env, targets.ids, nullableID(r.ParentID), r.JobID).Scan(&count)
	if err != nil {
		return uuid.Nil, false, err
	}
	if count != len(targets.ids) {
		return uuid.Nil, false, ErrConflict
	}

	id = uuid.New()
	tag, err := tx.Exec(ctx, `INSERT INTO cronhub.job_executions
        (id,scope_id,env,job_id,revision_id,trigger_kind,scheduled_for_utc,actor_id,idempotency_key,parent_id,created_at)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
        ON CONFLICT (scope_id,actor_id,trigger_kind,idempotency_key)
            WHERE trigger_kind <> 'schedule' DO NOTHING`, id, r.ScopeID, p.env, r.JobID, targets.revision, kind,
		nullableTime(r.ScheduledFor), nullableID(r.ActorID), nullableID(r.Key), nullableID(r.ParentID), now.UTC())
	if err != nil {
		return uuid.Nil, false, err
	}
	// A concurrent request for a different job can race on the same
	// manual key even though each transaction holds its own job lock.
	if tag.RowsAffected() != 1 {
		return uuid.Nil, false, ErrConflict
	}
	_, err = tx.Exec(ctx, `WITH snapshots AS (
        INSERT INTO cronhub.execution_targets (id,execution_id,runner_id,runner_name,scope_id,env,job_id,revision_id)
        SELECT gen_random_uuid(),$1,r.id,r.name,$2,$3,$4,s.revision_id
        FROM unnest($5::uuid[],$6::uuid[]) AS s(runner_id,revision_id)
        JOIN cronhub.runners r ON r.id=s.runner_id
        RETURNING id,runner_id
    ) INSERT INTO cronhub.execution_attempts (id,target_id,runner_id,attempt_no,status,not_after)
      SELECT gen_random_uuid(),id,runner_id,1,'queued',$7 FROM snapshots`, id, r.ScopeID, p.env, r.JobID, targets.ids, targets.revisions, nullableTime(r.NotAfter))
	if err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}

func nullableID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func nullableTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = instant(t)
	return &t
}
