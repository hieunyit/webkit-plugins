package backend

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

// get_revision_summary is read-only and authorizes like the incident tools: cronhub:read on the exact scope_id. It
// returns labels only (task kind, script digest, run_as, approval kind, overlap policy) and never script content, which
// is an exfiltration and prompt-injection surface (docs/architecture/managed-scripts.md section 8).
func (p *Plugin) revisionSummaryTool() module.MCPTool {
	return module.MCPTool{
		Name:        "get_revision_summary",
		Description: "Read the governance summary of one job revision of one group: state, task kind, script digest, run_as, approval_kind (independent or self), script_author_approved and overlap policy. Never returns script content.",
		Permission:  cronhubReadPermission, ReadOnly: true,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"scope_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36},"job_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36},"revision_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36}},"required":["scope_id","job_id","revision_id"],"additionalProperties":false}`),
		Validate: func(raw json.RawMessage) error {
			_, _, _, err := revisionToolArgs(raw)
			return err
		},
		Call: func(ctx context.Context, raw json.RawMessage) (any, error) {
			scope, job, revision, err := revisionToolArgs(raw)
			if err != nil {
				return nil, err
			}
			if err := p.toolScopeCheck(ctx, scope); err != nil {
				return nil, err
			}
			var out json.RawMessage
			// A revision of another scope or job is answered exactly like a missing one.
			err = p.deps.DB.QueryRow(ctx, `SELECT to_jsonb(x) FROM (SELECT r.id AS revision_id,r.job_id,r.revision_number,
 CASE WHEN pub.revision_id IS NOT NULL THEN 'published' WHEN a.decision='approve' THEN 'approved'
      WHEN a.decision='reject' THEN 'rejected' WHEN sub.revision_id IS NOT NULL THEN 'submitted' ELSE 'draft' END AS state,
 r.task_kind,encode(r.script_digest,'hex') AS script_digest,r.run_as,r.concurrency_policy,r.max_parallel,
 `+approvalKindExpr("a")+` AS approval_kind,(CASE WHEN a.decision='approve' THEN a.script_author_approved END) AS script_author_approved
 FROM cronhub.job_revisions r JOIN cronhub.jobs j ON j.id=r.job_id
 LEFT JOIN cronhub.job_submissions sub ON sub.job_id=r.job_id AND sub.revision_id=r.id
 LEFT JOIN cronhub.job_approvals a ON a.job_id=r.job_id AND a.revision_id=r.id
 LEFT JOIN cronhub.job_publications pub ON pub.job_id=r.job_id AND pub.revision_id=r.id
 WHERE j.scope_id=$1 AND r.job_id=$2 AND r.id=$3) x`, scope, job, revision).Scan(&out)
			if err != nil {
				return nil, toProblem(err)
			}
			return out, nil
		},
	}
}

func revisionToolArgs(raw json.RawMessage) (scope, job, revision uuid.UUID, err error) {
	args, err := decodeToolArgs(raw, "scope_id", "job_id", "revision_id")
	if err != nil {
		return
	}
	if scope, err = canonicalUUID(args.ScopeID); err != nil {
		return
	}
	if job, err = canonicalUUID(args.JobID); err != nil {
		return
	}
	revision, err = canonicalUUID(args.RevisionID)
	return
}
