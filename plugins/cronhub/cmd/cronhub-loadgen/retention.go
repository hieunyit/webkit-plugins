package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Gate R6 (owner decision 2026-12-27): history deletion by cronhub.archive_reconcile, judged apart from R5.
//
//	R6-budget  every pass takes at most the 10 s budget plus one batch (about 0.5 s): duration <= 10.5 s.
//	R6-runs    no pass failed or timed out.
//	R6-drain   deletion keeps up with new history: attempts finished more than 30 days ago do not increase between the
//	           start and the end of the window. Inside a window shorter than 30 days nothing new becomes old, so the
//	           count can only fall if the sweep deletes; in a longer window it falls only if the sweep deletes at least
//	           as fast as attempts age past 30 days, that is as fast as they were created 30 days earlier.
const (
	retentionJob       = "cronhub.archive_reconcile"
	retentionMaxPassS  = 10.5
	retentionBudgetS   = 10.0
	retentionOldSQL    = `SELECT count(*) FROM cronhub.execution_attempts WHERE finished_at < now() - interval '30 days'`
	retentionNotMeasur = -1
)

// retentionReport is what the loadgen measures itself. Counts are taken once at the start and once at the end of the
// window (two scans, not one per minute); -1 means the count failed.
type retentionReport struct {
	OldStart        int64 `json:"old_attempts_window_start"`
	OldEnd          int64 `json:"old_attempts_window_end"`
	DeletedAttempts int64 `json:"deleted_attempts_pg_stat_statements"` // rows of the retention DELETE on execution_attempts; -1 not read
}

func newRetentionReport() retentionReport {
	return retentionReport{OldStart: retentionNotMeasur, OldEnd: retentionNotMeasur, DeletedAttempts: retentionNotMeasur}
}

// countOldAttempts counts the attempts the retention may delete (finished more than 30 days ago); -1 on error.
func countOldAttempts(ctx context.Context, db *pgxpool.Pool) int64 {
	n, err := one[int64](ctx, db, retentionOldSQL)
	if err != nil {
		return retentionNotMeasur
	}
	return n
}

type gateRow struct {
	ID, What, Limit, Observed string
	OK                        *bool // nil: not measured
}

// retentionGates evaluates R6 from the core job runs of the run and the old-attempt counts.
func retentionGates(jobs []coreJob, ret retentionReport) []gateRow {
	var runs, bad int64
	var maxS float64
	var statuses []string
	for _, j := range jobs {
		if j.Name != retentionJob {
			continue
		}
		runs += j.N
		maxS = max(maxS, j.Max)
		statuses = append(statuses, fmt.Sprintf("%s x%d", j.Status, j.N))
		switch j.Status {
		case "succeeded", "running", "queued":
		default:
			bad += j.N
		}
	}
	var out []gateRow
	if runs == 0 {
		nm := "no " + retentionJob + " run in the core job log"
		out = append(out,
			gateRow{"R6-budget", "retention pass duration (10 s budget + one batch)", "<= 10.5 s", nm, nil},
			gateRow{"R6-runs", "retention passes failed or timed out", "0", nm, nil})
	} else {
		out = append(out,
			gateRow{"R6-budget", "retention pass duration (10 s budget + one batch of about 0.5 s)", "<= 10.5 s",
				fmt.Sprintf("max=%.2f s over %d runs (over the 10 s budget: see max; overshoot %.2f s)", maxS, runs, max(maxS-retentionBudgetS, 0)), yes(maxS <= retentionMaxPassS)},
			gateRow{"R6-runs", "retention passes failed or timed out", "0", fmt.Sprintf("%d of %d runs (%s)", bad, runs, strings.Join(statuses, ", ")), yes(bad == 0)})
	}
	switch {
	case ret.OldStart < 0 || ret.OldEnd < 0:
		out = append(out, gateRow{"R6-drain", "attempts older than 30 days do not increase over the window (deletion keeps up with new history)", "end <= start", "old-attempt count unavailable at window start or end", nil})
	case ret.OldStart == 0 && ret.OldEnd == 0:
		out = append(out, gateRow{"R6-drain", "attempts older than 30 days do not increase over the window (deletion keeps up with new history)", "end <= start", "no history older than 30 days at either end of the window (run with -seed-old-attempts or a database older than 30 days)", nil})
	default:
		obs := fmt.Sprintf("old attempts %d -> %d (%+d)", ret.OldStart, ret.OldEnd, ret.OldEnd-ret.OldStart)
		if ret.DeletedAttempts >= 0 {
			obs += fmt.Sprintf("; retention DELETE removed %d attempt rows in the window", ret.DeletedAttempts)
		}
		out = append(out, gateRow{"R6-drain", "attempts older than 30 days do not increase over the window (deletion keeps up with new history)", "end <= start", obs, yes(ret.OldEnd <= ret.OldStart)})
	}
	return out
}

// requestStatementGate is R5: the worst mean among the counted statements (top 8 by total time after the filter).
func requestStatementGate(rep statementReport, read bool) gateRow {
	const what = "mean time of the request-path statements (top 8 by total time; background jobs and harness statements excluded, listed in the Ledger section)"
	if !read || rep.Examined == 0 {
		return gateRow{"R5", what, "<= 50 ms", "pg_stat_statements unavailable", nil}
	}
	if len(rep.Top) == 0 {
		return gateRow{"R5", what, "<= 50 ms", "no request-path statement in pg_stat_statements; excluded: " + rep.excludedText(), nil}
	}
	worst := 0.0
	for _, t := range rep.Top {
		worst = max(worst, t.MeanMS)
	}
	return gateRow{"R5", what, "<= 50 ms", fmt.Sprintf("worst mean=%.1f ms over %d statements; excluded: %s", worst, len(rep.Top), rep.excludedText()), yes(worst <= 50)}
}
