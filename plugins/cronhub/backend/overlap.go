package backend

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

// Overlap policy of Central and Manual runs (docs/architecture/managed-scripts.md section 3, PR B3). The policy is a
// revision field; it is evaluated per (job, runner), so each target of a fan-out is independent.

const (
	policySkip     = "skip"
	policyQueue    = "queue"
	policyParallel = "parallel"

	// queueSlackSeconds is added to max_run_seconds in the claim deadline (not_after) of a queued attempt: the
	// predecessor may run for its whole maximum and still be reconciled, then the pending run may be claimed.
	queueSlackSeconds = 300
	maxParallelLimit  = 8
)

// resolvePolicy fills in and validates the overlap policy of a revision being written. A revision that names neither
// field keeps the inherited pair (the latest revision's, skip/1 for a new job). Naming only a policy derives
// max_parallel (1, or the inherited value when parallel stays parallel); naming only max_parallel is checked against the
// inherited policy. The database CHECK keeps the pair consistent as well; this gives the 422 pointers.
func resolvePolicy(c *change, inheritedPolicy string, inheritedParallel int) []apierr.FieldError {
	var errs []apierr.FieldError
	// Local jobs are not subject to the policy until R2: an inherited pair is reset to skip, an explicit other value is refused.
	if c.Mode == governance.Local {
		if c.ConcurrencyPolicy != "" && c.ConcurrencyPolicy != policySkip {
			return []apierr.FieldError{apierr.Field("/concurrency_policy", apierr.FieldNotInEnum, "A local job supports only the skip policy for now")}
		}
		if c.MaxParallel != nil && *c.MaxParallel != 1 {
			return []apierr.FieldError{apierr.Field("/max_parallel", apierr.FieldInvalidFormat, "Only the parallel policy has a max_parallel above 1")}
		}
		one := 1
		c.ConcurrencyPolicy, c.MaxParallel = policySkip, &one
		return nil
	}
	policy := inheritedPolicy
	if c.ConcurrencyPolicy != "" {
		policy = c.ConcurrencyPolicy
	}
	switch policy {
	case policySkip, policyQueue, policyParallel:
	default:
		return []apierr.FieldError{apierr.Field("/concurrency_policy", apierr.FieldNotInEnum, "Concurrency policy must be skip, queue or parallel")}
	}
	var parallel int
	switch {
	case c.MaxParallel != nil:
		parallel = *c.MaxParallel
	case policy == policyParallel && inheritedPolicy == policyParallel:
		parallel = inheritedParallel
	case policy == policyParallel:
		return []apierr.FieldError{apierr.Field("/max_parallel", apierr.FieldRequired, "The parallel policy needs max_parallel between 2 and 8")}
	default:
		parallel = 1
	}
	switch {
	case policy == policyParallel && (parallel < 2 || parallel > maxParallelLimit):
		errs = append(errs, apierr.Field("/max_parallel", apierr.FieldOutOfRange, "max_parallel must be between 2 and 8 with the parallel policy"))
	case policy != policyParallel && parallel != 1:
		errs = append(errs, apierr.Field("/max_parallel", apierr.FieldInvalidFormat, "Only the parallel policy has a max_parallel above 1"))
	}
	c.ConcurrencyPolicy, c.MaxParallel = policy, &parallel
	return errs
}

// queueNotAfter is the claim deadline of a queued attempt under the queue policy: the tick (or the Manual request) plus
// max_run_seconds plus 300 s. Other policies keep NULL (the tick's minute for a schedule, none for Manual).
func queueNotAfter(policy string, from time.Time, maxRunSeconds int) time.Time {
	if policy != policyQueue {
		return time.Time{}
	}
	return from.Add(time.Duration(maxRunSeconds+queueSlackSeconds) * time.Second)
}

// overlapSkips is the decision table of section 3.2 for one target whose attempt was just recorded. unfinished counts
// the other unfinished attempts of the same (job, runner), unknown says one of them is unknown, pending that one is
// queued. true means the new attempt ends skipped_overlap; false means it stays queued and is claimed when the claim
// predicate allows it (queue: after its predecessors; parallel: below max_parallel; always: a free runner slot).
func overlapSkips(policy string, maxParallel, unfinished int, unknown, pending bool) bool {
	switch {
	case unknown: // an unknown attempt blocks every policy: the earlier run may still be running
		return true
	case policy == policyQueue:
		// The oldest pending run is kept; replacing it would rewrite a ledger row.
		return unfinished > 0 && pending
	case policy == policyParallel:
		return unfinished >= maxParallel
	default:
		return unfinished > 0
	}
}

// overlapWith and overlapLateral give the per-target view of the (job, runner) the overlap decision needs, for the
// execution $1. unf is every unfinished attempt of the execution's job, read once from the small set of unfinished
// attempts (attempts_unfinished_by_target, migration 00023) and their targets by primary key, so the cost follows the
// work in flight and not the history of the (job, runner): asking per target through (job, runner) walks every
// past target of the pair (about 33 000 per pair at 300 000 targets and 9 pairs, docs/load/claim-plan-2026-12-24.md). The
// caller holds the job row lock. A started attempt whose lease has expired but is not yet reconciled to unknown already counts as unknown. A merely claimed one does not: reconcile cancels it (the runner crashed before the start), it never becomes unknown.
const overlapWith = `WITH unf AS MATERIALIZED (
 SELECT ot.id AS target_id,ot.runner_id,oa.status,oa.lease_until
 FROM cronhub.execution_attempts oa JOIN cronhub.execution_targets ot ON ot.id=oa.target_id
 WHERE oa.finished_at IS NULL AND ot.job_id=(SELECT x.job_id FROM cronhub.execution_targets x WHERE x.execution_id=$1 LIMIT 1))
 `

const overlapLateral = ` CROSS JOIN LATERAL (SELECT count(*) AS unfinished,
        coalesce(bool_or(unf.status='unknown' OR (unf.status<>'claimed' AND unf.lease_until IS NOT NULL AND unf.lease_until<=clock_timestamp())),false) AS unknown,
        coalesce(bool_or(unf.status='queued'),false) AS pending
   FROM unf WHERE unf.runner_id=t.runner_id AND unf.target_id<>t.id) ov`

// ingestOverlap records skipped_overlap for every target of the execution that the policy refuses, and returns how many
// it ended. Manual runs use it right after ledger.Record created them; the scheduler has its own loop because it also
// handles missed ticks and policy_denied.
func ingestOverlap(ctx context.Context, tx pgx.Tx, ref ledger.Revision, execution uuid.UUID, now time.Time) (int, error) {
	rows, err := tx.Query(ctx, overlapWith+`SELECT t.id,t.runner_id,t.env,a.id,r.concurrency_policy,r.max_parallel,ov.unfinished,ov.unknown,ov.pending
 FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id
 JOIN cronhub.job_revisions r ON r.id=t.revision_id`+overlapLateral+`
 WHERE t.execution_id=$1 ORDER BY t.runner_id`, execution)
	if err != nil {
		return 0, err
	}
	var skipped []ledger.Address
	for rows.Next() {
		addr := ledger.Address{ScopeID: ref.ScopeID, ExecutionID: execution, RevisionID: ref.RevisionID}
		var policy string
		var maxParallel, unfinished int
		var unknown, pending bool
		if err := rows.Scan(&addr.TargetID, &addr.RunnerID, &addr.Environment, &addr.AttemptID, &policy, &maxParallel, &unfinished, &unknown, &pending); err != nil {
			rows.Close()
			return 0, err
		}
		if overlapSkips(policy, maxParallel, unfinished, unknown, pending) {
			skipped = append(skipped, addr)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, addr := range skipped {
		if _, err := ledger.Ingest(ctx, tx, addr, ledger.Event{SourceID: uuid.New(), Status: ledger.SkippedOverlap, At: now}, now); err != nil {
			return 0, err
		}
	}
	return len(skipped), nil
}
