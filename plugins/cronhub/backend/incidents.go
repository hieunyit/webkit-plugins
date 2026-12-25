package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Incidents (plan lines 82 and 97, CH12): operational conditions derived from the ledger and the machine state by a
// minutely job. The design is in docs/architecture/CH12-incidents.md. Everything here is a function of the database and
// of one injected instant, so tests run it with a fake clock.

const (
	incidentNotificationType = "cronhub.incident_opened"

	// incidentLookback bounds how far back finished attempts are inspected: a failure with no later success clears
	// itself after a day without a new event.
	incidentLookback = 24 * time.Hour
	// incidentStateHorizon is how long the state tables keep rows: the lookback plus an hour, so a pass whose clock is a
	// little behind never finds the state pruned under it.
	incidentStateHorizon = incidentLookback + time.Hour
	// runnerOfflineAfter is how long a bound runner stays silent before it is an incident. The dataset counts a runner
	// offline after 90 seconds; an incident needs a calmer threshold so one missed heartbeat opens nothing.
	runnerOfflineAfter = 5 * time.Minute
	// pauseAckGrace is how long a Local runner may take to confirm a pause before it is an incident.
	pauseAckGrace = 5 * time.Minute
	// manualResolveHold keeps a manually resolved condition from reopening on the very next pass; it reopens at once
	// when a newer failing attempt arrives.
	manualResolveHold = time.Hour
	// incidentNotifyInterval rate-limits notifications per (scope, kind): a storm is one coalesced message.
	incidentNotifyInterval = 15 * time.Minute
	// rootNewDigestKind is announced whatever its state and is not rate-limited (see announceableSQL).
	rootNewDigestKind = "root_new_digest"
	// maxIncidentRecipients bounds one notification round (members of the workspace group read for it).
	maxIncidentRecipients = 500
	// incidentSendsPerPass caps the notifications one pass sends, across all groups. The core refuses a plugin more than
	// notify_per_minute (default 120) sends in a minute with 54000; the pass stays well below it and continues the round
	// on the next pass. If the host's limit is lower anyway, the 54000 stops the pass cleanly (see deliverBatch).
	incidentSendsPerPass = 60
)

// incidentReconcileEvery is how often a pass first rebuilds the state tables from execution_attempts (the repair of
// drift the result path cannot rule out: a replica of an older build, a manual change, a restore). A variable so tests
// can force or forbid it.
var incidentReconcileEvery = time.Hour

const (
	incidentOpen         = "open"
	incidentAcknowledged = "acknowledged"
	incidentResolved     = "resolved"
)

var (
	incidentKinds = []string{"attempt_failed", "attempt_unknown", "tick_missed", "runner_offline",
		"runner_reenroll_required", "local_offline_expired", "pause_unacknowledged", "root_new_digest",
		"runner_launcher_unavailable", "runner_root_withheld"}
	incidentSeverities = []string{"critical", "warning"}
	incidentStatuses   = []string{incidentOpen, incidentAcknowledged, incidentResolved}
)

// incidentKindLabels are the vi/en names used in notifications.
var incidentKindLabels = map[string][2]string{
	"attempt_failed":              {"Lần chạy lỗi", "Failed runs"},
	"attempt_unknown":             {"Lần chạy chưa xác định", "Runs with unknown outcome"},
	"tick_missed":                 {"Lỡ lịch", "Missed schedule ticks"},
	"runner_offline":              {"Runner mất kết nối", "Runners offline"},
	"runner_reenroll_required":    {"Runner cần đăng ký lại", "Runners needing re-enrollment"},
	"local_offline_expired":       {"Lịch cục bộ hết hạn offline", "Local schedules past the offline limit"},
	"pause_unacknowledged":        {"Tạm dừng chưa được runner xác nhận", "Pauses not acknowledged by the runner"},
	"root_new_digest":             {"Mã mới chạy với quyền root", "New code started as root"},
	"runner_launcher_unavailable": {"Runner thiếu trình khởi chạy tác vụ", "Runner task launcher unavailable"},
	"runner_root_withheld":        {"Runner không nhận việc chạy với quyền root", "Runner withholds root work"},
}

// incidentRootWithheldBranch is the raw row of runner_root_withheld (managed-scripts.md 4.3, owner decision F1
// 2026-12-25): an enabled binding that does not offer root while an active (published) root job targets the runner,
// Central or Local, a script revision with run_as root or a catalog revision whose entry the runner names in
// profile.root_withheld_tasks (a withheld entry leaves the catalog, so the marks of catalog_root/1 cannot show it).
//
// Two ways to know the runner withholds root. A runner that advertises root_withheld/1 and sends profile.root_withheld
// (memory_cap_unknown, deny_root or root_dir_refused) says why, and its detail.cause is that value. Otherwise the rule
// falls back to profile.root false with launcher not false and no root_withheld member, for script revisions only: a
// root script revision can be created only while the target advertises root true (run_as_not_offered), so a later root
// false is a withdrawal, and launcher false is excluded because runner_launcher_unavailable already says that. The
// fallback cannot see catalog entries (a withheld one is not in the catalog and only a root_withheld member names it).
// Its cause depends on the runner: a runner with the capability that sends no member says the admin turned root off
// (owner decision G1 2026-12-25), cause root_off; a runner before the capability cannot say, cause not_reported. A
// member always decides the cause; one SELECT row per binding is what keeps one runner to one incident. Both ways exclude launcher false, so
// runner_launcher_unavailable and this incident never both fire for one runner.
// The name of the capability is spelled as a literal, like the launcher rule's.
const incidentRootWithheldBranch = `SELECT r.scope_id, r.env, 'runner_root_withheld', 'runner', r.id::text, NULL, r.id, r.name, NULL, NULL, NULL, r.name
  FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id
  WHERE b.revoked_at IS NULL AND b.disabled_at IS NULL AND NOT coalesce(b.profile, '{}'::jsonb) @> '{"root": true}'::jsonb AND (
    (b.capabilities @> ARRAY['root_withheld/1'] AND coalesce(b.profile, '{}'::jsonb) ? 'root_withheld'
        AND NOT coalesce(b.profile, '{}'::jsonb) @> '{"launcher": false}'::jsonb)
    OR (coalesce(b.profile, '{}'::jsonb) @> '{"root": false}'::jsonb AND NOT coalesce(b.profile, '{}'::jsonb) ? 'root_withheld'
        AND NOT coalesce(b.profile, '{}'::jsonb) @> '{"launcher": false}'::jsonb))
  AND EXISTS (
    SELECT FROM cronhub.jobs j JOIN cronhub.job_revisions v ON v.id=j.active_revision_id
    WHERE j.scope_id=r.scope_id AND j.archived_at IS NULL AND r.id = ANY(v.target_ids) AND (
      (v.task_kind='script' AND v.run_as='root')
      OR (v.task_kind='catalog' AND b.capabilities @> ARRAY['root_withheld/1']
          AND coalesce(b.profile->'root_withheld_tasks', '[]'::jsonb) @> jsonb_build_array(jsonb_build_object('task_id',v.catalog_id,'task_version',v.catalog_version,
            'policy_id',v.policy_id,'policy_version',v.policy_version)))))`

// incidentConditions turns the current database state into one row per (scope, kind, subject) and applies it to the
// incidents table in one statement: refresh what changed, open what is new, resolve what no longer holds.
//
//	$1 now, $2 lookback start, $3 offline cutoff, $4 pause-ack cutoff, $5 manual-resolve hold start
//
// This is the incremental derivation (CH14 F7). The failing attempts of the last day are not found by scanning
// execution_attempts: the result path mirrors every finished attempt into incident_events (failed, timed_out, missed)
// and incident_pair_state (the last success per job and runner) in the same transaction as the attempt itself, so the
// pass reads a table that holds only the failures of the window. Everything after the ev CTE is textually identical to
// the full derivation (incidentFullReconcileSQL, the test oracle and the repair path; a test compares the two tails),
// and ev selects exactly what fin/ok/ev select there: the failing attempts finished in (lookback, now] that are newer
// than the last success of the same (job, runner).
//
// Event kinds: attempt_failed and tick_missed are derived independently of each other: each holds while that class of
// attempt exists after the last success of the same (job, runner), so a failed -> missed -> failed sequence never flaps
// one record into the other. Every failing attempt is counted once through last_event_at, and an episode never
// re-counts what an earlier resolved incident of the same subject already covered (floors). State kinds have no
// events: they keep the count of the first detection, except attempt_unknown, which counts the unknown attempts. A
// manually resolved state condition does not reopen for manualResolveHold; an event kind reopens at once, and only for
// an event newer than the resolution.
//
// root_new_digest (managed-scripts.md 4.3) is an event kind too: one incident per first root start of a key (runner,
// code reference, run_as, effective arguments digest) in cronhub.root_first_starts, open (critical, notified through
// the grouped per-(scope, kind) rounds below) for 24 h after that start, then resolved automatically. The key is the
// subject, so a new key is a new incident and a new notification, and a repeat of a known key inserts no row and
// changes nothing. A manual resolution is a floor like for the failures, so it is not reopened.
//
// last_seen_at moves only when something changed (a new event, a new label or detail, more unknown attempts): a pass
// over an unchanged condition rewrites nothing.
const incidentReconcileSQL = `
WITH ev AS (
  SELECT e.job_id, e.runner_id, e.scope_id, e.env, e.execution_id, e.runner_name, e.attempt_id, e.finished_at, e.kind
  FROM cronhub.incident_events e
  LEFT JOIN cronhub.incident_pair_state ok ON ok.job_id=e.job_id AND ok.runner_id=e.runner_id
  WHERE e.finished_at > $2 AND e.finished_at <= $1 AND (ok.last_success_at IS NULL OR e.finished_at > ok.last_success_at)
), floors AS (
  SELECT DISTINCT ON (h.scope_id, h.kind, h.subject_key) h.scope_id, h.kind, h.subject_key,
         CASE WHEN h.resolution='manual' THEN greatest(h.last_event_at, h.resolved_at) ELSE h.last_event_at END AS at
  FROM cronhub.incidents h
  WHERE h.status='resolved' AND h.kind IN ('attempt_failed','tick_missed','root_new_digest') AND h.resolved_at > $2
  ORDER BY h.scope_id, h.kind, h.subject_key, h.resolved_at DESC
), raw AS (
  SELECT e.scope_id, e.env, e.kind, 'job' AS subject_type, e.job_id::text AS subject_key, e.job_id, NULL::uuid AS runner_id,
         j.slug AS label, e.finished_at AS event_at, e.execution_id, e.attempt_id, e.runner_name
  FROM ev e JOIN cronhub.jobs j ON j.id=e.job_id
  LEFT JOIN floors fl ON fl.scope_id=e.scope_id AND fl.kind=e.kind AND fl.subject_key=e.job_id::text
  WHERE fl.at IS NULL OR e.finished_at > fl.at
  UNION ALL
  SELECT t.scope_id, t.env, 'attempt_unknown', 'job', t.job_id::text, t.job_id, NULL, j.slug,
         NULL, t.execution_id, a.id, t.runner_name
  FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
  JOIN cronhub.jobs j ON j.id=t.job_id WHERE a.status='unknown'
  UNION ALL
  SELECT r.scope_id, r.env, 'runner_offline', 'runner', r.id::text, NULL, r.id, r.name, NULL, NULL, NULL, r.name
  FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id
  WHERE b.revoked_at IS NULL AND b.disabled_at IS NULL AND r.last_seen_at IS NOT NULL AND r.last_seen_at <= $3
  UNION ALL
  SELECT r.scope_id, r.env, 'runner_reenroll_required', 'runner', r.id::text, NULL, r.id, r.name, NULL, NULL, NULL, r.name
  FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id
  WHERE b.revoked_at IS NOT NULL AND EXISTS (
    SELECT FROM cronhub.jobs j JOIN cronhub.job_revisions v ON v.id=j.active_revision_id
    WHERE j.scope_id=r.scope_id AND j.archived_at IS NULL AND r.id = ANY(v.target_ids))
  UNION ALL
  SELECT r.scope_id, r.env, 'runner_launcher_unavailable', 'runner', r.id::text, NULL, r.id, r.name, NULL, NULL, NULL, r.name
  FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id
  WHERE b.revoked_at IS NULL AND b.disabled_at IS NULL AND (
    (coalesce(b.profile, '{}'::jsonb) @> '{"launcher": false}'::jsonb AND EXISTS (
      SELECT FROM cronhub.jobs j JOIN cronhub.job_revisions v ON v.id=j.active_revision_id
      WHERE j.scope_id=r.scope_id AND j.archived_at IS NULL AND v.task_kind='script' AND r.id = ANY(v.target_ids)))
    OR (b.capabilities @> ARRAY['catalog_launcher/1'] AND NOT b.capabilities @> ARRAY['task_launcher/1'] AND EXISTS (
      SELECT FROM cronhub.jobs j JOIN cronhub.job_revisions v ON v.id=j.active_revision_id
      WHERE j.scope_id=r.scope_id AND j.archived_at IS NULL AND v.task_kind='catalog' AND r.id = ANY(v.target_ids))))
  UNION ALL
  ` + incidentRootWithheldBranch + `
  UNION ALL
  SELECT j.scope_id, j.env, 'local_offline_expired', 'assignment', j.id::text||':'||r.id::text, j.id, r.id,
         j.slug||' / '||r.name, NULL, NULL, NULL, r.name
  FROM cronhub.schedule_assignments sa JOIN cronhub.jobs j ON j.id=sa.job_id JOIN cronhub.runners r ON r.id=sa.runner_id
  WHERE sa.stopped_at IS NULL AND sa.valid_until <= $1 AND j.archived_at IS NULL
  UNION ALL
  SELECT j.scope_id, j.env, 'pause_unacknowledged', 'assignment', j.id::text||':'||r.id::text, j.id, r.id,
         j.slug||' / '||r.name, NULL, NULL, NULL, r.name
  FROM cronhub.schedule_assignments sa JOIN cronhub.jobs j ON j.id=sa.job_id JOIN cronhub.runners r ON r.id=sa.runner_id
  WHERE sa.stopped_at IS NULL AND sa.valid_until > $1 AND sa.pause_acked_at IS NULL AND j.archived_at IS NULL
    AND j.pause_requested_at IS NOT NULL AND j.pause_requested_at <= $4
  UNION ALL
  SELECT t.scope_id, t.env, 'root_new_digest', 'assignment', rk.key, t.job_id, f.runner_id,
         j.slug||' / '||t.runner_name, f.first_started_at, t.execution_id, f.attempt_id, t.runner_name
  FROM cronhub.root_first_starts f JOIN cronhub.execution_attempts a ON a.id=f.attempt_id
  JOIN cronhub.execution_targets t ON t.id=a.target_id JOIN cronhub.jobs j ON j.id=t.job_id
  CROSS JOIN LATERAL (SELECT 'root:'||f.runner_id::text||':'||f.code_ref||':'||encode(f.effective_args_digest,'hex') AS key) rk
  LEFT JOIN floors fl ON fl.scope_id=t.scope_id AND fl.kind='root_new_digest' AND fl.subject_key=rk.key
  WHERE f.first_started_at > $2 AND f.first_started_at <= $1 AND (fl.at IS NULL OR f.first_started_at > fl.at)
), grouped AS (
  SELECT r.scope_id, r.kind, r.subject_key, i.id AS existing_id,
         (array_agg(r.subject_type))[1] AS subject_type, (array_agg(r.env))[1] AS env,
         (array_agg(r.job_id))[1] AS job_id, (array_agg(r.runner_id))[1] AS runner_id,
         (array_agg(r.label))[1] AS label, count(*) AS rows_n,
         count(*) FILTER (WHERE r.event_at IS NOT NULL AND (i.last_event_at IS NULL OR r.event_at > i.last_event_at)) AS new_events,
         min(r.event_at) AS first_event_at, max(r.event_at) AS last_event_at,
         jsonb_strip_nulls(jsonb_build_object(
           'execution_id', (array_agg(r.execution_id ORDER BY r.event_at DESC NULLS LAST, r.attempt_id))[1],
           'attempt_id', (array_agg(r.attempt_id ORDER BY r.event_at DESC NULLS LAST, r.attempt_id))[1],
           'runner_name', (array_agg(r.runner_name ORDER BY r.event_at DESC NULLS LAST, r.attempt_id))[1],
           'cause', (array_agg(CASE WHEN r.kind='runner_root_withheld' THEN coalesce(rb.profile->>'root_withheld', CASE WHEN rb.capabilities @> ARRAY['root_withheld/1'] THEN 'root_off' ELSE 'not_reported' END) END))[1])) AS detail
  FROM raw r LEFT JOIN cronhub.runner_bindings rb ON rb.runner_id=r.runner_id
  LEFT JOIN cronhub.incidents i ON i.scope_id=r.scope_id AND i.kind=r.kind AND i.subject_key=r.subject_key AND i.status <> 'resolved'
  GROUP BY r.scope_id, r.kind, r.subject_key, i.id, i.last_event_at
), conds AS (
  SELECT g.* FROM grouped g
  WHERE g.existing_id IS NOT NULL OR g.last_event_at IS NOT NULL OR NOT EXISTS (
    SELECT FROM cronhub.incidents h WHERE h.scope_id=g.scope_id AND h.kind=g.kind AND h.subject_key=g.subject_key
      AND h.status='resolved' AND h.resolution='manual' AND h.resolved_at > $5)
), resolved AS (
  UPDATE cronhub.incidents n SET status='resolved', resolved_at=$1, resolution='auto', version=version+1
  WHERE n.status <> 'resolved' AND NOT EXISTS (SELECT FROM conds c WHERE c.existing_id=n.id)
  RETURNING n.id
), refreshed AS (
  UPDATE cronhub.incidents n SET last_seen_at=$1,
         occurrences=CASE WHEN c.kind='attempt_unknown' THEN greatest(n.occurrences, c.rows_n) ELSE n.occurrences+c.new_events END,
         last_event_at=coalesce(c.last_event_at, n.last_event_at), subject_label=c.label, detail=c.detail
  FROM conds c WHERE n.id=c.existing_id AND n.status <> 'resolved'
    AND (c.new_events > 0 OR (c.kind='attempt_unknown' AND c.rows_n > n.occurrences)
         OR n.subject_label IS DISTINCT FROM c.label OR n.detail IS DISTINCT FROM c.detail)
  RETURNING n.id
), opened AS (
  INSERT INTO cronhub.incidents (id, scope_id, env, kind, severity, subject_type, subject_key, job_id, runner_id, subject_label,
                                 status, first_seen_at, last_seen_at, last_event_at, occurrences, detail)
  SELECT gen_random_uuid(), c.scope_id, c.env, c.kind,
         CASE WHEN c.kind IN ('attempt_failed','attempt_unknown','local_offline_expired','root_new_digest') THEN 'critical' ELSE 'warning' END,
         c.subject_type, c.subject_key, c.job_id, c.runner_id, c.label, 'open',
         least($1::timestamptz, coalesce(c.first_event_at, $1::timestamptz)), $1, c.last_event_at,
         CASE WHEN c.kind='attempt_unknown' THEN greatest(c.rows_n, 1) ELSE greatest(c.new_events, 1) END, c.detail
  FROM conds c WHERE c.existing_id IS NULL
  ON CONFLICT (scope_id, kind, subject_key) WHERE status <> 'resolved' DO NOTHING
  RETURNING id
)
SELECT (SELECT count(*) FROM opened), (SELECT count(*) FROM refreshed), (SELECT count(*) FROM resolved)`

// incidentFullReconcileSQL is the derivation as it was before the incremental pass (CH12): it scans every attempt
// finished in the last 24 h (CTE fin). It stays as the oracle of the equivalence test and as the reference the
// reconciliation repairs the state tables against; the job does not run it. Same parameters as incidentReconcileSQL.
const incidentFullReconcileSQL = `
WITH fin AS MATERIALIZED (
  SELECT t.job_id, t.runner_id, t.scope_id, t.env, t.execution_id, t.runner_name, a.id AS attempt_id, a.status, a.finished_at
  FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
  WHERE a.finished_at > $2 AND a.finished_at <= $1 AND a.status IN ('failed','timed_out','missed','succeeded')
), ok AS (
  SELECT job_id, runner_id, max(finished_at) AS at FROM fin WHERE status='succeeded' GROUP BY job_id, runner_id
), ev AS (
  SELECT f.*, CASE WHEN f.status='missed' THEN 'tick_missed' ELSE 'attempt_failed' END AS kind
  FROM fin f LEFT JOIN ok ON ok.job_id=f.job_id AND ok.runner_id=f.runner_id
  WHERE f.status <> 'succeeded' AND (ok.at IS NULL OR f.finished_at > ok.at)
), floors AS (
  SELECT DISTINCT ON (h.scope_id, h.kind, h.subject_key) h.scope_id, h.kind, h.subject_key,
         CASE WHEN h.resolution='manual' THEN greatest(h.last_event_at, h.resolved_at) ELSE h.last_event_at END AS at
  FROM cronhub.incidents h
  WHERE h.status='resolved' AND h.kind IN ('attempt_failed','tick_missed','root_new_digest') AND h.resolved_at > $2
  ORDER BY h.scope_id, h.kind, h.subject_key, h.resolved_at DESC
), raw AS (
  SELECT e.scope_id, e.env, e.kind, 'job' AS subject_type, e.job_id::text AS subject_key, e.job_id, NULL::uuid AS runner_id,
         j.slug AS label, e.finished_at AS event_at, e.execution_id, e.attempt_id, e.runner_name
  FROM ev e JOIN cronhub.jobs j ON j.id=e.job_id
  LEFT JOIN floors fl ON fl.scope_id=e.scope_id AND fl.kind=e.kind AND fl.subject_key=e.job_id::text
  WHERE fl.at IS NULL OR e.finished_at > fl.at
  UNION ALL
  SELECT t.scope_id, t.env, 'attempt_unknown', 'job', t.job_id::text, t.job_id, NULL, j.slug,
         NULL, t.execution_id, a.id, t.runner_name
  FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
  JOIN cronhub.jobs j ON j.id=t.job_id WHERE a.status='unknown'
  UNION ALL
  SELECT r.scope_id, r.env, 'runner_offline', 'runner', r.id::text, NULL, r.id, r.name, NULL, NULL, NULL, r.name
  FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id
  WHERE b.revoked_at IS NULL AND b.disabled_at IS NULL AND r.last_seen_at IS NOT NULL AND r.last_seen_at <= $3
  UNION ALL
  SELECT r.scope_id, r.env, 'runner_reenroll_required', 'runner', r.id::text, NULL, r.id, r.name, NULL, NULL, NULL, r.name
  FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id
  WHERE b.revoked_at IS NOT NULL AND EXISTS (
    SELECT FROM cronhub.jobs j JOIN cronhub.job_revisions v ON v.id=j.active_revision_id
    WHERE j.scope_id=r.scope_id AND j.archived_at IS NULL AND r.id = ANY(v.target_ids))
  UNION ALL
  SELECT r.scope_id, r.env, 'runner_launcher_unavailable', 'runner', r.id::text, NULL, r.id, r.name, NULL, NULL, NULL, r.name
  FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id
  WHERE b.revoked_at IS NULL AND b.disabled_at IS NULL AND (
    (coalesce(b.profile, '{}'::jsonb) @> '{"launcher": false}'::jsonb AND EXISTS (
      SELECT FROM cronhub.jobs j JOIN cronhub.job_revisions v ON v.id=j.active_revision_id
      WHERE j.scope_id=r.scope_id AND j.archived_at IS NULL AND v.task_kind='script' AND r.id = ANY(v.target_ids)))
    OR (b.capabilities @> ARRAY['catalog_launcher/1'] AND NOT b.capabilities @> ARRAY['task_launcher/1'] AND EXISTS (
      SELECT FROM cronhub.jobs j JOIN cronhub.job_revisions v ON v.id=j.active_revision_id
      WHERE j.scope_id=r.scope_id AND j.archived_at IS NULL AND v.task_kind='catalog' AND r.id = ANY(v.target_ids))))
  UNION ALL
  ` + incidentRootWithheldBranch + `
  UNION ALL
  SELECT j.scope_id, j.env, 'local_offline_expired', 'assignment', j.id::text||':'||r.id::text, j.id, r.id,
         j.slug||' / '||r.name, NULL, NULL, NULL, r.name
  FROM cronhub.schedule_assignments sa JOIN cronhub.jobs j ON j.id=sa.job_id JOIN cronhub.runners r ON r.id=sa.runner_id
  WHERE sa.stopped_at IS NULL AND sa.valid_until <= $1 AND j.archived_at IS NULL
  UNION ALL
  SELECT j.scope_id, j.env, 'pause_unacknowledged', 'assignment', j.id::text||':'||r.id::text, j.id, r.id,
         j.slug||' / '||r.name, NULL, NULL, NULL, r.name
  FROM cronhub.schedule_assignments sa JOIN cronhub.jobs j ON j.id=sa.job_id JOIN cronhub.runners r ON r.id=sa.runner_id
  WHERE sa.stopped_at IS NULL AND sa.valid_until > $1 AND sa.pause_acked_at IS NULL AND j.archived_at IS NULL
    AND j.pause_requested_at IS NOT NULL AND j.pause_requested_at <= $4
  UNION ALL
  SELECT t.scope_id, t.env, 'root_new_digest', 'assignment', rk.key, t.job_id, f.runner_id,
         j.slug||' / '||t.runner_name, f.first_started_at, t.execution_id, f.attempt_id, t.runner_name
  FROM cronhub.root_first_starts f JOIN cronhub.execution_attempts a ON a.id=f.attempt_id
  JOIN cronhub.execution_targets t ON t.id=a.target_id JOIN cronhub.jobs j ON j.id=t.job_id
  CROSS JOIN LATERAL (SELECT 'root:'||f.runner_id::text||':'||f.code_ref||':'||encode(f.effective_args_digest,'hex') AS key) rk
  LEFT JOIN floors fl ON fl.scope_id=t.scope_id AND fl.kind='root_new_digest' AND fl.subject_key=rk.key
  WHERE f.first_started_at > $2 AND f.first_started_at <= $1 AND (fl.at IS NULL OR f.first_started_at > fl.at)
), grouped AS (
  SELECT r.scope_id, r.kind, r.subject_key, i.id AS existing_id,
         (array_agg(r.subject_type))[1] AS subject_type, (array_agg(r.env))[1] AS env,
         (array_agg(r.job_id))[1] AS job_id, (array_agg(r.runner_id))[1] AS runner_id,
         (array_agg(r.label))[1] AS label, count(*) AS rows_n,
         count(*) FILTER (WHERE r.event_at IS NOT NULL AND (i.last_event_at IS NULL OR r.event_at > i.last_event_at)) AS new_events,
         min(r.event_at) AS first_event_at, max(r.event_at) AS last_event_at,
         jsonb_strip_nulls(jsonb_build_object(
           'execution_id', (array_agg(r.execution_id ORDER BY r.event_at DESC NULLS LAST, r.attempt_id))[1],
           'attempt_id', (array_agg(r.attempt_id ORDER BY r.event_at DESC NULLS LAST, r.attempt_id))[1],
           'runner_name', (array_agg(r.runner_name ORDER BY r.event_at DESC NULLS LAST, r.attempt_id))[1],
           'cause', (array_agg(CASE WHEN r.kind='runner_root_withheld' THEN coalesce(rb.profile->>'root_withheld', CASE WHEN rb.capabilities @> ARRAY['root_withheld/1'] THEN 'root_off' ELSE 'not_reported' END) END))[1])) AS detail
  FROM raw r LEFT JOIN cronhub.runner_bindings rb ON rb.runner_id=r.runner_id
  LEFT JOIN cronhub.incidents i ON i.scope_id=r.scope_id AND i.kind=r.kind AND i.subject_key=r.subject_key AND i.status <> 'resolved'
  GROUP BY r.scope_id, r.kind, r.subject_key, i.id, i.last_event_at
), conds AS (
  SELECT g.* FROM grouped g
  WHERE g.existing_id IS NOT NULL OR g.last_event_at IS NOT NULL OR NOT EXISTS (
    SELECT FROM cronhub.incidents h WHERE h.scope_id=g.scope_id AND h.kind=g.kind AND h.subject_key=g.subject_key
      AND h.status='resolved' AND h.resolution='manual' AND h.resolved_at > $5)
), resolved AS (
  UPDATE cronhub.incidents n SET status='resolved', resolved_at=$1, resolution='auto', version=version+1
  WHERE n.status <> 'resolved' AND NOT EXISTS (SELECT FROM conds c WHERE c.existing_id=n.id)
  RETURNING n.id
), refreshed AS (
  UPDATE cronhub.incidents n SET last_seen_at=$1,
         occurrences=CASE WHEN c.kind='attempt_unknown' THEN greatest(n.occurrences, c.rows_n) ELSE n.occurrences+c.new_events END,
         last_event_at=coalesce(c.last_event_at, n.last_event_at), subject_label=c.label, detail=c.detail
  FROM conds c WHERE n.id=c.existing_id AND n.status <> 'resolved'
    AND (c.new_events > 0 OR (c.kind='attempt_unknown' AND c.rows_n > n.occurrences)
         OR n.subject_label IS DISTINCT FROM c.label OR n.detail IS DISTINCT FROM c.detail)
  RETURNING n.id
), opened AS (
  INSERT INTO cronhub.incidents (id, scope_id, env, kind, severity, subject_type, subject_key, job_id, runner_id, subject_label,
                                 status, first_seen_at, last_seen_at, last_event_at, occurrences, detail)
  SELECT gen_random_uuid(), c.scope_id, c.env, c.kind,
         CASE WHEN c.kind IN ('attempt_failed','attempt_unknown','local_offline_expired','root_new_digest') THEN 'critical' ELSE 'warning' END,
         c.subject_type, c.subject_key, c.job_id, c.runner_id, c.label, 'open',
         least($1::timestamptz, coalesce(c.first_event_at, $1::timestamptz)), $1, c.last_event_at,
         CASE WHEN c.kind='attempt_unknown' THEN greatest(c.rows_n, 1) ELSE greatest(c.new_events, 1) END, c.detail
  FROM conds c WHERE c.existing_id IS NULL
  ON CONFLICT (scope_id, kind, subject_key) WHERE status <> 'resolved' DO NOTHING
  RETURNING id
)
SELECT (SELECT count(*) FROM opened), (SELECT count(*) FROM refreshed), (SELECT count(*) FROM resolved)`

// incidentRebuildSQL is the reconciliation of the state tables against execution_attempts: the one place the pass reads
// the attempt table. It brings incident_events and incident_pair_state to exactly what the result path would have
// written for the attempts finished after $1 (the failures after the last success of their pair, and that last success;
// inserts what is missing, fixes what differs, removes what no attempt
// backs) and removes whatever is older than $1 (the pruning of every pass). Rows written concurrently by the result
// path are never lost: the statement works on one snapshot, an event commits together with its attempt, and a pair row
// is only changed when it still holds the value the snapshot saw. The two inserts skip, before the insert, the rows the
// snapshot already holds unchanged (an ON CONFLICT that finds a conflict for every row costs about 60 microseconds a
// row, which was most of the hourly pass at 109 000 pairs); ON CONFLICT stays for the rows that race with the result
// path. It returns six counts: events inserted, fixed,
// removed from the window, and the same for pair rows; their sum is the drift that was repaired.
//
//	$1 state horizon (now - incidentStateHorizon)
const incidentRebuildSQL = `
WITH wins AS (
  SELECT t.job_id, t.runner_id, max(a.finished_at) AS at
  FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
  WHERE a.finished_at > $1 AND a.status='succeeded' GROUP BY t.job_id, t.runner_id
), fails AS (
  SELECT a.id AS attempt_id, t.scope_id, t.env, t.job_id, t.runner_id, t.execution_id, t.runner_name, a.finished_at,
         CASE WHEN a.status='missed' THEN 'tick_missed' ELSE 'attempt_failed' END AS kind
  FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
  LEFT JOIN wins w ON w.job_id=t.job_id AND w.runner_id=t.runner_id
  WHERE a.finished_at > $1 AND a.status IN ('failed','timed_out','missed') AND (w.at IS NULL OR a.finished_at > w.at)
), pc AS (
  SELECT job_id, runner_id, last_success_at FROM cronhub.incident_pair_state
), ev_gone AS (
  DELETE FROM cronhub.incident_events e WHERE NOT EXISTS (SELECT FROM fails f WHERE f.attempt_id=e.attempt_id)
  RETURNING e.finished_at
), ev_up AS (
  INSERT INTO cronhub.incident_events AS e (attempt_id, scope_id, env, job_id, runner_id, kind, execution_id, runner_name, finished_at)
  SELECT f.attempt_id, f.scope_id, f.env, f.job_id, f.runner_id, f.kind, f.execution_id, f.runner_name, f.finished_at FROM fails f
  WHERE NOT EXISTS (SELECT FROM cronhub.incident_events x WHERE x.attempt_id=f.attempt_id AND
        (x.scope_id, x.env, x.job_id, x.runner_id, x.kind, x.execution_id, x.runner_name, x.finished_at)
        IS NOT DISTINCT FROM (f.scope_id, f.env, f.job_id, f.runner_id, f.kind, f.execution_id, f.runner_name, f.finished_at))
  ON CONFLICT (attempt_id) DO UPDATE SET scope_id=excluded.scope_id, env=excluded.env, job_id=excluded.job_id,
         runner_id=excluded.runner_id, kind=excluded.kind, execution_id=excluded.execution_id,
         runner_name=excluded.runner_name, finished_at=excluded.finished_at
  WHERE (e.scope_id, e.env, e.job_id, e.runner_id, e.kind, e.execution_id, e.runner_name, e.finished_at)
        IS DISTINCT FROM (excluded.scope_id, excluded.env, excluded.job_id, excluded.runner_id, excluded.kind,
                          excluded.execution_id, excluded.runner_name, excluded.finished_at)
  RETURNING (xmax = 0) AS inserted
), pr_new AS (
  INSERT INTO cronhub.incident_pair_state (job_id, runner_id, last_success_at) SELECT w.job_id, w.runner_id, w.at FROM wins w
  WHERE NOT EXISTS (SELECT FROM cronhub.incident_pair_state x WHERE x.job_id=w.job_id AND x.runner_id=w.runner_id)
  ON CONFLICT (job_id, runner_id) DO NOTHING RETURNING 1
), pr_fix AS (
  UPDATE cronhub.incident_pair_state p SET last_success_at=w.at FROM wins w, pc
  WHERE p.job_id=w.job_id AND p.runner_id=w.runner_id AND pc.job_id=p.job_id AND pc.runner_id=p.runner_id
    AND pc.last_success_at=p.last_success_at AND p.last_success_at <> w.at
  RETURNING 1
), pr_gone AS (
  DELETE FROM cronhub.incident_pair_state p USING pc
  WHERE pc.job_id=p.job_id AND pc.runner_id=p.runner_id AND pc.last_success_at=p.last_success_at
    AND NOT EXISTS (SELECT FROM wins w WHERE w.job_id=p.job_id AND w.runner_id=p.runner_id)
  RETURNING p.last_success_at
)
SELECT (SELECT count(*) FROM ev_up WHERE inserted), (SELECT count(*) FROM ev_up WHERE NOT inserted),
       (SELECT count(*) FROM ev_gone WHERE finished_at > $1), (SELECT count(*) FROM pr_new), (SELECT count(*) FROM pr_fix),
       (SELECT count(*) FROM pr_gone WHERE last_success_at > $1)`

// incidentPruneEventsSQL and incidentPruneStateSQL drop the state the derivation can no longer use (older than the
// horizon, $1) on a pass that does not reconcile. Two statements, events first: every writer of the state takes row locks
// in the order events, then pair rows, so none of them can deadlock with another.
const incidentPruneEventsSQL = `DELETE FROM cronhub.incident_events WHERE finished_at <= $1`
const incidentPrunePairsSQL = `DELETE FROM cronhub.incident_pair_state WHERE last_success_at <= $1`

// incidentVanishedSQL finds the event incidents that this pass ($1 is its instant, $2 the lookback start) auto-resolved
// although nothing explains it: the newest event is still inside the window and the success that would end it is missing.
// The newest event is the attempt in the incident's detail; it is ended only by a success of its own (job, runner) at or
// after it (a success of another runner of the job does not end it), or by the window passing. If the state has no such
// success the state is missing something the attempts have (a replica of an older build finished it, see
// reconcileIncidents). An attempt that cannot be found counts as unexplained, which only costs a rebuild.
const incidentVanishedSQL = `SELECT count(*) FROM cronhub.incidents n
WHERE n.status='resolved' AND n.resolution='auto' AND n.resolved_at=$1 AND n.kind IN ('attempt_failed','tick_missed')
  AND n.last_event_at > $2
  AND NOT EXISTS (
    SELECT FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
    JOIN cronhub.incident_pair_state p ON p.job_id=t.job_id AND p.runner_id=t.runner_id
    WHERE a.id=(n.detail->>'attempt_id')::uuid AND p.last_success_at >= n.last_event_at)`

// incidentRebuildStmt is the statement the reconciliation runs; a variable only so a test can make it fail.
var incidentRebuildStmt = incidentRebuildSQL

// incidentRebuildBackoff is how long a failed reconciliation is not retried.
const incidentRebuildBackoff = 5 * time.Minute

// incidentStats counts what one pass changed. Reconciled is set on a pass that rebuilt the state tables from the
// attempts; Repaired is the number of state rows that reconciliation had to insert, fix or remove inside the window
// (0 when the result path kept the state exactly, which is the normal case). RebuildErr is set when a reconciliation was
// due or needed and failed: the pass then derived from the state it had.
type incidentStats struct {
	Opened, Refreshed, Resolved int64
	Reconciled                  bool
	Repaired                    int64
	RebuildErr                  error
}

// incidentYoungWindow is how long after its start a process rebuilds the state on every pass. It covers the overlap of a
// rolling upgrade or a restart next to a replica of an older build (minutes); what a longer window would add is already
// bounded by the guard against vanished events and by the hourly reconciliation. Each rebuilding pass costs about
// 1.4-2.0 s at 500 000 attempts per day, above the I3 limit of 1 s, so the window is kept short.
const incidentYoungWindow = 15 * time.Minute

// incidentRebuildPolicy makes a process distrust the state tables for its first incidentYoungWindow: a replica of an
// older build may still be finishing attempts without mirroring them (rolling upgrade), and after a rollback and a new
// upgrade the stored reconciled_at can be minutes old while the state lacks what the older build finished. So every pass
// of the first minutes of a process rebuilds first (a failed rebuild is not retried for incidentRebuildBackoff). The zero
// value is ready; a nil policy never forces.
type incidentRebuildPolicy struct {
	mu      sync.Mutex
	started time.Time
	retryAt time.Time
}

// start records the start of the process (Plugin.Init); force starts the window itself if nobody did.
func (r *incidentRebuildPolicy) start(now time.Time) {
	r.mu.Lock()
	if r.started.IsZero() {
		r.started = now
	}
	r.mu.Unlock()
}

func (r *incidentRebuildPolicy) force(now time.Time) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started.IsZero() {
		r.started = now
	}
	return now.Sub(r.started) < incidentYoungWindow && !now.Before(r.retryAt)
}

func (r *incidentRebuildPolicy) failed(now time.Time) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.retryAt = now.Add(incidentRebuildBackoff)
	r.mu.Unlock()
}

// rebuildState runs the reconciliation in a savepoint: a failure (a statement timeout, a lock timeout) undoes only the
// rebuild, never the pass. It returns the number of rows repaired inside the window.
func rebuildState(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return 0, err
	}
	var c [6]int64
	if err = sp.QueryRow(ctx, incidentRebuildStmt, now.Add(-incidentStateHorizon)).Scan(&c[0], &c[1], &c[2], &c[3], &c[4], &c[5]); err == nil {
		_, err = sp.Exec(ctx, `UPDATE cronhub.incident_pass_lock SET reconciled_at=$1`, now)
	}
	if err != nil {
		_ = sp.Rollback(ctx)
		return 0, err
	}
	if err = sp.Commit(ctx); err != nil {
		return 0, err
	}
	var n int64
	for _, v := range c {
		n += v
	}
	return n, nil
}

// reconcileIncidents applies the current conditions to the incidents table. A second replica running the same pass at
// the same time skips it (a row lock held to the end of the transaction; the plugin role cannot use advisory locks).
//
// The derivation trusts the state tables, which only this build's result path writes, so the pass rebuilds them first
// when (a) they were never rebuilt, or the last time was incidentReconcileEvery ago or in the future (a clock step), or
// (b) the policy says this process is young (see incidentRebuildPolicy). And when a pass that did not rebuild resolves
// an event incident for no visible reason (incidentVanishedSQL), it undoes its derivation, rebuilds, and derives again:
// an event that vanished without a success means the state is missing it, never that the failure is over. A rebuild that
// fails is logged by the caller, backed off, and the pass derives from the state it has.
func reconcileIncidents(ctx context.Context, tx pgx.Tx, now time.Time, policy *incidentRebuildPolicy) (incidentStats, error) {
	var locked int16
	var last *time.Time
	err := tx.QueryRow(ctx, `SELECT id, reconciled_at FROM cronhub.incident_pass_lock FOR UPDATE SKIP LOCKED`).Scan(&locked, &last)
	if errors.Is(err, pgx.ErrNoRows) {
		return incidentStats{}, nil
	}
	if err != nil {
		return incidentStats{}, err
	}
	var s incidentStats
	horizon := now.Add(-incidentStateHorizon)
	rebuild := func() error {
		n, err := rebuildState(ctx, tx, now)
		if err != nil {
			s.RebuildErr = err
			policy.failed(now)
			// Back off in the database too, so a restart does not retry at once: due again in incidentRebuildBackoff.
			_, uerr := tx.Exec(ctx, `UPDATE cronhub.incident_pass_lock SET reconciled_at=$1`, now.Add(incidentRebuildBackoff-incidentReconcileEvery))
			return uerr
		}
		s.Reconciled = true
		if last != nil { // the first reconciliation builds the state; only a later one finds drift
			s.Repaired += n
		}
		return nil
	}
	due := last == nil || now.Sub(*last) >= incidentReconcileEvery || now.Before(*last)
	forced := policy.force(now)
	if due || forced {
		if err = rebuild(); err != nil {
			return s, err
		}
	}
	if !s.Reconciled {
		if _, err = tx.Exec(ctx, incidentPruneEventsSQL, horizon); err != nil {
			return s, err
		}
		if _, err = tx.Exec(ctx, incidentPrunePairsSQL, horizon); err != nil {
			return s, err
		}
	}
	derive := func(q interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	}) error {
		return q.QueryRow(ctx, incidentReconcileSQL, now, now.Add(-incidentLookback), now.Add(-runnerOfflineAfter),
			now.Add(-pauseAckGrace), now.Add(-manualResolveHold)).Scan(&s.Opened, &s.Refreshed, &s.Resolved)
	}
	if s.Reconciled || s.RebuildErr != nil {
		return s, derive(tx)
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return s, err
	}
	if err = derive(sp); err != nil {
		_ = sp.Rollback(ctx)
		return s, err
	}
	var vanished int64
	if err = sp.QueryRow(ctx, incidentVanishedSQL, now, now.Add(-incidentLookback)).Scan(&vanished); err != nil {
		_ = sp.Rollback(ctx)
		return s, err
	}
	if vanished == 0 {
		return s, sp.Commit(ctx)
	}
	if err = sp.Rollback(ctx); err != nil {
		return s, err
	}
	if err = rebuild(); err != nil {
		return s, err
	}
	return s, derive(tx)
}

// reconcileIncidentsFull is the derivation of CH12 over the whole attempt window, the oracle of the equivalence test.
// It reads no state table and changes none.
func reconcileIncidentsFull(ctx context.Context, tx pgx.Tx, now time.Time) (incidentStats, error) {
	var s incidentStats
	err := tx.QueryRow(ctx, incidentFullReconcileSQL, now, now.Add(-incidentLookback), now.Add(-runnerOfflineAfter),
		now.Add(-pauseAckGrace), now.Add(-manualResolveHold)).Scan(&s.Opened, &s.Refreshed, &s.Resolved)
	return s, err
}

func (p *Plugin) now() time.Time {
	if p.deps.Clock != nil {
		return p.deps.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

// passTime is the instant of one pass: the injected clock in tests, the database clock otherwise, so the hold cutoff of
// the derivation and the resolved_at of a human resolution (clock_timestamp() in humanChange) share one source.
func (p *Plugin) passTime(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	if p.deps.Clock != nil {
		return p.deps.Clock.Now().UTC(), nil
	}
	var now time.Time
	err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now)
	return now.UTC(), err
}

// incidentJob is the "cronhub.incidents" handler: derive, then announce. A failed announcement is retried on the next
// pass and never rolls back the derived state.
func (p *Plugin) incidentJob(ctx context.Context, _ module.Job) error {
	if p.deps.Tx == nil {
		return errUnavailable
	}
	var now time.Time
	var stats incidentStats
	if err := p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		if now, err = p.passTime(ctx, tx); err != nil {
			return err
		}
		s, err := reconcileIncidents(ctx, tx, now, &p.incidentRebuild)
		stats = s
		return err
	}); err != nil {
		return err
	}
	if stats.RebuildErr != nil && p.deps.Log != nil {
		p.deps.Log.Warn("cronhub: incident state reconciliation failed, deriving from the state it has", "reason", "reconcile_failed", "err", stats.RebuildErr.Error())
	}
	if stats.Repaired > 0 && p.deps.Log != nil {
		p.deps.Log.Warn("cronhub: incident state was out of step with the attempts and has been repaired", "reason", "state_drift", "count", stats.Repaired)
	}
	return p.announceIncidents(ctx, now)
}

// --- notifications ---

var errNotifyUnavailable = errors.New("cronhub: notifications are not available")

func (p *Plugin) canNotify() bool {
	return p.deps.Notify != nil && p.deps.Authz != nil && p.deps.Capabilities.Has("notify") &&
		p.deps.Directory.Available() && p.deps.Capabilities.Has(module.CapGroupMembers)
}

// sendBudget is what one pass may still send. stopped is set when the core refused a send for the rate limit: nothing
// more is attempted in this pass.
type sendBudget struct {
	left    int
	stopped bool
}

// announceableSQL selects the incidents that still have to be announced (alias n, notified_at IS NULL is added by the
// caller). An open incident is announced. A critical one is also announced after a user acknowledged or manually
// resolved it before its turn: an operator action must never suppress a critical notification (the people who were not
// looking at the page still have to hear of it). root_new_digest is announced in every state, including an automatic
// resolution, because a new root code path is announced even when its 24 h window already ended. Warnings and the other critical
// kinds with an auto resolution are not announced after the fact. An auto resolution is any end that was not a user
// action on the incident: the condition cleared by itself, or an operator fixed the cause (a manual run that succeeds,
// a reconcile), so a fast fix before the round can still pass without a message for those kinds (residual, accepted).
const announceableSQL = `(n.status='open' OR (n.severity='critical' AND (n.kind='root_new_digest' OR n.status='acknowledged' OR n.resolution='manual')))`

// coalesces reports whether (scope, kind) notifications are rate-limited to one round per incidentNotifyInterval.
// root_new_digest is exempt: every new digest is announced in the next pass; digests opened in the same pass still
// share one message, and a round in progress finishes before the next one starts.
func coalesces(kind string) bool { return kind != rootNewDigestKind }

// announceIncidents sends one notification per (scope, kind) for the incidents opened since the last one, at most one
// round per incidentNotifyInterval: 1 000 runners going offline are one message with a count, not 1 000. Warnings
// that were acknowledged or resolved before their turn are not announced (announceableSQL has the critical ones). Without
// the notify capability, the directory or the group-member read the incidents stay in-app only (list, Home) and nothing is sent.
//
// A round (the frozen count and labels, delivered to each eligible recipient once) may take several passes when there
// are more recipients than incidentSendsPerPass: the state table remembers the last recipient handled, so a split
// round never sends twice to the same person. Groups still cooling down are not selected, so they cannot starve the
// groups behind them.
func (p *Plugin) announceIncidents(ctx context.Context, now time.Time) error {
	if !p.canNotify() {
		return nil
	}
	rows, err := p.deps.DB.Query(ctx, `SELECT scope_id, kind FROM (
  SELECT s.scope_id, s.kind, 0 AS pri, s.last_sent_at AS ord FROM cronhub.incident_notify_state s WHERE s.pending_count > 0
  UNION ALL
  SELECT n.scope_id, n.kind, 1, min(n.first_seen_at) FROM cronhub.incidents n
  LEFT JOIN cronhub.incident_notify_state s ON s.scope_id=n.scope_id AND s.kind=n.kind
  WHERE n.notified_at IS NULL AND `+announceableSQL+` AND (s.scope_id IS NULL OR (s.pending_count=0 AND (n.kind='root_new_digest' OR s.last_sent_at <= $1)))
  GROUP BY n.scope_id, n.kind) q ORDER BY pri, ord, scope_id, kind LIMIT 200`, now.Add(-incidentNotifyInterval))
	if err != nil {
		return err
	}
	type group struct {
		scope uuid.UUID
		kind  string
	}
	var groups []group
	for rows.Next() {
		var g group
		if err := rows.Scan(&g.scope, &g.kind); err != nil {
			rows.Close()
			return err
		}
		groups = append(groups, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	budget := &sendBudget{left: incidentSendsPerPass}
	var first error
	for _, g := range groups {
		if budget.left <= 0 || budget.stopped {
			break
		}
		if err := p.announceGroup(ctx, g.scope, g.kind, now, budget); err != nil && first == nil {
			first = fmt.Errorf("announce %s: %w", g.kind, err)
			if p.deps.Log != nil {
				p.deps.Log.Warn("cronhub: incident notification failed", "scope", g.scope.String(), "kind", g.kind, "err", err.Error())
			}
		}
	}
	return first
}

// notifyRound is the state row of one (scope, kind).
type notifyRound struct {
	lastSent    time.Time
	count       int
	severity    string
	labels      []string
	deliveredTo *uuid.UUID
	progress    int64
}

func readNotifyRound(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, scope uuid.UUID, kind string, lock bool) (notifyRound, error) {
	r := notifyRound{lastSent: time.Unix(0, 0).UTC()}
	sql := `SELECT last_sent_at, pending_count, coalesce(pending_severity,''), pending_labels, delivered_through, progress
 FROM cronhub.incident_notify_state WHERE scope_id=$1 AND kind=$2`
	if lock {
		sql += ` FOR UPDATE SKIP LOCKED`
	}
	err := q.QueryRow(ctx, sql, scope, kind).Scan(&r.lastSent, &r.count, &r.severity, &r.labels, &r.deliveredTo, &r.progress)
	if errors.Is(err, pgx.ErrNoRows) && !lock {
		return r, nil
	}
	return r, err
}

// announceGroup advances the round of one (scope, kind): claim the unannounced incidents if no round is running and the
// interval allows, then deliver to the next recipients. The two database steps are short; the permission checks of the
// recipients run between them, holding no lock. Locks are taken in one fixed order (the state row, then incidents by id
// with SKIP LOCKED), and nothing waits on a row the derivation pass holds, so the two jobs cannot deadlock.
func (p *Plugin) announceGroup(ctx context.Context, scope uuid.UUID, kind string, now time.Time, budget *sendBudget) error {
	round, err := readNotifyRound(ctx, p.deps.DB, scope, kind, false)
	if err != nil {
		return err
	}
	if round.count == 0 {
		if coalesces(kind) && now.Sub(round.lastSent) < incidentNotifyInterval {
			return nil // coalesced into the next message
		}
		if err := p.claimIncidents(ctx, scope, kind, now); err != nil {
			return err
		}
		if round, err = readNotifyRound(ctx, p.deps.DB, scope, kind, false); err != nil {
			return err
		}
		if round.count == 0 {
			return nil
		}
	}
	batch, err := p.nextRecipients(ctx, scope, round.deliveredTo, budget.left)
	if err != nil {
		return err
	}
	return p.deliverBatch(ctx, scope, kind, now, round, batch, budget)
}

// claimIncidents freezes the incidents opened and not yet announced into a round and marks them announced. The state row
// is locked first (SKIP LOCKED: another replica doing the same wins and this one skips); incidents are locked by id with
// SKIP LOCKED, so a row the derivation is writing is announced in the next round.
func (p *Plugin) claimIncidents(ctx context.Context, scope uuid.UUID, kind string, now time.Time) error {
	return p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO cronhub.incident_notify_state(scope_id,kind,last_sent_at) VALUES($1,$2,'epoch') ON CONFLICT DO NOTHING`, scope, kind); err != nil {
			return err
		}
		r, err := readNotifyRound(ctx, tx, scope, kind, true)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if r.count > 0 || (coalesces(kind) && now.Sub(r.lastSent) < incidentNotifyInterval) {
			return nil
		}
		var count int
		var critical bool
		var labels []string
		if err := tx.QueryRow(ctx, `WITH c AS (
  SELECT n.id, n.subject_label, n.severity, n.first_seen_at FROM cronhub.incidents n
  WHERE n.scope_id=$1 AND n.kind=$2 AND n.notified_at IS NULL AND `+announceableSQL+` ORDER BY n.id FOR UPDATE SKIP LOCKED
), u AS (UPDATE cronhub.incidents n SET notified_at=$3 FROM c WHERE n.id=c.id RETURNING n.id)
SELECT count(*), coalesce(bool_or(c.severity='critical'), false),
       coalesce((array_agg(c.subject_label ORDER BY c.first_seen_at, c.id))[1:3], '{}')
FROM c JOIN u ON u.id=c.id`, scope, kind, now).Scan(&count, &critical, &labels); err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		severity := "warning"
		if critical {
			severity = "critical"
		}
		_, err = tx.Exec(ctx, `UPDATE cronhub.incident_notify_state SET pending_count=$3, pending_severity=$4, pending_labels=$5,
 delivered_through=NULL, progress=progress+1 WHERE scope_id=$1 AND kind=$2`, scope, kind, count, severity, labels)
		return err
	})
}

// recipientBatch is the next recipients of a round: eligible users in id order, the last user examined (eligible or
// not) and whether the member list ends there.
type recipientBatch struct {
	users []uuid.UUID
	last  *uuid.UUID
	done  bool
}

// nextRecipients lists the members of the workspace group after the last one handled, in id order, and keeps (at most
// limit of) those who hold cronhub:read on that workspace right now. The permission is asked for each recipient at send
// time, so a member whose role was revoked gets nothing. No transaction is open here.
func (p *Plugin) nextRecipients(ctx context.Context, scope uuid.UUID, after *uuid.UUID, limit int) (recipientBatch, error) {
	ref := module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: scope}
	var members []uuid.UUID
	seen := map[uuid.UUID]bool{}
	var cursor module.Cursor
	for len(members) < maxIncidentRecipients {
		page, err := p.deps.Directory.Memberships.MembersPage(ctx, scope, module.PageRequest{After: cursor, Limit: module.DirectoryMaxMembershipLimit})
		if err != nil {
			return recipientBatch{}, err
		}
		for _, m := range page.Items {
			if !seen[m.UserID] && len(members) < maxIncidentRecipients {
				seen[m.UserID] = true
				members = append(members, m.UserID)
			}
		}
		if !page.HasMore() {
			break
		}
		cursor = page.Next
	}
	sort.Slice(members, func(i, j int) bool { return bytes.Compare(members[i][:], members[j][:]) < 0 })
	var b recipientBatch
	i := 0
	for ; i < len(members) && len(b.users) < limit; i++ {
		u := members[i]
		if after != nil && bytes.Compare(u[:], after[:]) <= 0 {
			continue
		}
		as := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: u})
		err := p.deps.Authz.Check(as, cronhubReadPermission, &ref)
		last := u
		b.last = &last
		if errors.Is(err, module.ErrPermissionDenied) {
			continue
		}
		if err != nil {
			return recipientBatch{}, err
		}
		b.users = append(b.users, u)
	}
	b.done = true
	for ; i < len(members); i++ {
		if after == nil || bytes.Compare(members[i][:], after[:]) > 0 {
			b.done = false
			break
		}
	}
	return b, nil
}

func pgErrCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// deliverBatch sends the round's message to the batch in one transaction and records the progress in it. Each Send runs
// in a savepoint: the core refuses an inactive or deleted recipient with 22023 (that recipient is skipped for good) and
// the plugin's per-minute limit with 54000 (the round stops here, what was sent is committed, the next pass continues
// after the last recipient handled). Any other error rolls the transaction back and the next pass retries it.
func (p *Plugin) deliverBatch(ctx context.Context, scope uuid.UUID, kind string, now time.Time, round notifyRound, batch recipientBatch, budget *sendBudget) error {
	title, body, link := incidentMessage(scope, kind, round.count, round.labels)
	data := map[string]any{"scope_id": scope.String(), "kind": kind, "severity": round.severity, "count": round.count}
	rateLimited := false
	skipped := 0
	err := p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		rateLimited, skipped = false, 0
		cur, err := readNotifyRound(ctx, tx, scope, kind, true)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cur.progress != round.progress) {
			return nil // another replica is delivering this round
		}
		if err != nil {
			return err
		}
		through, sent := round.deliveredTo, 0
		for _, u := range batch.users {
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			err = p.deps.Notify.Send(ctx, sp, module.Notification{
				UserID: u, Type: incidentNotificationType, Title: title, Body: body, Link: link, Data: data,
			})
			if err != nil {
				_ = sp.Rollback(ctx)
				switch pgErrCode(err) {
				case "22023": // not an active user any more: nothing to send, never retried
					through = &u
					skipped++
					continue
				case "54000": // plugin notification rate limit
					rateLimited = true
				default:
					return err
				}
				break
			}
			if err := sp.Commit(ctx); err != nil {
				return err
			}
			uu := u
			through = &uu
			sent++
		}
		if !rateLimited {
			through = batch.last
			if through == nil {
				through = round.deliveredTo
			}
		}
		budget.left -= sent
		if !rateLimited && batch.done {
			_, err = tx.Exec(ctx, `UPDATE cronhub.incident_notify_state SET pending_count=0, pending_severity=NULL, pending_labels='{}',
 delivered_through=NULL, progress=progress+1, last_sent_at=CASE WHEN $3 THEN $4 ELSE last_sent_at END WHERE scope_id=$1 AND kind=$2`,
				scope, kind, sent > 0, now)
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE cronhub.incident_notify_state SET delivered_through=$3, progress=progress+1,
 last_sent_at=CASE WHEN $4 THEN $5 ELSE last_sent_at END WHERE scope_id=$1 AND kind=$2`, scope, kind, through, sent > 0, now)
		return err
	})
	if err != nil {
		return err
	}
	if skipped > 0 && p.deps.Log != nil {
		p.deps.Log.Info("cronhub: incident recipients skipped (not active users)", "scope", scope.String(), "kind", kind, "count", skipped)
	}
	if rateLimited {
		budget.stopped = true
		if p.deps.Log != nil {
			p.deps.Log.Info("cronhub: incident notifications continue next pass (plugin notification rate limit)", "scope", scope.String(), "kind", kind)
		}
	}
	return nil
}

// incidentMessage is the notification of a round: the kind, a count and up to three subject names.
func incidentMessage(scope uuid.UUID, kind string, count int, labels []string) (module.I18n, module.I18n, string) {
	names := incidentKindLabels[kind]
	title := module.I18n{
		"vi": fmt.Sprintf("CronHub: %d sự cố mới - %s", count, names[0]),
		"en": fmt.Sprintf("CronHub: %d new incidents - %s", count, names[1]),
	}
	list := strings.Join(labels, ", ")
	more := ""
	if count > len(labels) {
		more = fmt.Sprintf(" +%d", count-len(labels))
	}
	body := module.I18n{"vi": "Gồm: " + list + more, "en": "Including: " + list + more}
	link := "/cronhub/incidents?scope=" + scopeQueryValue(scope) + "&kind=" + kind
	if kind != rootNewDigestKind { // a root_new_digest is announced in any state, so its list is not narrowed to open
		link += "&status=open"
	}
	return title, body, link
}

// scopeQueryValue is the shell's scope reference for a workspace, percent-encoded for a link.
func scopeQueryValue(id uuid.UUID) string {
	return "cronhub.cronhub_group%3A" + id.String()
}

// --- human lifecycle ---

// transitionIncident acknowledges or resolves one incident under If-Match. The incident row is locked, so the version
// check and the update are one step; a stale version is 412, another state 409, a record of another scope 404.
func transitionIncident(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	var status string
	var version governance.Version
	if err := tx.QueryRow(ctx, `SELECT status, version FROM cronhub.incidents WHERE scope_id=$1 AND id=$2 FOR UPDATE`, c.scope, c.id).Scan(&status, &version); err != nil {
		return changed{}, err
	}
	if version != c.version {
		return changed{}, governance.ErrStaleVersion
	}
	switch c.op {
	case "acknowledge_incident":
		if status != incidentOpen {
			return changed{}, governance.ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE cronhub.incidents SET status='acknowledged', acknowledged_at=$2, acknowledged_by=$3, version=version+1 WHERE id=$1`, c.id, c.now, c.actor); err != nil {
			return changed{}, err
		}
	case "resolve_incident":
		if status == incidentResolved {
			return changed{}, governance.ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE cronhub.incidents SET status='resolved', resolved_at=$2, resolved_by=$3, resolution='manual', version=version+1 WHERE id=$1`, c.id, c.now, c.actor); err != nil {
			return changed{}, err
		}
	default:
		return changed{}, errInput
	}
	return changed{ID: c.id, Version: c.version + 1}, nil
}

// incidentPayload is the incident as every read serves it (list, detail, overview). It carries no log, command or
// secret: only what the operator needs to find the subject and see the lifecycle.
const incidentPayload = `(SELECT to_jsonb(x) FROM (SELECT n.id,n.scope_id,n.env,n.kind,n.severity,n.status,n.subject_type,n.job_id,n.runner_id,
 n.subject_label,n.first_seen_at,n.last_seen_at,n.occurrences,n.version,n.acknowledged_at,n.resolved_at,n.resolution,n.detail) x)`

const incidentDetailSQL = `SELECT ` + incidentPayload + ` AS payload, n.version FROM cronhub.incidents n WHERE n.scope_id=$1 AND n.id=$2`
