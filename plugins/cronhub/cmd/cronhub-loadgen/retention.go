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
//	R6-runs    no pass failed or was cancelled, none ran again after a failure or timeout (core.jobs has no timed_out
//	           status: a failed or timed out run with attempts left is requeued and ends succeeded with attempt > 1).
//	R6-drain   deletion keeps up with new history: attempts finished more than 30 days ago fall between the start and
//	           the end of the window (or are gone). Equal and above zero fails: nothing was deleted, or no faster than
//	           history aged. Inside a window shorter than 30 days nothing new becomes old, so the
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

// retentionGates evaluates R6 from the core job runs of the whole run (warm-up and drain included, not only the
// measured window) and the old-attempt counts of the window.
func retentionGates(jobs []coreJob, ret retentionReport) []gateRow {
	var runs, bad, retried, overdue int64
	var maxS, oldest float64
	var statuses []string
	for _, j := range jobs {
		if j.Name != retentionJob {
			continue
		}
		runs += j.N
		maxS = max(maxS, j.Max)
		oldest = max(oldest, j.RunningAge)
		overdue += j.RunningOver
		retried += j.Retried
		statuses = append(statuses, fmt.Sprintf("%s x%d", j.Status, j.N))
		switch j.Status {
		case "succeeded", "running", "queued":
		default: // failed, cancelled, anything else
			bad += j.N
		}
	}
	var out []gateRow
	const drainWhat = "attempts older than 30 days fall over the window (deletion keeps up with new history)"
	if runs == 0 {
		nm := "no " + retentionJob + " run in the core job log"
		out = append(out,
			gateRow{"R6-budget", "retention pass duration (10 s budget + one batch)", "<= 10.5 s", nm, nil},
			gateRow{"R6-runs", "retention passes failed, cancelled or retried", "0", nm, nil})
	} else {
		out = append(out,
			gateRow{"R6-budget", "retention pass duration (10 s budget + one batch of about 0.5 s), whole run", "<= 10.5 s",
				fmt.Sprintf("max finished=%.2f s over %d runs (overshoot of the 10 s budget %.2f s); unfinished runs older than 10.5 s=%d (oldest %.1f s)", maxS, runs, max(maxS-retentionBudgetS, 0), overdue, oldest),
				yes(maxS <= retentionMaxPassS && overdue == 0)},
			gateRow{"R6-runs", "retention passes failed or cancelled, or run again after a failure or timeout (core.jobs attempt > 1), whole run", "0",
				fmt.Sprintf("failed/cancelled=%d retried=%d of %d runs (%s)", bad, retried, runs, strings.Join(statuses, ", ")), yes(bad == 0 && retried == 0)})
	}
	switch {
	case ret.OldStart < 0 || ret.OldEnd < 0:
		out = append(out, gateRow{"R6-drain", drainWhat, "end < start, or end = 0", "old-attempt count unavailable at window start or end", nil})
	case ret.OldStart == 0 && ret.OldEnd == 0:
		out = append(out, gateRow{"R6-drain", drainWhat, "end < start, or end = 0", "no history older than 30 days at either end of the window (run with -seed-old-attempts or a database older than 30 days)", nil})
	default:
		obs := fmt.Sprintf("old attempts %d -> %d (%+d)", ret.OldStart, ret.OldEnd, ret.OldEnd-ret.OldStart)
		if ret.DeletedAttempts >= 0 {
			obs += fmt.Sprintf("; retention DELETE removed %d attempt rows in the window", ret.DeletedAttempts)
		}
		// A backlog at the start must shrink (or be gone). Equal and above zero means no deletion, or deletion no faster than new history.
		out = append(out, gateRow{"R6-drain", drainWhat, "end < start, or end = 0", obs, yes(ret.OldEnd < ret.OldStart || ret.OldEnd == 0)})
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
