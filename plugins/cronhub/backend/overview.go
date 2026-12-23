package backend

import (
	"encoding/json"
	"net/http"

	"github.com/hieunyit/webkit/go/module"
)

// The Home overview (docs/plans/cronhub-ui.md, CH12): one read that answers "is this workspace healthy?" with
// counts and a handful of recent rows. Upcoming runs are not repeated here: the page reads GET /cronhub/calendar.
//
//	$1 scope, $2 now, $3 runner offline cutoff (the dataset's 90 seconds), $4 start of the recent-failure window
const overviewSQL = `SELECT jsonb_build_object(
 'generated_at', $2::timestamptz,
 'incidents', (SELECT jsonb_build_object(
    'open_critical', count(*) FILTER (WHERE status='open' AND severity='critical'),
    'open_warning', count(*) FILTER (WHERE status='open' AND severity='warning'),
    'acknowledged', count(*) FILTER (WHERE status='acknowledged'))
   FROM cronhub.incidents WHERE scope_id=$1 AND status<>'resolved'),
 'latest_incidents', coalesce((SELECT jsonb_agg(q.p ORDER BY q.seen DESC, q.id) FROM (
    SELECT ` + incidentPayload + ` AS p, n.last_seen_at AS seen, n.id FROM cronhub.incidents n
    WHERE n.scope_id=$1 AND n.status<>'resolved' ORDER BY (n.severity='critical') DESC, n.last_seen_at DESC, n.id LIMIT 5) q), '[]'::jsonb),
 'runners', (SELECT jsonb_build_object(
    'online', count(*) FILTER (WHERE enabled AND r.last_seen_at IS NOT NULL AND r.last_seen_at<=$2 AND r.last_seen_at>$3),
    'offline', count(*) FILTER (WHERE enabled AND r.last_seen_at IS NOT NULL AND r.last_seen_at<=$3),
    'unknown', count(*) FILTER (WHERE enabled AND (r.last_seen_at IS NULL OR r.last_seen_at>$2)),
    'disabled', count(*) FILTER (WHERE NOT enabled))
   FROM cronhub.runners r LEFT JOIN cronhub.runner_bindings b ON b.runner_id=r.id
   CROSS JOIN LATERAL (SELECT b.runner_id IS NOT NULL AND b.revoked_at IS NULL AND b.disabled_at IS NULL AS enabled) e(enabled)
   WHERE r.scope_id=$1),
 'recent_failures', coalesce((SELECT jsonb_agg(f.p ORDER BY f.at DESC, f.id) FROM (
    SELECT jsonb_build_object('execution_id',t.execution_id,'attempt_id',a.id,'job_id',t.job_id,'slug',j.slug,
      'runner_name',t.runner_name,'status',a.status,'finished_at',a.finished_at) AS p, a.finished_at AS at, a.id
    FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id JOIN cronhub.jobs j ON j.id=t.job_id
    WHERE t.scope_id=$1 AND a.finished_at>$4 AND a.finished_at<=$2 AND a.status IN ('failed','timed_out')
    ORDER BY a.finished_at DESC, a.id LIMIT 5) f), '[]'::jsonb))`

func (p *Plugin) overview(w http.ResponseWriter, r *http.Request) {
	scope, err := exactScope(r)
	if err == nil {
		err = p.authorize(r.Context(), cronhubReadPermission, scope)
	}
	if err == nil && p.deps.DB == nil {
		err = errUnavailable
	}
	if err != nil {
		controlError(w, r, err)
		return
	}
	now := p.now()
	var body json.RawMessage
	if err := p.deps.DB.QueryRow(r.Context(), overviewSQL, scope.ID, now, now.Add(-offlineAfter), now.Add(-incidentLookback)).Scan(&body); err != nil {
		controlError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, body)
}

func (p *Plugin) overviewRoute(r module.Router) {
	r.GET("/cronhub/overview", p.overview, module.Require(cronhubReadPermission),
		module.AnyScope("cronhub."+cronhubScopeKind), module.Summary("Get the CronHub Home overview"))
}
