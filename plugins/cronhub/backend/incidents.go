package backend

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// Incidents (plan lines 82 and 97, CH12): operational conditions derived from the ledger and the machine state by a
// minutely job. The design is in docs/architecture/CH12-incidents.md. Everything here is a function of the database and
// of one injected instant, so tests run it with a fake clock.

const (
	incidentNotificationType = "cronhub.incident_opened"

	// incidentLookback bounds how far back finished attempts are inspected: a failure with no later success clears
	// itself after a day without a new event.
	incidentLookback = 24 * time.Hour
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
	// maxIncidentRecipients bounds one notification fan-out (members of the workspace group who may still read it).
	maxIncidentRecipients = 500
)

const (
	incidentOpen         = "open"
	incidentAcknowledged = "acknowledged"
	incidentResolved     = "resolved"
)

var (
	incidentKinds = []string{"attempt_failed", "attempt_unknown", "tick_missed", "runner_offline",
		"runner_reenroll_required", "local_offline_expired", "pause_unacknowledged"}
	incidentSeverities = []string{"critical", "warning"}
	incidentStatuses   = []string{incidentOpen, incidentAcknowledged, incidentResolved}
)

// incidentKindLabels are the vi/en names used in notifications.
var incidentKindLabels = map[string][2]string{
	"attempt_failed":           {"Lần chạy lỗi", "Failed runs"},
	"attempt_unknown":          {"Lần chạy chưa xác định", "Runs with unknown outcome"},
	"tick_missed":              {"Lỡ lịch", "Missed schedule ticks"},
	"runner_offline":           {"Runner mất kết nối", "Runners offline"},
	"runner_reenroll_required": {"Runner cần đăng ký lại", "Runners needing re-enrollment"},
	"local_offline_expired":    {"Lịch cục bộ hết hạn offline", "Local schedules past the offline limit"},
	"pause_unacknowledged":     {"Tạm dừng chưa được runner xác nhận", "Pauses not acknowledged by the runner"},
}

// incidentConditions turns the current database state into one row per (scope, kind, subject) and applies it to the
// incidents table in one statement: refresh what still holds, open what is new, resolve what no longer holds.
//
//	$1 now, $2 lookback start, $3 offline cutoff, $4 pause-ack cutoff, $5 manual-resolve hold start
//
// Event kinds (failed, missed) look at the latest finished attempt of each (job, runner): a later success clears the
// incident (an episode starts after the last success), and every failing attempt is counted once through last_event_at. State kinds have no events and keep the
// count of the first detection. A manually resolved condition does not reopen for manualResolveHold unless a newer
// failing attempt shows up.
const incidentReconcileSQL = `
WITH last AS (
  SELECT DISTINCT ON (t.job_id, t.runner_id) t.job_id, t.runner_id, a.status
  FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
  WHERE a.finished_at > $2 AND a.finished_at <= $1 AND a.status IN ('failed','timed_out','missed','succeeded')
  ORDER BY t.job_id, t.runner_id, a.finished_at DESC, a.id DESC
), ok AS (
  SELECT t.job_id, t.runner_id, max(a.finished_at) AS at
  FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
  WHERE a.finished_at > $2 AND a.finished_at <= $1 AND a.status='succeeded' GROUP BY t.job_id, t.runner_id
), raw AS (
  SELECT t.scope_id, t.env, CASE WHEN a.status='missed' THEN 'tick_missed' ELSE 'attempt_failed' END AS kind,
         'job' AS subject_type, t.job_id::text AS subject_key, t.job_id, NULL::uuid AS runner_id, j.slug AS label,
         a.finished_at AS event_at, t.execution_id, a.id AS attempt_id, t.runner_name
  FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
  JOIN cronhub.jobs j ON j.id=t.job_id JOIN last l ON l.job_id=t.job_id AND l.runner_id=t.runner_id
  LEFT JOIN ok ON ok.job_id=t.job_id AND ok.runner_id=t.runner_id
  WHERE a.finished_at > coalesce(ok.at, $2) AND a.finished_at <= $1 AND a.status IN ('failed','timed_out','missed')
    AND (a.status='missed') = (l.status='missed') AND l.status <> 'succeeded'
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
), grouped AS (
  SELECT r.scope_id, r.kind, r.subject_key, i.id AS existing_id,
         (array_agg(r.subject_type))[1] AS subject_type, (array_agg(r.env))[1] AS env,
         (array_agg(r.job_id))[1] AS job_id, (array_agg(r.runner_id))[1] AS runner_id,
         (array_agg(r.label))[1] AS label,
         count(*) FILTER (WHERE r.event_at IS NOT NULL AND (i.last_event_at IS NULL OR r.event_at > i.last_event_at)) AS new_events,
         min(r.event_at) AS first_event_at, max(r.event_at) AS last_event_at,
         jsonb_strip_nulls(jsonb_build_object(
           'execution_id', (array_agg(r.execution_id ORDER BY r.event_at DESC NULLS LAST))[1],
           'attempt_id', (array_agg(r.attempt_id ORDER BY r.event_at DESC NULLS LAST))[1],
           'runner_name', (array_agg(r.runner_name ORDER BY r.event_at DESC NULLS LAST))[1])) AS detail
  FROM raw r LEFT JOIN cronhub.incidents i ON i.scope_id=r.scope_id AND i.kind=r.kind AND i.subject_key=r.subject_key AND i.status <> 'resolved'
  GROUP BY r.scope_id, r.kind, r.subject_key, i.id, i.last_event_at
), conds AS (
  SELECT g.* FROM grouped g
  WHERE g.existing_id IS NOT NULL OR NOT EXISTS (
    SELECT FROM cronhub.incidents h WHERE h.scope_id=g.scope_id AND h.kind=g.kind AND h.subject_key=g.subject_key
      AND h.status='resolved' AND h.resolution='manual' AND h.resolved_at > $5
      AND (g.last_event_at IS NULL OR g.last_event_at <= h.resolved_at))
), resolved AS (
  UPDATE cronhub.incidents n SET status='resolved', resolved_at=$1, resolution='auto', version=version+1
  WHERE n.status <> 'resolved' AND NOT EXISTS (SELECT FROM conds c WHERE c.existing_id=n.id)
  RETURNING n.id
), refreshed AS (
  UPDATE cronhub.incidents n SET last_seen_at=$1, occurrences=n.occurrences+c.new_events,
         last_event_at=coalesce(c.last_event_at, n.last_event_at), subject_label=c.label, detail=c.detail
  FROM conds c WHERE n.id=c.existing_id
  RETURNING n.id
), opened AS (
  INSERT INTO cronhub.incidents (id, scope_id, env, kind, severity, subject_type, subject_key, job_id, runner_id, subject_label,
                                 status, first_seen_at, last_seen_at, last_event_at, occurrences, detail)
  SELECT gen_random_uuid(), c.scope_id, c.env, c.kind,
         CASE WHEN c.kind IN ('attempt_failed','attempt_unknown','local_offline_expired') THEN 'critical' ELSE 'warning' END,
         c.subject_type, c.subject_key, c.job_id, c.runner_id, c.label, 'open',
         least($1::timestamptz, coalesce(c.first_event_at, $1::timestamptz)), $1, c.last_event_at, greatest(c.new_events, 1), c.detail
  FROM conds c WHERE c.existing_id IS NULL
  ON CONFLICT (scope_id, kind, subject_key) WHERE status <> 'resolved' DO NOTHING
  RETURNING id
)
SELECT (SELECT count(*) FROM opened), (SELECT count(*) FROM refreshed), (SELECT count(*) FROM resolved)`

// incidentStats counts what one pass changed.
type incidentStats struct{ Opened, Refreshed, Resolved int64 }

// reconcileIncidents applies the current conditions to the incidents table. A second replica running the same pass at
// the same time skips it (a row lock held to the end of the transaction; the plugin role cannot use advisory locks).
func reconcileIncidents(ctx context.Context, tx pgx.Tx, now time.Time) (incidentStats, error) {
	var locked int16
	err := tx.QueryRow(ctx, `SELECT id FROM cronhub.incident_pass_lock FOR UPDATE SKIP LOCKED`).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return incidentStats{}, nil
	}
	if err != nil {
		return incidentStats{}, err
	}
	var s incidentStats
	err = tx.QueryRow(ctx, incidentReconcileSQL, now, now.Add(-incidentLookback), now.Add(-runnerOfflineAfter),
		now.Add(-pauseAckGrace), now.Add(-manualResolveHold)).Scan(&s.Opened, &s.Refreshed, &s.Resolved)
	return s, err
}

func (p *Plugin) now() time.Time {
	if p.deps.Clock != nil {
		return p.deps.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

// incidentJob is the "cronhub.incidents" handler: derive, then announce. A failed announcement is retried on the next
// pass and never rolls back the derived state.
func (p *Plugin) incidentJob(ctx context.Context, _ module.Job) error {
	if p.deps.Tx == nil {
		return errUnavailable
	}
	now := p.now()
	if err := p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		_, err := reconcileIncidents(ctx, tx, now)
		return err
	}); err != nil {
		return err
	}
	return p.announceIncidents(ctx, now)
}

// --- notifications ---

var errNotifyUnavailable = errors.New("cronhub: notifications are not available")

func (p *Plugin) canNotify() bool {
	return p.deps.Notify != nil && p.deps.Authz != nil && p.deps.Capabilities.Has("notify") &&
		p.deps.Directory.Available() && p.deps.Capabilities.Has(module.CapGroupMembers)
}

// announceIncidents sends one notification per (scope, kind) for the incidents opened since the last one, at most one
// per incidentNotifyInterval: 1 000 runners going offline are one message with a count, not 1 000. Incidents that
// were acknowledged or resolved before their turn are not announced. Without the notify capability, the directory or
// the group-member read the incidents stay in-app only (list, Home) and nothing is sent.
func (p *Plugin) announceIncidents(ctx context.Context, now time.Time) error {
	if !p.canNotify() {
		return nil
	}
	rows, err := p.deps.DB.Query(ctx, `SELECT scope_id, kind FROM cronhub.incidents WHERE notified_at IS NULL AND status='open'
 GROUP BY scope_id, kind ORDER BY min(first_seen_at), scope_id, kind LIMIT 200`)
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
	var first error
	for _, g := range groups {
		if err := p.announceGroup(ctx, g.scope, g.kind, now); err != nil && first == nil {
			first = fmt.Errorf("announce %s: %w", g.kind, err)
			if p.deps.Log != nil {
				p.deps.Log.Warn("cronhub: incident notification failed", "scope", g.scope.String(), "kind", g.kind, "err", err.Error())
			}
		}
	}
	return first
}

func (p *Plugin) announceGroup(ctx context.Context, scope uuid.UUID, kind string, now time.Time) error {
	return p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO cronhub.incident_notify_state(scope_id,kind,last_sent_at) VALUES($1,$2,'epoch') ON CONFLICT DO NOTHING`, scope, kind); err != nil {
			return err
		}
		var lastSent time.Time
		if err := tx.QueryRow(ctx, `SELECT last_sent_at FROM cronhub.incident_notify_state WHERE scope_id=$1 AND kind=$2 FOR UPDATE`, scope, kind).Scan(&lastSent); err != nil {
			return err
		}
		if now.Sub(lastSent) < incidentNotifyInterval {
			return nil // coalesced into the next message
		}
		rows, err := tx.Query(ctx, `SELECT id, subject_label, severity FROM cronhub.incidents
 WHERE scope_id=$1 AND kind=$2 AND status='open' AND notified_at IS NULL ORDER BY first_seen_at, id FOR UPDATE`, scope, kind)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		var labels []string
		severity := "warning"
		for rows.Next() {
			var id uuid.UUID
			var label, sev string
			if err := rows.Scan(&id, &label, &sev); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
			if len(labels) < 3 {
				labels = append(labels, label)
			}
			if sev == "critical" {
				severity = sev
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		sent, err := p.sendIncidentNotification(ctx, tx, scope, kind, severity, len(ids), labels)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE cronhub.incidents SET notified_at=$2 WHERE id = ANY($1)`, ids, now); err != nil {
			return err
		}
		if sent > 0 {
			_, err = tx.Exec(ctx, `UPDATE cronhub.incident_notify_state SET last_sent_at=$3 WHERE scope_id=$1 AND kind=$2`, scope, kind, now)
		}
		return err
	})
}

// sendIncidentNotification notifies every member of the workspace group who holds cronhub:read on that workspace right
// now. The permission is asked for each recipient at send time, so a member whose role was revoked gets nothing and
// the notification never names data the user could not open.
func (p *Plugin) sendIncidentNotification(ctx context.Context, tx pgx.Tx, scope uuid.UUID, kind, severity string, count int, labels []string) (int, error) {
	if !p.canNotify() {
		return 0, errNotifyUnavailable
	}
	ref := module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: scope}
	names := incidentKindLabels[kind]
	title := module.I18n{
		"vi": fmt.Sprintf("CronHub: %d sự cố mới - %s", count, names[0]),
		"en": fmt.Sprintf("CronHub: %d new incidents - %s", count, names[1]),
	}
	list := ""
	for i, l := range labels {
		if i > 0 {
			list += ", "
		}
		list += l
	}
	more := ""
	if count > len(labels) {
		more = fmt.Sprintf(" +%d", count-len(labels))
	}
	body := module.I18n{"vi": "Gồm: " + list + more, "en": "Including: " + list + more}
	link := "/cronhub/incidents?scope=" + scopeQueryValue(scope) + "&status=open&kind=" + kind
	sent := 0
	var after module.Cursor
	for sent < maxIncidentRecipients {
		page, err := p.deps.Directory.Memberships.MembersPage(ctx, scope, module.PageRequest{After: after, Limit: module.DirectoryMaxMembershipLimit})
		if err != nil {
			return sent, err
		}
		for _, m := range page.Items {
			as := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: m.UserID})
			err := p.deps.Authz.Check(as, cronhubReadPermission, &ref)
			if errors.Is(err, module.ErrPermissionDenied) {
				continue
			}
			if err != nil {
				return sent, err
			}
			if err := p.deps.Notify.Send(ctx, tx, module.Notification{
				UserID: m.UserID, Type: incidentNotificationType, Title: title, Body: body, Link: link,
				Data: map[string]any{"scope_id": scope.String(), "kind": kind, "severity": severity, "count": count},
			}); err != nil {
				return sent, err
			}
			if sent++; sent >= maxIncidentRecipients {
				break
			}
		}
		if !page.HasMore() {
			break
		}
		after = page.Next
	}
	return sent, nil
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
