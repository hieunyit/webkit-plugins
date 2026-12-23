package backend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/scripts"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/query"
	"github.com/jackc/pgx/v5"
)

// Managed scripts, read side (docs/architecture/managed-scripts.md sections 6.2 and 0, decision D5). Names, versions,
// digests, sizes and the parameters contract need cronhub:read. The source (the version `content` and the diff)
// needs cronhub:write or cronhub:approve on the exact scope, checked before any row is read; a viewer gets the same
// metadata without `content` and 403 on the diff.

const (
	scriptLatestVersion = `LEFT JOIN LATERAL (SELECT v.id,v.version_number,v.sha256,v.interpreter,octet_length(v.content) AS size_bytes
 FROM cronhub.script_versions v WHERE v.script_id=s.id ORDER BY v.version_number DESC LIMIT 1) lv ON true`
	scriptListColumns = `s.id,s.scope_id,s.slug,s.name,s.description,s.version,s.created_at,s.created_by,s.archived_at,
 lv.id AS latest_version_id,lv.version_number AS latest_version_number,encode(lv.sha256,'hex') AS latest_sha256,
 lv.interpreter AS latest_interpreter,lv.size_bytes AS latest_size_bytes`
	scriptVersionColumns = `v.id,v.script_id,v.version_number,encode(v.sha256,'hex') AS sha256,octet_length(v.content) AS size_bytes,
 v.interpreter,v.parameters,v.parent_version_id,v.created_by,v.created_at,v.reason,
 (rv.script_version_id IS NOT NULL) AS revoked,rv.revoked_at,rv.revoke_reason`
	scriptVersionFrom = `cronhub.script_versions v JOIN cronhub.scripts s ON s.id=v.script_id
 LEFT JOIN cronhub.script_version_revocations rv ON rv.script_version_id=v.id`
)

var scriptFilters = []listFilter{
	{name: "interpreter", column: "lv.interpreter", kind: query.KindString, enum: scripts.Interpreters},
	{name: "archived", column: "(s.archived_at IS NOT NULL)", kind: query.KindBool},
}

var scriptListSpec = listSpec{
	path: "scripts", summary: "List managed scripts",
	from:    `cronhub.scripts s ` + scriptLatestVersion,
	payload: `(SELECT to_jsonb(x) FROM (SELECT ` + scriptListColumns + `) x)`,
	keys:    []string{"s.slug", "s.id"},
	filters: scriptFilters,
	schema: scopeSchema("s.scope_id",
		[]query.SortTerm{{Field: "slug", Column: "s.slug"}}, "s.id", scriptFilters, "s.slug", "s.name"),
}

// scriptVersionListSpec pages one script's versions, newest first. script_id is a schema filter fed from the path,
// so the signed page_token is bound to the scope and the script.
var scriptVersionListSpec = listSpec{
	path: "versions", summary: "List script versions",
	from:    scriptVersionFrom,
	payload: `(SELECT to_jsonb(x) FROM (SELECT ` + scriptVersionColumns + `) x)`,
	keys:    []string{"v.version_number", "v.id"},
	schema: query.Schema{
		Fields: map[string]query.FieldSpec{
			"scope_id":  {Column: "s.scope_id", Kind: query.KindUUID},
			"script_id": {Column: "v.script_id", Kind: query.KindUUID},
		},
		SortFields:  map[string]string{},
		DefaultSort: []query.SortTerm{{Field: "version_number", Column: "v.version_number", Desc: true}},
		IDColumn:    "v.id",
	},
	// A script outside the scope is 404 before any version is read or counted.
	prepare: func(ctx context.Context, p *Plugin, scope *module.ScopeRef, r *http.Request) (*http.Request, error) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil || id == uuid.Nil || id.String() != r.PathValue("id") {
			return nil, apierr.InvalidRequest("Invalid identifier in the path")
		}
		var found bool
		if err := p.deps.DB.QueryRow(ctx, `SELECT EXISTS(SELECT FROM cronhub.scripts WHERE scope_id=$1 AND id=$2)`, scope.ID, id).Scan(&found); err != nil {
			return nil, err
		}
		if !found {
			return nil, pgx.ErrNoRows
		}
		q := r.URL.Query()
		q.Set("script_id", id.String())
		clone := r.Clone(r.Context())
		u := *r.URL
		u.RawQuery = q.Encode()
		clone.URL = &u
		return clone, nil
	},
}

const scriptDetailSQL = `SELECT (SELECT to_jsonb(x) FROM (SELECT ` + scriptListColumns + `) x) ||
 jsonb_build_object('create_reason',s.create_reason,'archived_by',s.archived_by,'archive_reason',s.archive_reason),s.version
 FROM cronhub.scripts s ` + scriptLatestVersion + ` WHERE s.scope_id=$1 AND s.id=$2`

// versionDetailSQL serves one version. $4 says whether the caller may see the source; without it the row is read
// without its content.
const versionDetailSQL = `SELECT (SELECT to_jsonb(x) FROM (SELECT ` + scriptVersionColumns + `) x) ||
 CASE WHEN $4::boolean THEN jsonb_build_object('content',convert_from(v.content,'UTF8')) ELSE '{}'::jsonb END,
 encode(v.sha256,'hex'),rv.script_version_id IS NOT NULL
 FROM ` + scriptVersionFrom + ` WHERE s.scope_id=$1 AND s.id=$2 AND v.version_number=$3`

func (p *Plugin) scriptRoutes(r module.Router) {
	opts := func(summary string) []module.RouteOption {
		return []module.RouteOption{module.Require(cronhubReadPermission), module.AnyScope("cronhub." + cronhubScopeKind), module.Summary(summary)}
	}
	r.GET("/cronhub/scripts/{id}", p.detailHandler("script", scriptDetailSQL, false), opts("Get managed script")...)
	r.GET("/cronhub/scripts/{id}/versions", p.listHandler(scriptVersionListSpec), opts("List script versions")...)
	r.GET("/cronhub/scripts/{id}/versions/{version}", p.getScriptVersion, opts("Get script version")...)
	// The host check is the base permission; the handler then requires cronhub:write or cronhub:approve on the exact scope.
	r.GET("/cronhub/scripts/{id}/versions/{version}/diff", p.diffScriptVersions, opts("Diff script versions")...)
}

// canViewScriptSource reports whether the caller holds cronhub:write or cronhub:approve on the exact scope (D5).
// An infrastructure failure is an error (503), never a silent "no".
func (p *Plugin) canViewScriptSource(ctx context.Context, scope *module.ScopeRef) (bool, error) {
	for _, perm := range []string{"cronhub:write", "cronhub:approve"} {
		switch err := p.authorize(ctx, perm, scope); {
		case err == nil:
			return true, nil
		case errors.Is(err, module.ErrPermissionDenied):
		default:
			return false, err
		}
	}
	return false, nil
}

// scriptPath parses the {id} and {version} of a version route.
func scriptPath(r *http.Request) (uuid.UUID, int, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || id == uuid.Nil || id.String() != r.PathValue("id") {
		return uuid.Nil, 0, apierr.InvalidRequest("Invalid script identifier")
	}
	number, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || number < 1 {
		return uuid.Nil, 0, apierr.InvalidRequest("Invalid version number")
	}
	return id, number, nil
}

// getScriptVersion serves one immutable version. The ETag is the digest, so a changed byte is a changed validator;
// the view without `content` has its own ETag, and so does a revoked version, whose revocation is the only mutable
// part of the body.
func (p *Plugin) getScriptVersion(w http.ResponseWriter, r *http.Request) {
	scope, err := exactScope(r)
	if err == nil {
		err = p.authorize(r.Context(), cronhubReadPermission, scope)
	}
	var source bool
	if err == nil {
		source, err = p.canViewScriptSource(r.Context(), scope) // before the row is read
	}
	var id uuid.UUID
	var number int
	if err == nil {
		id, number, err = scriptPath(r)
	}
	if err == nil && p.deps.DB == nil {
		err = errUnavailable
	}
	var body json.RawMessage
	var digest string
	var revoked bool
	if err == nil {
		err = p.deps.DB.QueryRow(r.Context(), versionDetailSQL, scope.ID, id, number, source).Scan(&body, &digest, &revoked)
	}
	if err != nil {
		controlError(w, r, err)
		return
	}
	tag := `"sha256-` + digest
	if !source {
		tag += "-meta"
	}
	if revoked {
		tag += "-revoked"
	}
	tag += `"`
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "private, max-age=0")
	if etagListMatches(r.Header.Get("If-None-Match"), tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// etagListMatches is the weak comparison of If-None-Match for a GET: "*", or any listed tag equal to tag.
func etagListMatches(header, tag string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimPrefix(strings.TrimSpace(part), "W/")
		if part == "*" || part == tag {
			return true
		}
	}
	return false
}

// diffSlots bounds the concurrent diffs of the whole process; diffActive allows one per actor.
var (
	diffSlots  = make(chan struct{}, 4)
	diffMu     sync.Mutex
	diffActive = map[uuid.UUID]bool{}
)

func acquireDiff(actor uuid.UUID) (release func(), ok bool) {
	diffMu.Lock()
	defer diffMu.Unlock()
	if diffActive[actor] {
		return nil, false
	}
	select {
	case diffSlots <- struct{}{}:
	default:
		return nil, false
	}
	diffActive[actor] = true
	return func() {
		diffMu.Lock()
		defer diffMu.Unlock()
		delete(diffActive, actor)
		<-diffSlots
	}, true
}

type scriptDiffResponse struct {
	ScriptID    uuid.UUID `json:"script_id"`
	FromVersion int       `json:"from_version"`
	ToVersion   int       `json:"to_version"`
	FromSHA256  string    `json:"from_sha256"`
	ToSHA256    string    `json:"to_sha256"`
	Identical   bool      `json:"identical"`
	Additions   int       `json:"additions"`
	Deletions   int       `json:"deletions"`
	Diff        string    `json:"diff"`
}

// diffScriptVersions serves the unified diff computed on the server from version `against` to the path version.
// Each side is at most 256 KiB (the write limit), which bounds the input. Source needs write or approve: 403 else.
func (p *Plugin) diffScriptVersions(w http.ResponseWriter, r *http.Request) {
	scope, err := exactScope(r)
	if err == nil {
		err = p.authorize(r.Context(), cronhubReadPermission, scope)
	}
	if err == nil {
		var source bool
		if source, err = p.canViewScriptSource(r.Context(), scope); err == nil && !source {
			err = &module.PermissionError{Permission: "cronhub:write"}
		}
	}
	var id uuid.UUID
	var to, from int
	if err == nil {
		id, to, err = scriptPath(r)
	}
	if err == nil {
		vals := r.URL.Query()["against"]
		switch n, convErr := strconv.Atoi(strings.Join(vals, ",")); {
		case len(vals) == 0:
			err = invalidParam("against", apierr.FieldRequired, "against is required: the version number to compare from")
		case len(vals) != 1 || convErr != nil || n < 1:
			err = invalidParam("against", apierr.FieldInvalidFormat, "against must be a version number, given once")
		default:
			from = n
		}
	}
	if err == nil && p.deps.DB == nil {
		err = errUnavailable
	}
	// Diffing costs CPU and memory: at most diffSlots at once per process and one per actor; the rest are told to
	// retry (429 rate_limited with Retry-After).
	if err == nil {
		actor, _ := module.ActorFrom(r.Context())
		if release, ok := acquireDiff(actor.ID); ok {
			defer release()
		} else {
			err = apierr.RateLimited(1)
		}
	}
	var fromBody, toBody []byte
	var fromSum, toSum string
	if err == nil {
		const q = `SELECT v.content,encode(v.sha256,'hex') FROM cronhub.scripts s JOIN cronhub.script_versions v ON v.script_id=s.id
 WHERE s.scope_id=$1 AND s.id=$2 AND v.version_number=$3`
		if err = p.deps.DB.QueryRow(r.Context(), q, scope.ID, id, from).Scan(&fromBody, &fromSum); err == nil {
			err = p.deps.DB.QueryRow(r.Context(), q, scope.ID, id, to).Scan(&toBody, &toSum)
		}
	}
	if err != nil {
		controlError(w, r, err)
		return
	}
	d := scripts.Unified("v"+strconv.Itoa(from), "v"+strconv.Itoa(to), string(fromBody), string(toBody))
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, scriptDiffResponse{ScriptID: id, FromVersion: from, ToVersion: to, FromSHA256: fromSum, ToSHA256: toSum,
		Identical: d.Unified == "", Additions: d.Additions, Deletions: d.Deletions, Diff: d.Unified})
}
