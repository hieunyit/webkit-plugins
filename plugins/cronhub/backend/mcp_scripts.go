package backend

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

// Read-only managed-script tools (docs/architecture/managed-scripts.md section 8). They authorize like the incident
// tools: cronhub:read on the exact scope_id of the call, then a query pinned to that scope. They return metadata
// only. Script content, parameters and revision arguments never leave through MCP: that is an exfiltration and
// prompt-injection surface and no operation needs it (threat T7).

var scriptSlugPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (p *Plugin) scriptListTool() module.MCPTool {
	return module.MCPTool{
		Name:        "list_scripts",
		Description: "List the managed scripts of one CronHub group by slug: id, slug, name, interpreter and number and digest of the latest version, archived flag and the number of revoked versions. Metadata only, never script content. Default 20, at most 50 per call; pass next_cursor as after to read the next page.",
		Permission:  cronhubReadPermission, ReadOnly: true,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"scope_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36},"limit":{"type":"integer","minimum":1,"maximum":50},"after":{"type":"string","minLength":1,"maxLength":128,"pattern":"^[A-Za-z0-9][A-Za-z0-9._-]*$"}},"required":["scope_id"],"additionalProperties":false}`),
		Validate: func(raw json.RawMessage) error {
			_, _, err := scriptListArgs(raw)
			return err
		},
		Call: func(ctx context.Context, raw json.RawMessage) (any, error) {
			args, scope, err := scriptListArgs(raw)
			if err != nil {
				return nil, err
			}
			if err := p.toolScopeCheck(ctx, scope); err != nil {
				return nil, err
			}
			// One extra row says whether another page exists.
			var out json.RawMessage
			err = p.deps.DB.QueryRow(ctx, `SELECT coalesce(jsonb_agg(q.p ORDER BY q.slug COLLATE "C"),'[]'::jsonb) FROM (
 SELECT jsonb_build_object('id',s.id,'slug',s.slug,'name',s.name,'interpreter',lv.interpreter,
   'latest_version_number',lv.version_number,'latest_sha256',encode(lv.sha256,'hex'),
   'archived',s.archived_at IS NOT NULL,
   'revoked_versions',(SELECT count(*) FROM cronhub.script_versions v JOIN cronhub.script_version_revocations rv ON rv.script_version_id=v.id WHERE v.script_id=s.id)) AS p, s.slug
 FROM cronhub.scripts s `+scriptLatestVersion+`
 WHERE s.scope_id=$1 AND ($2 = '' OR s.slug COLLATE "C" > $2 COLLATE "C") ORDER BY s.slug COLLATE "C" LIMIT $3) q`,
				scope, args.After, args.Limit+1).Scan(&out)
			if err != nil {
				return nil, err
			}
			var items []json.RawMessage
			if err := json.Unmarshal(out, &items); err != nil {
				return nil, err
			}
			res := map[string]any{"scripts": items}
			if len(items) > args.Limit {
				var last struct {
					Slug string `json:"slug"`
				}
				if err := json.Unmarshal(items[args.Limit-1], &last); err != nil {
					return nil, err
				}
				res["scripts"] = items[:args.Limit]
				res["next_cursor"] = last.Slug
			}
			return res, nil
		},
	}
}

func scriptListArgs(raw json.RawMessage) (incidentToolArgs, uuid.UUID, error) {
	args, err := decodeToolArgs(raw, "scope_id", "limit", "after")
	if err != nil {
		return args, uuid.Nil, err
	}
	scope, err := canonicalUUID(args.ScopeID)
	if err != nil {
		return args, uuid.Nil, err
	}
	if args.Limit < 0 || args.Limit > 50 || (args.After != "" && !scriptSlugPattern.MatchString(args.After)) {
		return args, uuid.Nil, errInvalidToolArgs
	}
	if args.Limit == 0 {
		args.Limit = 20
	}
	return args, scope, nil
}

func (p *Plugin) revisionSummaryTool() module.MCPTool {
	return module.MCPTool{
		Name:        "get_revision_summary",
		Description: "Read the governance summary of one job revision of one group by id: state, task kind, script digest, run_as, approval kind, whether the approver wrote the script, overlap policy and maximum run time. Never the script content or the arguments.",
		Permission:  cronhubReadPermission, ReadOnly: true,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"scope_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36},"revision_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36}},"required":["scope_id","revision_id"],"additionalProperties":false}`),
		Validate: func(raw json.RawMessage) error {
			_, _, err := revisionSummaryArgs(raw)
			return err
		},
		Call: func(ctx context.Context, raw json.RawMessage) (any, error) {
			scope, id, err := revisionSummaryArgs(raw)
			if err != nil {
				return nil, err
			}
			if err := p.toolScopeCheck(ctx, scope); err != nil {
				return nil, err
			}
			var out json.RawMessage
			// A revision of another scope is answered exactly like a missing one. The column list is fixed: no
			// arguments, content or free text.
			err = p.deps.DB.QueryRow(ctx, `SELECT jsonb_build_object('revision_id',r.id,'job_id',r.job_id,'revision_number',r.revision_number,
 'state',`+revisionStateExpr+`,'task_kind',r.task_kind,'script_digest',encode(r.script_digest,'hex'),'run_as',r.run_as,
 'approval_kind',`+approvalKindExpr("a")+`,'script_author_approved',(CASE WHEN a.decision='approve' THEN a.script_author_approved END),
 'concurrency_policy',r.concurrency_policy,'max_parallel',r.max_parallel,'max_run_seconds',r.max_run_seconds,'memory_max',r.memory_max)
 FROM `+jobRevisionJoins+` JOIN cronhub.jobs j ON j.id=r.job_id WHERE j.scope_id=$1 AND r.id=$2`, scope, id).Scan(&out)
			if err != nil {
				return nil, toProblem(err)
			}
			return out, nil
		},
	}
}

func revisionSummaryArgs(raw json.RawMessage) (uuid.UUID, uuid.UUID, error) {
	args, err := decodeToolArgs(raw, "scope_id", "revision_id")
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	scope, err := canonicalUUID(args.ScopeID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	id, err := canonicalUUID(args.RevisionID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return scope, id, nil
}
