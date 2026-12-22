package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

const selectJobs = `SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id,
 j.pause_requested_at AS paused_at,r.id AS latest_revision_id,
 CASE WHEN pub.revision_id IS NOT NULL THEN 'published' WHEN a.decision='approve' THEN 'approved'
 WHEN a.decision='reject' THEN 'rejected' ELSE 'submitted' END AS latest_state,
 r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,r.mode,r.target_ids,r.schedule,r.timezone
 FROM cronhub.jobs j
 JOIN LATERAL (SELECT * FROM cronhub.job_revisions r WHERE r.job_id=j.id ORDER BY revision_number DESC LIMIT 1) r ON true
 LEFT JOIN cronhub.job_approvals a ON a.job_id=j.id AND a.revision_id=r.id
 LEFT JOIN cronhub.job_publications pub ON pub.job_id=j.id AND pub.revision_id=r.id
 WHERE j.scope_id=$1 ORDER BY j.created_at DESC,j.id LIMIT 500`
const selectCatalog = `SELECT r.id AS runner_id,ref.task_id,ref.task_version,ref.policy_id,ref.policy_version FROM cronhub.runners r
 JOIN cronhub.runner_bindings b ON b.runner_id=r.id CROSS JOIN LATERAL jsonb_to_recordset(b.catalog)
 AS ref(task_id text,task_version text,policy_id text,policy_version text)
 WHERE r.scope_id=$1 AND b.revoked_at IS NULL AND b.disabled_at IS NULL ORDER BY r.id,ref.task_id LIMIT 10000`
const selectRuns = `SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id,
 a.version,a.status,e.trigger_kind,e.created_at,a.started_at,a.finished_at
 FROM cronhub.job_executions e JOIN cronhub.jobs j ON j.id=e.job_id
 JOIN cronhub.execution_targets t ON t.execution_id=e.id JOIN cronhub.execution_attempts a ON a.target_id=t.id
 WHERE e.scope_id=$1 ORDER BY e.created_at DESC,a.id LIMIT 500`
const selectRunners = `SELECT r.id,r.scope_id,r.name,r.env,r.last_seen_at,b.version,b.revoked_at,b.disabled_at,
 (b.runner_id IS NOT NULL AND b.revoked_at IS NULL AND b.disabled_at IS NULL) AS enabled
 FROM cronhub.runners r LEFT JOIN cronhub.runner_bindings b ON b.runner_id=r.id
 WHERE scope_id=$1 ORDER BY name,r.id LIMIT 500`
const selectDashboard = `SELECT (SELECT count(*) FROM cronhub.runners WHERE scope_id=$1) AS runners,
 (SELECT count(*) FROM cronhub.jobs WHERE scope_id=$1) AS jobs,
 (SELECT max(c.checked_at) FROM cronhub.schedule_cursors c JOIN cronhub.jobs cj ON cj.id=c.job_id
  JOIN cronhub.job_revisions r ON r.id=cj.active_revision_id WHERE cj.scope_id=$1 AND r.mode='central') AS scheduler_checked_at,
 count(*) FILTER(WHERE a.status='queued') AS queued,count(*) FILTER(WHERE a.status='running') AS running,
 count(*) FILTER(WHERE a.status='failed') AS failed,count(*) FILTER(WHERE a.status='succeeded') AS succeeded
 FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE t.scope_id=$1`
const selectSettings = `SELECT coalesce(s.version,0) AS version,s.catalog_id,s.catalog_version,s.policy_id,s.policy_version
 FROM (SELECT $1::uuid AS scope_id) q LEFT JOIN cronhub.scope_settings s USING(scope_id)`

func exactScope(r *http.Request) (*module.ScopeRef, error) {
	vals := r.URL.Query()["scope_id"]
	if len(vals) == 0 {
		return nil, invalidParam("scope_id", apierr.FieldRequired, "scope_id is required")
	}
	if len(vals) != 1 {
		return nil, invalidParam("scope_id", apierr.FieldInvalidFormat, "scope_id must be given exactly once")
	}
	id, err := uuid.Parse(vals[0])
	if err != nil || id == uuid.Nil || id.String() != vals[0] {
		return nil, invalidParam("scope_id", apierr.FieldInvalidFormat, "scope_id must be a canonical lowercase UUID")
	}
	return &module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: id}, nil
}

// authorize runs Authz.Check and keeps the two failure classes apart: a denial stays 403, an
// infrastructure failure (or a missing Authz dependency) is a 503, never disguised as forbidden.
func (p *Plugin) authorize(ctx context.Context, perm string, scope *module.ScopeRef) error {
	if p.deps.Authz == nil {
		return errUnavailable
	}
	err := p.deps.Authz.Check(ctx, perm, scope)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, module.ErrPermissionDenied):
		return err // keeps *module.PermissionError, so the problem names required_permission
	default:
		return fmt.Errorf("%w: authz check: %v", errUnavailable, err)
	}
}

func (p *Plugin) controlReads(r module.Router) {
	r.GET("/cronhub/attempts/{id}/logs", p.readLogs, module.Require("cronhub:logs"), module.AnyScope("cronhub."+cronhubScopeKind), module.Summary("Read attempt logs"))
	r.GET("/cronhub/jobs/{id}/revisions", p.readJobRevisions(false), module.Require(cronhubReadPermission), module.AnyScope("cronhub."+cronhubScopeKind), module.Summary("List job revisions"))
	r.GET("/cronhub/jobs/{id}/revisions/{revision}", p.readJobRevisions(true), module.Require(cronhubReadPermission), module.AnyScope("cronhub."+cronhubScopeKind), module.Summary("Get job revision"))
	for _, route := range []struct {
		path, sql string
		list      bool
	}{
		{"catalog", selectCatalog, true}, {"jobs", selectJobs, true}, {"runs", selectRuns, true}, {"runners", selectRunners, true},
		{"dashboard", selectDashboard, false}, {"settings", selectSettings, false},
	} {
		query := "SELECT to_jsonb(item) FROM (" + route.sql + ") item"
		if route.list {
			query = "SELECT jsonb_build_object('items',coalesce(jsonb_agg(item),'[]'::jsonb)) FROM (" + route.sql + ") item"
		}
		r.GET("/cronhub/"+route.path, func(w http.ResponseWriter, r *http.Request) {
			scope, err := exactScope(r)
			if err != nil {
				controlError(w, r, err)
				return
			}
			if err := p.authorize(r.Context(), "cronhub:read", scope); err != nil {
				controlError(w, r, err)
				return
			}
			if p.deps.DB == nil {
				controlError(w, r, errUnavailable)
				return
			}
			var result json.RawMessage
			if err := p.deps.DB.QueryRow(r.Context(), query, scope.ID).Scan(&result); err != nil {
				controlError(w, r, err)
				return
			}
			writeJSON(w, 200, result)
		}, module.Require("cronhub:read"), module.AnyScope("cronhub."+cronhubScopeKind), module.Summary("Get CronHub "+route.path))
	}
}

func (p *Plugin) readLogs(w http.ResponseWriter, r *http.Request) {
	scope, err := exactScope(r)
	if err != nil {
		controlError(w, r, err)
		return
	}
	if err := p.authorize(r.Context(), "cronhub:logs", scope); err != nil {
		controlError(w, r, err)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		controlError(w, r, apierr.InvalidRequest("Invalid identifier in the path"))
		return
	}
	if p.deps.DB == nil {
		controlError(w, r, errUnavailable)
		return
	}
	var result json.RawMessage
	err = p.deps.DB.QueryRow(r.Context(), `SELECT jsonb_build_object('attempt_id',a.id,'output',coalesce(res.output,''),'truncated',coalesce(res.truncated,false),'exit_code',res.exit_code,
 'chunks',coalesce((SELECT jsonb_agg(jsonb_build_object('seq',seq,'output',output) ORDER BY seq) FROM cronhub.attempt_log_chunks l WHERE l.attempt_id=a.id),'[]'::jsonb))
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 LEFT JOIN LATERAL (SELECT output,truncated,exit_code FROM cronhub.attempt_results WHERE attempt_id=a.id ORDER BY (status='unknown') LIMIT 1) res ON true
 WHERE t.scope_id=$1 AND a.id=$2`, scope.ID, id).Scan(&result)
	if err != nil {
		controlError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, result)
}
