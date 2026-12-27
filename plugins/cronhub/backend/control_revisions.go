package backend

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/query"
	"github.com/jackc/pgx/v5"
)

var jobRevisionColumns = `r.id,r.job_id,r.revision_number,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,
 r.mode,r.target_mode,r.target_ids,r.schedule,r.timezone,r.offline_ttl_seconds,r.max_run_seconds,r.memory_max,r.concurrency_policy,r.max_parallel,r.created_at,r.created_by,r.rollback_of_id,
 ` + revisionScriptColumns + `,
 sub.submitted_at,a.decided_at,pub.published_at,
 ` + approvalKindExpr("a") + ` AS approval_kind,(CASE WHEN a.decision='approve' THEN a.script_author_approved END) AS script_author_approved,j.active_revision_id IS NOT DISTINCT FROM r.id AS active,
 ` + revisionStateExpr + ` AS state,
 ` + rootTargetColumns

// rootTargetColumns say, for a catalog revision, which targets would run its entry as root (managed-scripts.md 4.3):
// root_target_ids are the targets whose last heartbeat advertised the entry with root true, root_unreported_target_ids
// the targets that may run it as root without saying so (rootUnreportedSQL), so the badge cannot be trusted for them.
// Both are null for a script revision, whose run_as says it. They read the bindings as they are now: advisory, like
// profile.root, because the runner holds runner.json.
const rootTargetColumns = `CASE WHEN r.task_kind='` + taskKindCatalog + `' THEN (SELECT coalesce(array_agg(b.runner_id ORDER BY b.runner_id),'{}')
   FROM cronhub.runner_bindings b WHERE b.runner_id=ANY(r.target_ids) AND ` + catalogRootSQL + `) END AS root_target_ids,
 CASE WHEN r.task_kind='` + taskKindCatalog + `' THEN (SELECT coalesce(array_agg(b.runner_id ORDER BY b.runner_id),'{}')
   FROM cronhub.runner_bindings b WHERE b.runner_id=ANY(r.target_ids) AND ` + rootUnreportedSQL + `) END AS root_unreported_target_ids`

// rootUnreportedSQL holds when the binding b has the profile member root, true or false, and no catalog_root/1. A runner
// sends the member only on a machine that opted in to managed scripts or root. Its value says whether root scripts are
// offered now, not whether root is opted in: it is false while the root working directory is refused, and root catalog
// entries stay advertised then, so an older runner can send an unmarked uid 0 entry with root false. Every current
// runner sends catalog_root/1 with its profile, with or without root entries, unless it stepped down for an older
// server. An older scripts-only machine is therefore listed too: nothing it sends tells it apart.
const rootUnreportedSQL = `b.profile ? 'root' AND NOT b.capabilities @> ARRAY['` + catalogRootCapability + `']`

const revisionStateExpr = `(CASE WHEN pub.revision_id IS NOT NULL THEN 'published' WHEN a.decision='approve' THEN 'approved'
      WHEN a.decision='reject' THEN 'rejected' WHEN sub.revision_id IS NOT NULL THEN 'submitted' ELSE 'draft' END)`

const jobRevisionJoins = `cronhub.job_revisions r
 LEFT JOIN cronhub.job_submissions sub ON sub.job_id=r.job_id AND sub.revision_id=r.id
 LEFT JOIN cronhub.job_approvals a ON a.job_id=r.job_id AND a.revision_id=r.id
 LEFT JOIN cronhub.job_publications pub ON pub.job_id=r.job_id AND pub.revision_id=r.id
 ` + revisionScriptJoins

// revisionScriptColumns are the script fields of a revision (B6): the kind, the pinned version with its script and
// digest, the account and the revision's argument values (parameters are not secrets: the secret guard refuses
// them, so cronhub:read sees them like the rest of the revision). Never the source: that is the script page's, with
// its own permission (D5). script is null for a catalog revision.
const revisionScriptColumns = `r.task_kind,r.script_version_id,encode(r.script_digest,'hex') AS script_digest,r.run_as,r.arguments,
 CASE WHEN r.script_version_id IS NOT NULL THEN jsonb_build_object('script_id',sv_s.id,'slug',sv_s.slug,'name',sv_s.name,
   'version_number',sv.version_number,'version_created_by',sv.created_by,'interpreter',sv.interpreter,'parameters',sv.parameters,
   'archived',sv_s.archived_at IS NOT NULL,'revoked',EXISTS(SELECT FROM cronhub.script_version_revocations rv WHERE rv.script_version_id=sv.id)) END AS script`

const revisionScriptJoins = `LEFT JOIN cronhub.script_versions sv ON sv.id=r.script_version_id LEFT JOIN cronhub.scripts sv_s ON sv_s.id=sv.script_id`

var selectJobRevision = `SELECT ` + jobRevisionColumns + ` FROM ` + jobRevisionJoins

var jobRevisionDetail = `SELECT to_jsonb(item) FROM cronhub.jobs j
 CROSS JOIN LATERAL (` + selectJobRevision + ` WHERE r.job_id=j.id AND r.id=$3) item
 WHERE j.scope_id=$1 AND j.id=$2`

// revisionListSpec pages one job's revision history newest first. revision_number is unique per job, so the
// revision id only closes the order. job_id is a schema filter fed from the path, so the signed page_token is
// bound to the scope and the job and is refused for any other.
var revisionListSpec = listSpec{
	path: "revisions", summary: "List job revisions",
	from:    jobRevisionJoins + ` JOIN cronhub.jobs j ON j.id=r.job_id`,
	payload: `(SELECT to_jsonb(x) FROM (SELECT ` + jobRevisionColumns + `) x)`,
	keys:    []string{"r.revision_number", "r.id"},
	filters: []listFilter{{name: "approval_kind", column: approvalKindExpr("a"), kind: query.KindString, enum: approvalKinds}},
	schema: query.Schema{
		Fields: map[string]query.FieldSpec{
			"scope_id":      {Column: "j.scope_id", Kind: query.KindUUID},
			"job_id":        {Column: "r.job_id", Kind: query.KindUUID},
			"approval_kind": {Column: approvalKindExpr("a"), Kind: query.KindString},
		},
		SortFields:  map[string]string{},
		DefaultSort: []query.SortTerm{{Field: "revision_number", Column: "r.revision_number", Desc: true}},
		IDColumn:    "r.id",
	},
	// A job outside the scope is 404 before any revision is read or counted; the path id then becomes the job_id filter.
	prepare: func(ctx context.Context, p *Plugin, scope *module.ScopeRef, r *http.Request) (*http.Request, error) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil || id == uuid.Nil {
			return nil, apierr.InvalidRequest("Invalid identifier in the path")
		}
		var found bool
		if err := p.deps.DB.QueryRow(ctx, `SELECT EXISTS(SELECT FROM cronhub.jobs WHERE scope_id=$1 AND id=$2)`, scope.ID, id).Scan(&found); err != nil {
			return nil, err
		}
		if !found {
			return nil, pgx.ErrNoRows
		}
		q := r.URL.Query()
		q.Set("job_id", id.String())
		clone := r.Clone(r.Context())
		u := *r.URL
		u.RawQuery = q.Encode()
		clone.URL = &u
		return clone, nil
	},
}

func (p *Plugin) readJobRevisions(detail bool) http.HandlerFunc {
	if !detail {
		return p.listHandler(revisionListSpec)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		scope, err := exactScope(r)
		if err != nil {
			controlError(w, r, err)
			return
		}
		ctx := r.Context()
		if err := p.authorize(ctx, cronhubReadPermission, scope); err != nil {
			controlError(w, r, err)
			return
		}
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil || id == uuid.Nil {
			controlError(w, r, apierr.InvalidRequest("Invalid identifier in the path"))
			return
		}
		if p.deps.DB == nil {
			controlError(w, r, errUnavailable)
			return
		}
		revision, err := uuid.Parse(r.PathValue("revision"))
		if err != nil || revision == uuid.Nil {
			controlError(w, r, apierr.InvalidRequest("Invalid identifier in the path"))
			return
		}
		args := []any{scope.ID, id, revision}
		var result json.RawMessage
		if err = p.deps.DB.QueryRow(ctx, jobRevisionDetail, args...).Scan(&result); err != nil {
			controlError(w, r, err)
			return
		}
		writeJSON(w, 200, result)
	}
}
