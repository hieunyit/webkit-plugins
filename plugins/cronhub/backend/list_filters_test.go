package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/jackc/pgx/v5/pgxpool"
)

func specFor(t *testing.T, path string) listSpec {
	t.Helper()
	for _, spec := range listSpecs {
		if spec.path == path {
			return spec
		}
	}
	t.Fatalf("no list %s", path)
	return listSpec{}
}

// Filter values are checked before any query: 422 validation_failed, one errors[].parameter per bad filter.
func TestListFilterValidation(t *testing.T) {
	const scope = "11111111-1111-4111-8111-111111111111"
	cases := []struct {
		path, query string
		params      []string // expected errors[].parameter
	}{
		{"jobs", "latest_state=nope", []string{"latest_state"}},
		{"jobs", "mode=local,bogus&env=Prod", []string{"env", "mode"}},
		{"jobs", "q=a", []string{"q"}},
		{"jobs", "mode=local&mode=central", []string{"mode"}},
		{"runs", "status=queued,running&trigger_kind=manual&job_id=" + scope, nil},
		{"runs", "status=done&runner_id=nope&job_id=AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA", []string{"job_id", "runner_id", "status"}},
		{"runs", "created_at_after=yesterday&created_at_before=2026-01-01T00:00:00Z", []string{"created_at_after"}},
		{"runners", "enabled=maybe&revoked=1", []string{"enabled", "revoked"}},
		{"runners", "enabled=true,false", []string{"enabled"}},
		{"runners", "q=" + strings.Repeat("x", 129), []string{"q"}},
	}
	for _, tc := range cases {
		t.Run(tc.path+"/"+tc.query, func(t *testing.T) {
			vals, _ := url.ParseQuery(tc.query)
			err := specFor(t, tc.path).validateFilters(vals)
			if tc.params == nil {
				if err != nil {
					t.Fatalf("unexpected %v", err)
				}
				return
			}
			rec := httptest.NewRecorder()
			controlError(rec, httptest.NewRequest(http.MethodGet, "/", nil), err)
			p := decodeProblem(t, rec, 422, "validation_failed")
			var got []string
			for _, e := range p.Errors {
				got = append(got, e.Parameter)
			}
			if !slices.Equal(got, tc.params) {
				t.Fatalf("parameters = %v, want %v", got, tc.params)
			}
		})
	}
}

func TestListFiltersWithPostgres(t *testing.T) {
	dsn := testdb.Reset(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seedPages(t, pool, pageScopeA, 7)
	seedPages(t, pool, pageScopeB, 3)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	// Vary scope A: central jobs 00-01, prod runners 00-02, a revoked and a disabled runner, two succeeded attempts,
	// one scheduled execution, and a job whose revision was only submitted.
	exec(`UPDATE cronhub.job_revisions SET mode='central',schedule='* * * * *',timezone='UTC' WHERE job_id IN (SELECT id FROM cronhub.jobs WHERE scope_id=$1 AND slug IN ('job-00','job-01'))`, pageScopeA)
	exec(`UPDATE cronhub.runners SET env='prod' WHERE scope_id=$1 AND name IN ('page-runner-00','page-runner-01','page-runner-02')`, pageScopeA)
	exec(`UPDATE cronhub.runner_bindings SET revoked_at=now() WHERE runner_id=(SELECT id FROM cronhub.runners WHERE scope_id=$1 AND name='page-runner-03')`, pageScopeA)
	exec(`UPDATE cronhub.runner_bindings SET disabled_at=now() WHERE runner_id=(SELECT id FROM cronhub.runners WHERE scope_id=$1 AND name='page-runner-04')`, pageScopeA)
	exec(`UPDATE cronhub.execution_attempts SET status='succeeded',finished_at=now() WHERE id IN
 (SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1 AND t.runner_name IN ('page-runner-00','page-runner-06') ORDER BY a.id LIMIT 3)`, pageScopeA)
	exec(`UPDATE cronhub.job_executions SET trigger_kind='schedule',scheduled_for_utc=created_at,actor_id=NULL,idempotency_key=NULL
 WHERE id=(SELECT e.id FROM cronhub.job_executions e WHERE e.scope_id=$1 ORDER BY e.id LIMIT 1)`, pageScopeA)
	extraJob, extraRev, author := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO cronhub.jobs(id,scope_id,env,slug,created_by,created_at,create_reason) VALUES($1,$2,'prod','nightly-backup',$3,now(),'seed')`, extraJob, pageScopeA, author)
	exec(`INSERT INTO cronhub.job_revisions(id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,mode,target_mode,target_ids,created_by,created_at,create_reason)
 VALUES($1,$2,1,'demo','1','std','1','manual','pinned',$3,$4,now(),'seed')`, extraRev, extraJob, []uuid.UUID{uuid.New()}, author)
	exec(`INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,now(),'seed')`, extraJob, extraRev, author)

	p := &Plugin{}
	if err := p.Init(ctx, module.Deps{DB: pool, Authz: &mockAuthz{}, Pages: pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))}); err != nil {
		t.Fatal(err)
	}
	get := func(path string, scope uuid.UUID, kv ...string) (*httptest.ResponseRecorder, pageResponse) {
		t.Helper()
		q := url.Values{"scope_id": {scope.String()}}
		for i := 0; i+1 < len(kv); i += 2 {
			q.Set(kv[i], kv[i+1])
		}
		rec := httptest.NewRecorder()
		p.listHandler(specFor(t, path))(rec, httptest.NewRequest(http.MethodGet, "/?"+q.Encode(), nil))
		var page pageResponse
		if rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
		}
		return rec, page
	}
	count := func(path string, scope uuid.UUID, kv ...string) int {
		t.Helper()
		rec, page := get(path, scope, append(kv, "page_size", "200")...)
		if rec.Code != 200 {
			t.Fatalf("%s %v: %d %s", path, kv, rec.Code, rec.Body.String())
		}
		return len(page.Items)
	}
	for _, tc := range []struct {
		path string
		kv   []string
		want int
	}{
		{"jobs", nil, 8},
		{"jobs", []string{"latest_state", "submitted"}, 1},
		{"jobs", []string{"latest_state", "published"}, 7},
		{"jobs", []string{"latest_state", "submitted,approved"}, 1},
		{"jobs", []string{"mode", "central"}, 2},
		{"jobs", []string{"mode", "central,manual"}, 8},
		{"jobs", []string{"env", "prod"}, 1},
		{"jobs", []string{"env", "test", "mode", "manual"}, 5},
		{"jobs", []string{"q", "job-0"}, 7},
		{"jobs", []string{"q", "BACKUP"}, 1},
		{"jobs", []string{"q", "%%"}, 0}, // LIKE wildcards are escaped
		{"runs", nil, 14},
		{"runs", []string{"status", "succeeded"}, 3},
		{"runs", []string{"status", "queued"}, 11},
		{"runs", []string{"status", "queued,succeeded"}, 14},
		{"runs", []string{"trigger_kind", "schedule"}, 1},
		{"runs", []string{"trigger_kind", "manual"}, 13},
		{"runs", []string{"created_at_after", "2026-01-01T00:01:00Z"}, 8},
		{"runs", []string{"created_at_before", "2026-01-01T00:01:00Z"}, 6},
		{"runs", []string{"created_at_after", "2026-01-01T00:01:00Z", "created_at_before", "2026-01-01T00:02:00Z"}, 6},
		{"runners", nil, 7},
		{"runners", []string{"enabled", "true"}, 5},
		{"runners", []string{"enabled", "false"}, 2},
		{"runners", []string{"revoked", "true"}, 1},
		{"runners", []string{"env", "prod"}, 3},
		{"runners", []string{"env", "prod", "enabled", "true"}, 3},
		{"runners", []string{"q", "runner-06"}, 1},
	} {
		if got := count(tc.path, pageScopeA, tc.kv...); got != tc.want {
			t.Errorf("%s %v = %d rows, want %d", tc.path, tc.kv, got, tc.want)
		}
	}

	// id-valued filters: a job, a runner, and a runner of the other scope.
	_, jobs := get("jobs", pageScopeA, "q", "job-02")
	jobID := jobs.Items[0]["id"].(string)
	if got := count("runs", pageScopeA, "job_id", jobID); got != 2 {
		t.Errorf("runs by job_id = %d, want 2", got)
	}
	_, runners := get("runners", pageScopeA, "q", "runner-02")
	runnerID := runners.Items[0]["id"].(string)
	if got := count("runs", pageScopeA, "runner_id", runnerID, "status", "queued"); got != 2 {
		t.Errorf("runs by runner_id = %d, want 2", got)
	}
	_, foreign := get("runners", pageScopeB, "q", "runner-01")
	foreignRunner := foreign.Items[0]["id"].(string)
	_, foreignJobs := get("jobs", pageScopeB, "q", "job-01")
	if n := count("runs", pageScopeA, "runner_id", foreignRunner); n != 0 {
		t.Errorf("another scope's runner matched %d rows in scope A", n)
	}
	if n := count("runs", pageScopeA, "job_id", foreignJobs.Items[0]["id"].(string)); n != 0 {
		t.Errorf("another scope's job matched %d rows in scope A", n)
	}
	if n := count("runs", pageScopeB, "runner_id", foreignRunner); n != 2 {
		t.Errorf("own runner in scope B = %d rows, want 2", n)
	}
	// Filters never widen the scope: scope B sees only its own rows whatever the filter.
	if n := count("jobs", pageScopeB, "mode", "central"); n != 0 {
		t.Errorf("scope B central jobs = %d", n)
	}
	if n := count("runners", pageScopeB, "env", "prod"); n != 0 {
		t.Errorf("scope B prod runners = %d", n)
	}

	// Filter + paging: the walk equals the filtered set, include_total counts the filtered set, and the token is
	// bound to the filters.
	var walked []string
	token := ""
	for pages := 0; ; pages++ {
		kv := []string{"status", "queued", "page_size", "4", "include_total", "true"}
		if token != "" {
			kv = append(kv, "page_token", token)
		}
		rec, page := get("runs", pageScopeA, kv...)
		if rec.Code != 200 || page.TotalSize == nil || *page.TotalSize != 11 {
			t.Fatalf("filtered page %d: %d total=%v %s", pages, rec.Code, page.TotalSize, rec.Body.String())
		}
		for _, it := range page.Items {
			walked = append(walked, it["attempt_id"].(string))
			if it["status"] != "queued" {
				t.Fatalf("status filter leaked %v", it["status"])
			}
		}
		if token = page.NextPageToken; token == "" {
			break
		}
		if pages > 5 {
			t.Fatal("too many pages")
		}
	}
	if len(walked) != 11 || len(slices.Compact(slices.Sorted(slices.Values(walked)))) != 11 {
		t.Fatalf("filtered walk = %d items (%v)", len(walked), walked)
	}
	_, first := get("runs", pageScopeA, "status", "queued", "page_size", "4")
	for _, other := range [][]string{{"status", "succeeded"}, {"status", "queued", "trigger_kind", "manual"}, nil} {
		kv := append([]string{"page_size", "4", "page_token", first.NextPageToken}, other...)
		decodeProblem(t, firstRecorder(get("runs", pageScopeA, kv...)), 400, "invalid_request")
	}
	_, firstJobs := get("jobs", pageScopeA, "mode", "manual", "page_size", "2")
	decodeProblem(t, firstRecorder(get("jobs", pageScopeA, "mode", "central", "page_size", "2", "page_token", firstJobs.NextPageToken)), 400, "invalid_request")
	// The same filters (in any parameter order) keep the token valid.
	if rec, _ := get("runs", pageScopeA, "page_size", "4", "status", "queued", "page_token", first.NextPageToken); rec.Code != 200 {
		t.Fatalf("same filters, token refused: %d %s", rec.Code, rec.Body.String())
	}

	// Validation and unsupported parameters.
	decodeProblem(t, firstRecorder(get("runs", pageScopeA, "status", "bogus")), 422, "validation_failed")
	decodeProblem(t, firstRecorder(get("runners", pageScopeA, "enabled", "maybe")), 422, "validation_failed")
	decodeProblem(t, firstRecorder(get("jobs", pageScopeA, "slug", "job-01")), 400, "invalid_request")
	decodeProblem(t, firstRecorder(get("runs", pageScopeA, "created_at", "2026-01-01T00:00:00Z")), 400, "invalid_request")
	decodeProblem(t, firstRecorder(get("catalog", pageScopeA, "status", "queued")), 400, "invalid_request")
}
