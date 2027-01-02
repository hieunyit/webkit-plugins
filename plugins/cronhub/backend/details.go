package backend

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/etag"
)

// Single-record reads (docs/plans/cronhub-ui.md: /cronhub/jobs/:jobId and /cronhub/executions/:executionId).
// The caller names the scope, which is authorized first; the row is looked up inside that scope only, so a
// record of another scope is 404 exactly like a missing one. The ETag is the standard strong "v<version>" and
// If-None-Match is answered with 304 (platform/etag).

// detailJob is the jobs list item plus the fields only the detail shows. pause_reason is the central
// request's reason; there is no per-machine pause acknowledgement table, so no pending-ack count is served.
func detailJobSQL() string {
	spec := listSpecFor("jobs")
	return `SELECT ` + spec.payload + ` || jsonb_build_object('created_at',j.created_at,'pause_reason',j.pause_reason) AS payload, j.version
 FROM ` + spec.from + ` WHERE j.scope_id=$1 AND j.id=$2`
}

// detailExecutionSQL returns one execution with its targets and each target's attempts. The ETag version is the
// sum of the attempt versions: every attempt version only grows and attempts are never removed, so it changes
// whenever any attempt does. It is a change token for caching, not an If-Match target: cancel takes the
// attempt's own version from attempts[].version.
//
// revision_number is the number of the revision the execution ran (job_revisions primary-key lookup), so a client
// shows "Revision N" without a second read.
//
// A script execution (B6) also carries the script it ran (version, digest, interpreter, account; metadata only, the
// source is on the script page with its own permission), the Manual values (arguments, null for a scheduled run)
// and the digest of the effective arguments. Both are null for a catalog execution.
const detailExecutionSQL = `SELECT jsonb_build_object('id',e.id,'scope_id',e.scope_id,'env',e.env,'job_id',e.job_id,'slug',j.slug,
 'revision_id',e.revision_id,'trigger_kind',e.trigger_kind,'scheduled_for_utc',e.scheduled_for_utc,'parent_id',e.parent_id,
 'revision_number',(SELECT r.revision_number FROM cronhub.job_revisions r WHERE r.id=e.revision_id),
 'task_kind',(SELECT r.task_kind FROM cronhub.job_revisions r WHERE r.id=e.revision_id),
 'script',(SELECT jsonb_build_object('script_id',s.id,'slug',s.slug,'name',s.name,'script_version_id',v.id,'version_number',v.version_number,
   'sha256',encode(r.script_digest,'hex'),'interpreter',v.interpreter,'run_as',r.run_as)
   FROM cronhub.job_revisions r JOIN cronhub.script_versions v ON v.id=r.script_version_id JOIN cronhub.scripts s ON s.id=v.script_id
   WHERE r.id=e.revision_id),
 'arguments',e.arguments,'effective_args_digest',encode(e.effective_args_digest,'hex'),
 'created_at',e.created_at,'targets',coalesce((SELECT jsonb_agg(jsonb_build_object('id',t.id,'runner_id',t.runner_id,
   'runner_name',t.runner_name,'revision_id',t.revision_id,'attempts',coalesce((SELECT jsonb_agg(jsonb_build_object('id',a.id,
     'attempt_no',a.attempt_no,'status',a.status,'version',a.version,'started_at',a.started_at,'finished_at',a.finished_at,
     'reason',(SELECT ar.reason FROM cronhub.attempt_results ar WHERE ar.attempt_id=a.id ORDER BY (ar.status='unknown') LIMIT 1))
     ORDER BY a.attempt_no) FROM cronhub.execution_attempts a WHERE a.target_id=t.id),'[]'::jsonb)) ORDER BY t.runner_name,t.id)
   FROM cronhub.execution_targets t WHERE t.execution_id=e.id),'[]'::jsonb)),
 coalesce((SELECT sum(a.version) FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE t.execution_id=e.id),0)::bigint
 FROM cronhub.job_executions e JOIN cronhub.jobs j ON j.id=e.job_id WHERE e.scope_id=$1 AND e.id=$2`

func listSpecFor(path string) listSpec {
	for _, spec := range listSpecs {
		if spec.path == path {
			return spec
		}
	}
	panic("cronhub: no list " + path)
}

func (p *Plugin) detailRoutes(r module.Router) {
	r.GET("/cronhub/jobs/{id}", p.detailHandler("job", detailJobSQL(), false), module.Require(cronhubReadPermission),
		module.AnyScope("cronhub."+cronhubScopeKind), module.Summary("Get CronHub job"))
	r.GET("/cronhub/incidents/{id}", p.detailHandler("incident", incidentDetailSQL, true), module.Require(cronhubReadPermission),
		module.AnyScope("cronhub."+cronhubScopeKind), module.Summary("Get CronHub incident"))
	r.GET("/cronhub/executions/{id}", p.detailHandler("execution", detailExecutionSQL, false), module.Require(cronhubReadPermission),
		module.AnyScope("cronhub."+cronhubScopeKind), module.Summary("Get CronHub execution"))
}

// detailHandler serves one record. With alwaysFresh the ETag is still "v<version>" (the If-Match value of the lifecycle
// writes) but If-None-Match is never answered with 304 and the response is no-store: an incident's last_seen_at and
// occurrences advance without moving its version, so a version-only validator would serve them stale.
func (p *Plugin) detailHandler(what, sql string, alwaysFresh bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scope, err := exactScope(r)
		if err == nil {
			err = p.authorize(r.Context(), cronhubReadPermission, scope)
		}
		var id uuid.UUID
		if err == nil {
			if id, err = uuid.Parse(r.PathValue("id")); err != nil || id == uuid.Nil || id.String() != r.PathValue("id") {
				err = apierr.InvalidRequest("Invalid " + what + " identifier")
			}
		}
		if err == nil && p.deps.DB == nil {
			err = errUnavailable
		}
		var body json.RawMessage
		var version int64
		if err == nil {
			err = p.deps.DB.QueryRow(r.Context(), sql, scope.ID, id).Scan(&body, &version)
		}
		if err != nil {
			controlError(w, r, err) // no row in the scope: pgx.ErrNoRows is 404
			return
		}
		if alwaysFresh {
			etag.Set(w, version)
			w.Header().Set("Cache-Control", "no-store")
		} else if etag.CheckIfNoneMatch(w, r, version) {
			return
		}
		writeJSON(w, http.StatusOK, body)
	}
}
