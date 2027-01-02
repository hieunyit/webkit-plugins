package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDetailHandlersWithPostgres(t *testing.T) {
	dsn := testdb.Reset(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seedPages(t, pool, pageScopeA, 3)
	seedPages(t, pool, pageScopeB, 2)
	p := &Plugin{}
	if err := p.Init(ctx, module.Deps{DB: pool, Authz: &mockAuthz{}, Pages: pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))}); err != nil {
		t.Fatal(err)
	}
	list := func(path string, scope uuid.UUID, kv ...string) []map[string]any {
		t.Helper()
		q := url.Values{"scope_id": {scope.String()}}
		for i := 0; i+1 < len(kv); i += 2 {
			q.Set(kv[i], kv[i+1])
		}
		rec := httptest.NewRecorder()
		p.listHandler(specFor(t, path))(rec, httptest.NewRequest(http.MethodGet, "/?"+q.Encode(), nil))
		var page pageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != 200 {
			t.Fatalf("%d %v %s", rec.Code, err, rec.Body.String())
		}
		return page.Items
	}
	get := func(what, id string, scope uuid.UUID, header ...string) *httptest.ResponseRecorder {
		t.Helper()
		sql := detailExecutionSQL
		if what == "job" {
			sql = detailJobSQL()
		}
		r := httptest.NewRequest(http.MethodGet, "/?scope_id="+scope.String(), nil)
		r.SetPathValue("id", id)
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		p.detailHandler(what, sql, what == "incident")(rec, r)
		return rec
	}

	// Job detail: the list item plus created_at and pause_reason, ETag "v<version>", If-None-Match answers 304.
	jobItem := list("jobs", pageScopeA, "q", "job-01")[0]
	jobID := jobItem["id"].(string)
	rec := get("job", jobID, pageScopeA)
	if rec.Code != 200 || rec.Header().Get("ETag") != `"v1"` {
		t.Fatalf("job detail: %d etag=%q %s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
	var job map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	for k, v := range jobItem {
		if k != "target_ids" && !reflect.DeepEqual(job[k], v) { // arguments is an object (B6)
			t.Errorf("detail %s = %v, list says %v", k, job[k], v)
		}
	}
	if _, ok := job["created_at"]; !ok || job["pause_reason"] != nil || job["paused_at"] != nil {
		t.Errorf("unpaused job: %v", job)
	}
	if rec := get("job", jobID, pageScopeA, "If-None-Match", `"v1"`); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("If-None-Match: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := pool.Exec(ctx, `UPDATE cronhub.jobs SET version=2,pause_requested_by=$2,pause_requested_at=now(),pause_reason='maintenance' WHERE id=$1`, jobID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	rec = get("job", jobID, pageScopeA, "If-None-Match", `"v1"`)
	if rec.Code != 200 || rec.Header().Get("ETag") != `"v2"` {
		t.Fatalf("after change: %d etag=%q", rec.Code, rec.Header().Get("ETag"))
	}
	job = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &job)
	if job["pause_reason"] != "maintenance" || job["paused_at"] == nil {
		t.Errorf("paused job: %v", job)
	}

	// Execution detail: targets with attempts, each attempt carrying the version cancel takes in If-Match.
	run := list("runs", pageScopeA, "job_id", jobID)[0]
	execID := run["id"].(string)
	rec = get("execution", execID, pageScopeA)
	if rec.Code != 200 || rec.Header().Get("ETag") != `"v1"` {
		t.Fatalf("execution detail: %d etag=%q %s", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
	var exec struct {
		RevisionID     string `json:"revision_id"`
		RevisionNumber *int64 `json:"revision_number"`
		Targets        []struct {
			RunnerID   string `json:"runner_id"`
			RunnerName string `json:"runner_name"`
			Attempts   []struct {
				ID      string `json:"id"`
				Status  string `json:"status"`
				Version int    `json:"version"`
			} `json:"attempts"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &exec); err != nil {
		t.Fatal(err)
	}
	if len(exec.Targets) != 1 || len(exec.Targets[0].Attempts) != 1 || exec.Targets[0].RunnerID != run["runner_id"] ||
		exec.Targets[0].Attempts[0].ID != run["attempt_id"] || exec.Targets[0].Attempts[0].Status != "queued" || exec.Targets[0].Attempts[0].Version != 1 {
		t.Fatalf("execution body: %s", rec.Body.String())
	}
	// revision_number is the number of the revision the execution references, not a count or a guess.
	var wantNumber int64
	if err := pool.QueryRow(ctx, `SELECT revision_number FROM cronhub.job_revisions WHERE id=$1`, exec.RevisionID).Scan(&wantNumber); err != nil {
		t.Fatal(err)
	}
	if exec.RevisionNumber == nil || *exec.RevisionNumber != wantNumber || wantNumber < 1 {
		t.Fatalf("revision_number = %v, revision %s is number %d: %s", exec.RevisionNumber, exec.RevisionID, wantNumber, rec.Body.String())
	}
	if _, err := pool.Exec(ctx, `UPDATE cronhub.execution_attempts SET version=version+1 WHERE id=$1`, run["attempt_id"]); err != nil {
		t.Fatal(err)
	}
	if rec := get("execution", execID, pageScopeA, "If-None-Match", `"v1"`); rec.Code != 200 || rec.Header().Get("ETag") != `"v2"` {
		t.Fatalf("execution ETag after an attempt change: %d %q", rec.Code, rec.Header().Get("ETag"))
	}

	// Scope isolation and bad input: another scope's record, a missing id and a malformed id.
	otherJob := list("jobs", pageScopeB)[0]["id"].(string)
	otherExec := list("runs", pageScopeB)[0]["id"].(string)
	decodeProblem(t, get("job", otherJob, pageScopeA), 404, "not_found")
	decodeProblem(t, get("execution", otherExec, pageScopeA), 404, "not_found")
	decodeProblem(t, get("job", uuid.NewString(), pageScopeA), 404, "not_found")
	decodeProblem(t, get("execution", uuid.NewString(), pageScopeA), 404, "not_found")
	decodeProblem(t, get("job", "nope", pageScopeA), 400, "invalid_request")
	decodeProblem(t, get("execution", jobID, pageScopeA), 404, "not_found") // a job id is not an execution id
	if get("job", otherJob, pageScopeB).Code != 200 || get("execution", otherExec, pageScopeB).Code != 200 {
		t.Fatal("scope B cannot read its own records")
	}

	// Authorization is checked before the database: denied is 403, an Authz failure 503.
	denied := &Plugin{deps: module.Deps{Authz: &mockAuthz{err: &module.PermissionError{Permission: "cronhub:read"}}, DB: pool}}
	r := httptest.NewRequest(http.MethodGet, "/?scope_id="+pageScopeA.String(), nil)
	r.SetPathValue("id", jobID)
	w := httptest.NewRecorder()
	denied.detailHandler("job", detailJobSQL(), false)(w, r)
	decodeProblem(t, w, 403, "permission_denied")
	w = httptest.NewRecorder()
	denied.detailHandler("job", detailJobSQL(), false)(w, httptest.NewRequest(http.MethodGet, "/", nil))
	decodeProblem(t, w, 422, "validation_failed")
}
