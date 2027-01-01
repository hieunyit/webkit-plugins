package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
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
	filters []listFilter
	summary string
	// prepare, when set, runs after authorization and before any query: it may refuse (404) or return the
	// request to serve (for example with a path parameter turned into a schema filter).
	prepare func(ctx context.Context, p *Plugin, scope *module.ScopeRef, r *http.Request) (*http.Request, error)
}

// listFilter is one server-side filter of a list (docs/plans/cronhub-ui.md "Khám phá chỉ đọc trước": state, name
// search and time filters; docs/guides/module-authoring.md list filters). column is a trusted SQL expression. The
// value is validated here (422 with errors[].parameter) before query.Schema builds the bound condition, and the
// parsed filters are part of the page-token checksum, so a token replayed with other filters is 400.
type listFilter struct {
	name, column string
	kind         query.FieldKind
	enum         []string       // KindString: allowed values
	pattern      *regexp.Regexp // KindString without enum: allowed shape
	timeRange    bool           // KindTime: serves name_after (>=) and name_before (<) only
}

var (
	envFilterPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,62}$`)
	attemptStatuses    = []string{"queued", "claimed", "running", "cancel_requested", "unknown", "succeeded", "failed", "timed_out", "cancelled", "policy_denied", "missed", "skipped_overlap", "skipped_maintenance"}
	jobStates          = []string{"submitted", "approved", "rejected", "published"}
	jobModes           = []string{"local", "central", "manual"}
	approvalKinds      = []string{approvalIndependent, approvalSelf}
	triggerKinds       = []string{"schedule", "manual", "rerun"}
	maxFilterValues    = 20
	minSearchRunes     = 2
	maxSearchRunes     = 128
	reservedListParams = map[string]bool{"scope_id": true, "page_size": true, "page_token": true, "include_total": true}
	boolFilterLiterals = []string{"true", "false"}
	timeFilterSuffixes = []string{"_after", "_before"}
)

func scopeSchema(scopeColumn string, defaultSort []query.SortTerm, idColumn string, filters []listFilter, searchColumns ...string) query.Schema {
	fields := map[string]query.FieldSpec{"scope_id": {Column: scopeColumn, Kind: query.KindUUID}}
	for _, f := range filters {
		fields[f.name] = query.FieldSpec{Column: f.column, Kind: f.kind, TimeCol: f.timeRange}
	}
	return query.Schema{
		Fields:        fields,
		SearchColumns: searchColumns,
		SortFields:    map[string]string{}, // no order_by: one stable order per list
		DefaultSort:   defaultSort,
		IDColumn:      idColumn,
	}
}

// validateFilters checks the spec's filter parameters and returns 422 validation_failed with one
// errors[].parameter per problem. Names the list does not offer are left to query.Schema (400 invalid_request).
func (s listSpec) validateFilters(vals map[string][]string) error {
	var errs []apierr.FieldError
	bad := func(name, code, msg string) { errs = append(errs, apierr.Param(name, code, msg)) }
	known := map[string]listFilter{}
	for _, f := range s.filters {
		known[f.name] = f
	}
	for name, raw := range vals {
		if reservedListParams[name] {
			continue
		}
		if name == "q" {
			switch q := strings.TrimSpace(raw[len(raw)-1]); {
			case len(raw) > 1:
				bad(name, apierr.FieldDuplicate, "q must be given once")
			case q == "":
			case len(s.schema.SearchColumns) == 0:
				bad(name, apierr.FieldUnknownField, "q is not supported on this list")
			case utf8.RuneCountInString(q) < minSearchRunes:
				bad(name, apierr.FieldTooShort, fmt.Sprintf("q needs at least %d characters", minSearchRunes))
			case utf8.RuneCountInString(q) > maxSearchRunes:
				bad(name, apierr.FieldTooLong, fmt.Sprintf("q must be at most %d characters", maxSearchRunes))
			}
			continue
		}
		f, ok := known[name]
		if !ok {
			for _, suffix := range timeFilterSuffixes {
				if base, cut := strings.CutSuffix(name, suffix); cut {
					if g, found := known[base]; found && g.timeRange {
						f, ok = g, true
					}
				}
			}
		}
		if ok && f.timeRange && name == f.name {
			return apierr.InvalidRequest(fmt.Sprintf("Unsupported filter parameter %q: use %s_after and %s_before", name, name, name))
		}
		if !ok {
			continue // not a filter of this list: query.Schema answers 400
		}
		if len(raw) > 1 {
			bad(name, apierr.FieldDuplicate, name+" must be given once")
			continue
		}
		value := strings.TrimSpace(raw[0])
		if value == "" {
			continue
		}
		if f.timeRange {
			if _, err := time.Parse(time.RFC3339, value); err != nil {
				bad(name, apierr.FieldInvalidFormat, name+" must be an RFC 3339 timestamp")
			}
			continue
		}
		var parts []string
		for _, part := range strings.Split(value, ",") {
			if part = strings.TrimSpace(part); part != "" {
				parts = append(parts, part)
			}
		}
		if len(parts) > maxFilterValues {
			bad(name, apierr.FieldTooLong, fmt.Sprintf("%s takes at most %d values", name, maxFilterValues))
			continue
		}
	values:
		for _, part := range parts {
			switch {
			case f.kind == query.KindUUID:
				if id, err := uuid.Parse(part); err != nil || id.String() != part {
					bad(name, apierr.FieldInvalidFormat, name+" must be canonical lowercase UUIDs")
				}
			case f.kind == query.KindBool:
				if len(parts) != 1 || !slices.Contains(boolFilterLiterals, part) {
					bad(name, apierr.FieldInvalidFormat, name+" must be true or false")
					break values // one error per parameter
				}
			case len(f.enum) > 0:
				if !slices.Contains(f.enum, part) {
					bad(name, apierr.FieldNotInEnum, fmt.Sprintf("%s must be one of %s", name, strings.Join(f.enum, ", ")))
				}
			case f.pattern != nil && !f.pattern.MatchString(part):
				bad(name, apierr.FieldInvalidFormat, name+" has an invalid value")
			}
		}
	}
	if len(errs) == 0 {
		return nil
	}
	slices.SortFunc(errs, func(a, b apierr.FieldError) int { return strings.Compare(a.Parameter, b.Parameter) })
	return apierr.Validation(errs...)
}

// approvalKindExpr is the approval label of an approved revision (alias is the job_approvals alias), NULL otherwise, so the
// payload and the approval_kind filter agree.
func approvalKindExpr(alias string) string {
	return "(CASE WHEN " + alias + ".decision='approve' THEN " + alias + ".approval_kind END)"
}

// The latest-state expression is the one the jobs payload serves, so the filter and the item never disagree.
const jobLatestState = `(CASE WHEN pub.revision_id IS NOT NULL THEN 'published' WHEN a.decision='approve' THEN 'approved'
 WHEN a.decision='reject' THEN 'rejected' ELSE 'submitted' END)`

var (
	jobFilters = []listFilter{
		{name: "latest_state", column: jobLatestState, kind: query.KindString, enum: jobStates},
		{name: "mode", column: "r.mode", kind: query.KindString, enum: jobModes},
		{name: "approval_kind", column: approvalKindExpr("a"), kind: query.KindString, enum: approvalKinds},
		{name: "env", column: "j.env", kind: query.KindString, pattern: envFilterPattern},
		// Script jobs (B6): the latest revision's task kind and account, so run_as=root lists every root job (4.3).
		{name: "task_kind", column: "r.task_kind", kind: query.KindString, enum: []string{taskKindCatalog, taskKindScript}},
		{name: "run_as", column: "r.run_as", kind: query.KindString, pattern: runAsName},
	}
	runFilters = []listFilter{
		{name: "status", column: "a.status", kind: query.KindString, enum: attemptStatuses},
		{name: "trigger_kind", column: "e.trigger_kind", kind: query.KindString, enum: triggerKinds},
		{name: "runner_id", column: "t.runner_id", kind: query.KindUUID},
		{name: "job_id", column: "e.job_id", kind: query.KindUUID},
		{name: "created_at", column: "e.created_at", kind: query.KindTime, timeRange: true},
	}
	incidentFilters = []listFilter{
		{name: "status", column: "n.status", kind: query.KindString, enum: incidentStatuses},
		{name: "severity", column: "n.severity", kind: query.KindString, enum: incidentSeverities},
		{name: "kind", column: "n.kind", kind: query.KindString, enum: incidentKinds},
		{name: "env", column: "n.env", kind: query.KindString, pattern: envFilterPattern},
		{name: "job_id", column: "n.job_id", kind: query.KindUUID},
		{name: "runner_id", column: "n.runner_id", kind: query.KindUUID},
		{name: "last_seen_at", column: "n.last_seen_at", kind: query.KindTime, timeRange: true},
	}
	runnerFilters = []listFilter{
		{name: "enabled", column: "(b.runner_id IS NOT NULL AND b.revoked_at IS NULL AND b.disabled_at IS NULL)", kind: query.KindBool},
		{name: "revoked", column: "(b.revoked_at IS NOT NULL)", kind: query.KindBool},
		{name: "env", column: "r.env", kind: query.KindString, pattern: envFilterPattern},
	}
)

var listSpecs = []listSpec{
	scriptListSpec,
	{
		path: "jobs", summary: "List CronHub jobs",
		from: `cronhub.jobs j
 JOIN LATERAL (SELECT * FROM cronhub.job_revisions r WHERE r.job_id=j.id ORDER BY revision_number DESC LIMIT 1) r ON true
 LEFT JOIN cronhub.job_approvals a ON a.job_id=j.id AND a.revision_id=r.id
 LEFT JOIN cronhub.job_publications pub ON pub.job_id=j.id AND pub.revision_id=r.id`,
		payload: `(SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id,
 j.pause_requested_at AS paused_at,r.id AS latest_revision_id,` + jobLatestState + ` AS latest_state,
 ` + approvalKindExpr("a") + ` AS latest_approval_kind,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,r.mode,r.target_ids,r.schedule,r.timezone,r.offline_ttl_seconds,r.max_run_seconds,r.memory_max,r.concurrency_policy,r.max_parallel,
 r.task_kind,r.script_version_id,encode(r.script_digest,'hex') AS script_digest,r.run_as,r.arguments) x)`,
		keys:    []string{"j.created_at", "j.id"},
		filters: jobFilters,
		schema: scopeSchema("j.scope_id",
			[]query.SortTerm{{Field: "created_at", Column: "j.created_at", Desc: true}}, "j.id", jobFilters, "j.slug"),
	},
	{
		path: "runs", summary: "List CronHub runs",
		from: `cronhub.job_executions e JOIN cronhub.jobs j ON j.id=e.job_id
 JOIN cronhub.execution_targets t ON t.execution_id=e.id JOIN cronhub.execution_attempts a ON a.target_id=t.id`,
		payload: `(SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id,
 a.version,a.status,e.trigger_kind,e.created_at,a.started_at,a.finished_at) x)`,
		keys:    []string{"e.created_at", "a.id"},
		filters: runFilters,
		schema: scopeSchema("e.scope_id",
			[]query.SortTerm{{Field: "created_at", Column: "e.created_at", Desc: true}}, "a.id", runFilters),
	},
	{
		path: "runners", summary: "List CronHub runners",
		// enrolled_by_name: the display name of the user who registered the runner (core_api.users_public, the plugin's
		// core_read grant); null when that user no longer exists.
		from: `cronhub.runners r LEFT JOIN cronhub.runner_bindings b ON b.runner_id=r.id LEFT JOIN core_api.users_public eu ON eu.id=b.enrolled_by`,
		payload: `(SELECT to_jsonb(x) FROM (SELECT r.id,r.scope_id,r.name,r.env,r.last_seen_at,b.version,b.enrolled_by,eu.name AS enrolled_by_name,b.revoked_at,b.disabled_at,
 (b.runner_id IS NOT NULL AND b.revoked_at IS NULL AND b.disabled_at IS NULL) AS enabled,
 coalesce(b.capabilities,'{}') AS capabilities,coalesce(b.profile,'{}'::jsonb) AS profile) x)`,
		keys:    []string{"r.name", "r.id"},
		filters: runnerFilters,
		schema: scopeSchema("r.scope_id",
			[]query.SortTerm{{Field: "name", Column: "r.name"}}, "r.id", runnerFilters, "r.name"),
	},
	{
		// Newest first by the immutable first_seen_at, so a page boundary never moves while the incident job refreshes
		// last_seen_at; the default view of the UI asks for status=open,acknowledged.
		path: "incidents", summary: "List CronHub incidents",
		from:    `cronhub.incidents n`,
		payload: incidentPayload,
		keys:    []string{"n.first_seen_at", "n.id"},
		filters: incidentFilters,
		schema: scopeSchema("n.scope_id",
			[]query.SortTerm{{Field: "first_seen_at", Column: "n.first_seen_at", Desc: true}}, "n.id", incidentFilters, "n.subject_label"),
	},
	{
		// One row per advertised (runner, task, policy) reference. The five columns are NOT NULL (the heartbeat
		// validates them) and unique per runner, so policy_version closes the order as the tie-breaker.
		path: "catalog", summary: "List CronHub runner catalog",
		from: `cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id CROSS JOIN LATERAL jsonb_to_recordset(b.catalog)
 AS ref(task_id text,task_version text,policy_id text,policy_version text,root boolean,sha256 text)`,
		extra: `b.revoked_at IS NULL AND b.disabled_at IS NULL`,
		// root: the runner runs the entry as root (its heartbeat said so, advisory; managed-scripts.md 4.3).
		// sha256: the hex digest of the entry's executable as the runner reported it (catalog_digest/1, advisory). The
		// member is absent (jsonb_strip_nulls) unless the stored value has the digest shape, so a value of another shape
		// never reaches the UI.
		payload: `(SELECT jsonb_strip_nulls(to_jsonb(x)) FROM (SELECT r.id AS runner_id,ref.task_id,ref.task_version,ref.policy_id,ref.policy_version,coalesce(ref.root,false) AS root,
 CASE WHEN length(ref.sha256)=64 AND ref.sha256 !~ '[^0-9a-f]' THEN ref.sha256 END AS sha256) x)`,
		keys: []string{"r.id", "ref.task_id", "ref.task_version", "ref.policy_id", "ref.policy_version"},
		schema: scopeSchema("r.scope_id", []query.SortTerm{
			{Field: "runner_id", Column: "r.id"}, {Field: "task_id", Column: "ref.task_id"},
			{Field: "task_version", Column: "ref.task_version"}, {Field: "policy_id", Column: "ref.policy_id"},
		}, "ref.policy_version", nil),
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
		if err == nil {
			err = spec.validateFilters(r.URL.Query())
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
