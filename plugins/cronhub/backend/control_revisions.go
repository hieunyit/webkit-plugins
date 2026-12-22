package backend

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

const selectJobRevision = `SELECT r.id,r.job_id,r.revision_number,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,
 r.mode,r.target_mode,r.target_ids,r.schedule,r.timezone,r.created_at,r.created_by,r.rollback_of_id,
 sub.submitted_at,a.decided_at,pub.published_at,j.active_revision_id IS NOT DISTINCT FROM r.id AS active,
 CASE WHEN pub.revision_id IS NOT NULL THEN 'published' WHEN a.decision='approve' THEN 'approved'
      WHEN a.decision='reject' THEN 'rejected' WHEN sub.revision_id IS NOT NULL THEN 'submitted' ELSE 'draft' END AS state
 FROM cronhub.job_revisions r
 LEFT JOIN cronhub.job_submissions sub ON sub.job_id=r.job_id AND sub.revision_id=r.id
 LEFT JOIN cronhub.job_approvals a ON a.job_id=r.job_id AND a.revision_id=r.id
 LEFT JOIN cronhub.job_publications pub ON pub.job_id=r.job_id AND pub.revision_id=r.id`

const jobRevisionDetail = `SELECT to_jsonb(item) FROM cronhub.jobs j
 CROSS JOIN LATERAL (` + selectJobRevision + ` WHERE r.job_id=j.id AND r.id=$3) item
 WHERE j.scope_id=$1 AND j.id=$2`

const jobRevisionList = `SELECT jsonb_build_object('items',coalesce(page.items,'[]'::jsonb),
 'next_before',CASE WHEN EXISTS(SELECT FROM cronhub.job_revisions previous WHERE previous.job_id=j.id AND previous.revision_number<page.oldest)
 THEN page.oldest END)
 FROM cronhub.jobs j CROSS JOIN LATERAL (
   SELECT jsonb_agg(item ORDER BY item.revision_number DESC) AS items,min(item.revision_number) AS oldest
   FROM (` + selectJobRevision + `
         WHERE r.job_id=j.id AND ($3::bigint IS NULL OR r.revision_number<$3)
         ORDER BY r.revision_number DESC LIMIT $4) item
 ) page WHERE j.scope_id=$1 AND j.id=$2`

func revisionPage(q url.Values) (*int64, int64, error) {
	limit := int64(50)
	if q.Has("limit") {
		value, err := strconv.ParseInt(q.Get("limit"), 10, 64)
		if err != nil || value < 1 || value > 100 || len(q["limit"]) != 1 {
			return nil, 0, invalidParam("limit", apierr.FieldOutOfRange, "limit must be an integer between 1 and 100")
		}
		limit = value
	}
	if !q.Has("before") {
		return nil, limit, nil
	}
	before, err := strconv.ParseInt(q.Get("before"), 10, 64)
	if err != nil || before < 1 || len(q["before"]) != 1 {
		return nil, 0, invalidParam("before", apierr.FieldInvalidFormat, "before must be a positive revision number")
	}
	return &before, limit, nil
}

func (p *Plugin) readJobRevisions(detail bool) http.HandlerFunc {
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
		args := []any{scope.ID, id}
		query := jobRevisionList
		if detail {
			revision, err := uuid.Parse(r.PathValue("revision"))
			if err != nil || revision == uuid.Nil {
				controlError(w, r, apierr.InvalidRequest("Invalid identifier in the path"))
				return
			}
			query = jobRevisionDetail
			args = append(args, revision)
		} else {
			before, limit, err := revisionPage(r.URL.Query())
			if err != nil {
				controlError(w, r, err)
				return
			}
			args = append(args, before, limit)
		}
		var result json.RawMessage
		if err = p.deps.DB.QueryRow(ctx, query, args...).Scan(&result); err != nil {
			controlError(w, r, err)
			return
		}
		writeJSON(w, 200, result)
	}
}
