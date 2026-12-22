package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/hieunyit/webkit/go/platform/query"
)

// Keyset-paginated lists (docs/guides/module-authoring.md "Danh sách có phân trang", docs/ai/backend/crud.md):
// page_size (default 50, max 200), page_token and optional include_total, an opaque HMAC-signed
// next_page_token, and a fixed total order ending in a unique tie-breaker. The token is bound to the
// filter checksum, which includes scope_id, so a token never works for another scope. order_by is not
// offered: each list has one stable order.

// listRow is one list item: the JSON payload exactly as the item is served, plus the text of its sort keys.
// Keys are PostgreSQL text (timestamptz with offset, uuid, text) and are bound back as text parameters.
type listRow struct {
	Payload json.RawMessage
	Keys    []string
}

func (r listRow) MarshalJSON() ([]byte, error) { return r.Payload, nil }

type listSpec struct {
	path string
	// from is the FROM clause (with its fixed joins) and extra the fixed conditions ANDed to the scope filter.
	from, extra string
	// payload is the SELECT expression producing the item as jsonb; keys are the sort-key expressions
	// in schema order, each rendered ::text.
	payload string
	keys    []string
	schema  query.Schema
	summary string
	// prepare, when set, runs after authorization and before any query: it may refuse (404) or return the
	// request to serve (for example with a path parameter turned into a schema filter).
	prepare func(ctx context.Context, p *Plugin, scope *module.ScopeRef, r *http.Request) (*http.Request, error)
}

func scopeSchema(scopeColumn string, defaultSort []query.SortTerm, idColumn string) query.Schema {
	return query.Schema{
		Fields:      map[string]query.FieldSpec{"scope_id": {Column: scopeColumn, Kind: query.KindUUID}},
		SortFields:  map[string]string{}, // no order_by: one stable order per list
		DefaultSort: defaultSort,
		IDColumn:    idColumn,
	}
}

var listSpecs = []listSpec{
	{
		path: "jobs", summary: "List CronHub jobs",
		from: `cronhub.jobs j
 JOIN LATERAL (SELECT * FROM cronhub.job_revisions r WHERE r.job_id=j.id ORDER BY revision_number DESC LIMIT 1) r ON true
 LEFT JOIN cronhub.job_approvals a ON a.job_id=j.id AND a.revision_id=r.id
 LEFT JOIN cronhub.job_publications pub ON pub.job_id=j.id AND pub.revision_id=r.id`,
		payload: `(SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id,
 j.pause_requested_at AS paused_at,r.id AS latest_revision_id,
 CASE WHEN pub.revision_id IS NOT NULL THEN 'published' WHEN a.decision='approve' THEN 'approved'
 WHEN a.decision='reject' THEN 'rejected' ELSE 'submitted' END AS latest_state,
 r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,r.mode,r.target_ids,r.schedule,r.timezone) x)`,
		keys: []string{"j.created_at", "j.id"},
		schema: scopeSchema("j.scope_id",
			[]query.SortTerm{{Field: "created_at", Column: "j.created_at", Desc: true}}, "j.id"),
	},
	{
		path: "runs", summary: "List CronHub runs",
		from: `cronhub.job_executions e JOIN cronhub.jobs j ON j.id=e.job_id
 JOIN cronhub.execution_targets t ON t.execution_id=e.id JOIN cronhub.execution_attempts a ON a.target_id=t.id`,
		payload: `(SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id,
 a.version,a.status,e.trigger_kind,e.created_at,a.started_at,a.finished_at) x)`,
		keys: []string{"e.created_at", "a.id"},
		schema: scopeSchema("e.scope_id",
			[]query.SortTerm{{Field: "created_at", Column: "e.created_at", Desc: true}}, "a.id"),
	},
	{
		path: "runners", summary: "List CronHub runners",
		from: `cronhub.runners r LEFT JOIN cronhub.runner_bindings b ON b.runner_id=r.id`,
		payload: `(SELECT to_jsonb(x) FROM (SELECT r.id,r.scope_id,r.name,r.env,r.last_seen_at,b.version,b.revoked_at,b.disabled_at,
 (b.runner_id IS NOT NULL AND b.revoked_at IS NULL AND b.disabled_at IS NULL) AS enabled) x)`,
		keys: []string{"r.name", "r.id"},
		schema: scopeSchema("r.scope_id",
			[]query.SortTerm{{Field: "name", Column: "r.name"}}, "r.id"),
	},
	{
		// One row per advertised (runner, task, policy) reference. The five columns are NOT NULL (the heartbeat
		// validates them) and unique per runner, so policy_version closes the order as the tie-breaker.
		path: "catalog", summary: "List CronHub runner catalog",
		from: `cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id CROSS JOIN LATERAL jsonb_to_recordset(b.catalog)
 AS ref(task_id text,task_version text,policy_id text,policy_version text)`,
		extra:   `b.revoked_at IS NULL AND b.disabled_at IS NULL`,
		payload: `(SELECT to_jsonb(x) FROM (SELECT r.id AS runner_id,ref.task_id,ref.task_version,ref.policy_id,ref.policy_version) x)`,
		keys:    []string{"r.id", "ref.task_id", "ref.task_version", "ref.policy_id", "ref.policy_version"},
		schema: scopeSchema("r.scope_id", []query.SortTerm{
			{Field: "runner_id", Column: "r.id"}, {Field: "task_id", Column: "ref.task_id"},
			{Field: "task_version", Column: "ref.task_version"}, {Field: "policy_id", Column: "ref.policy_id"},
		}, "ref.policy_version"),
	},
}

func (p *Plugin) listRoutes(r module.Router) {
	for _, spec := range listSpecs {
		r.GET("/cronhub/"+spec.path, p.listHandler(spec), module.Require(cronhubReadPermission),
			module.AnyScope("cronhub."+cronhubScopeKind), module.Summary(spec.summary))
	}
}

// fieldOrder is the sort-key order of the spec's schema: the default sort fields, then the id tie-breaker.
func (s listSpec) fieldOrder() map[string]int {
	order := make(map[string]int, len(s.keys))
	for i, t := range s.schema.DefaultSort {
		order[t.Field] = i
	}
	order["id"] = len(s.schema.DefaultSort)
	return order
}

func (p *Plugin) listHandler(spec listSpec) http.HandlerFunc {
	order := spec.fieldOrder()
	cond := func(where string) string {
		if spec.extra != "" {
			return where + " AND " + spec.extra
		}
		return where
	}
	var keySQL string
	for _, k := range spec.keys {
		keySQL += "," + k + "::text"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		scope, err := exactScope(r)
		if err == nil {
			err = p.authorize(r.Context(), cronhubReadPermission, scope)
		}
		if err == nil && p.deps.DB == nil {
			err = errUnavailable
		}
		if err == nil && spec.prepare != nil {
			var served *http.Request
			if served, err = spec.prepare(r.Context(), p, scope, r); err == nil {
				r = served
			}
		}
		if err != nil {
			controlError(w, r, err)
			return
		}
		src := pagination.ListSource[listRow]{
			Fetch: func(ctx context.Context, where string, args []any, orderBy string, limit int) ([]listRow, error) {
				rows, err := p.deps.DB.Query(ctx, fmt.Sprintf(`SELECT %s AS payload%s FROM %s WHERE %s ORDER BY %s LIMIT %d`,
					spec.payload, keySQL, spec.from, cond(where), orderBy, limit), args...)
				if err != nil {
					return nil, err
				}
				defer rows.Close()
				var out []listRow
				for rows.Next() {
					row := listRow{Keys: make([]string, len(spec.keys))}
					dests := []any{&row.Payload}
					for i := range row.Keys {
						dests = append(dests, &row.Keys[i])
					}
					if err := rows.Scan(dests...); err != nil {
						return nil, err
					}
					out = append(out, row)
				}
				return out, rows.Err()
			},
			Count: func(ctx context.Context, where string, args []any) (n int64, err error) {
				err = p.deps.DB.QueryRow(ctx, `SELECT count(*) FROM `+spec.from+` WHERE `+cond(where), args...).Scan(&n)
				return n, err
			},
			Key: func(row listRow, field string) any {
				if i, ok := order[field]; ok && i < len(row.Keys) {
					return row.Keys[i]
				}
				return nil
			},
		}
		pagination.ServeList(w, r, p.deps.Pages, spec.schema, src)
	}
}
