package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	pageScopeA = uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1")
	pageScopeB = uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb2")
)

type pageResponse struct {
	Items         []map[string]any `json:"items"`
	NextPageToken string           `json:"next_page_token"`
	TotalSize     *int64           `json:"total_size"`
}

// seedPages inserts, per scope, n runners (4 advertised tasks each), n published jobs and 2 runs per job. Jobs and
// executions share created_at values in groups of three so the tie-breaker decides the order.
func seedPages(t *testing.T, pool *pgxpool.Pool, scope uuid.UUID, n int) {
	t.Helper()
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC)
	author, reviewer := uuid.New(), uuid.New()
	for i := 0; i < n; i++ {
		runner, job, rev := uuid.New(), uuid.New(), uuid.New()
		at := base.Add(time.Duration(i/3) * time.Minute)
		// Runner names repeat across the two scopes and tie nowhere inside one scope.
		exec(`INSERT INTO cronhub.runners(id,scope_id,name,env,last_seen_at) VALUES($1,$2,$3,'test',NULL)`, runner, scope, fmt.Sprintf("page-runner-%02d", i))
		catalog := []map[string]string{}
		for k := 0; k < 4; k++ {
			catalog = append(catalog, map[string]string{"task_id": fmt.Sprintf("task-%d", k), "task_version": "1", "policy_id": "std", "policy_version": fmt.Sprint(k % 2)})
		}
		data, _ := json.Marshal(catalog)
		exec(`INSERT INTO cronhub.runner_bindings(runner_id,service_account_id,catalog,generation) VALUES($1,$2,$3,1)`, runner, uuid.New(), data)
		exec(`INSERT INTO cronhub.jobs(id,scope_id,env,slug,created_by,created_at,create_reason) VALUES($1,$2,'test',$3,$4,$5,'seed')`, job, scope, fmt.Sprintf("job-%02d", i), author, at)
		exec(`INSERT INTO cronhub.job_revisions(id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,mode,target_mode,target_ids,created_by,created_at,create_reason)
 VALUES($1,$2,1,'demo','1','std','1','manual','pinned',$3,$4,$5,'seed')`, rev, job, []uuid.UUID{runner}, author, at)
		exec(`INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,$4,'seed')`, job, rev, author, at)
		exec(`INSERT INTO cronhub.job_approvals VALUES($1,$2,$3,'approve',$4,$5,'seed')`, job, rev, author, reviewer, at)
		exec(`INSERT INTO cronhub.job_publications VALUES($1,$2,'approve',$3,$4,'seed')`, job, rev, reviewer, at)
		exec(`UPDATE cronhub.jobs SET active_revision_id=$1 WHERE id=$2`, rev, job)
		for k := 0; k < 2; k++ {
			execution, target, attempt := uuid.New(), uuid.New(), uuid.New()
			exec(`INSERT INTO cronhub.job_executions(id,scope_id,env,job_id,revision_id,trigger_kind,actor_id,idempotency_key,created_at) VALUES($1,$2,'test',$3,$4,'manual',$5,$6,$7)`,
				execution, scope, job, rev, author, uuid.New(), at)
			exec(`INSERT INTO cronhub.execution_targets VALUES($1,$2,$3,$4,$5,$6,'test',$7)`, target, execution, job, runner, fmt.Sprintf("page-runner-%02d", i), scope, rev)
			exec(`INSERT INTO cronhub.execution_attempts(id,target_id,runner_id,attempt_no,status) VALUES($1,$2,$3,1,'queued')`, attempt, target, runner)
		}
	}
}

func TestListPaginationWithPostgres(t *testing.T) {
	dsn := testdb.Reset(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seedPages(t, pool, pageScopeA, 7)
	seedPages(t, pool, pageScopeB, 3)

	p := &Plugin{}
	if err := p.Init(ctx, module.Deps{DB: pool, Authz: &mockAuthz{}, Pages: pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))}); err != nil {
		t.Fatal(err)
	}
	get := func(path string, query url.Values) (*httptest.ResponseRecorder, pageResponse) {
		t.Helper()
		var handler http.HandlerFunc
		for _, spec := range listSpecs {
			if spec.path == path {
				handler = p.listHandler(spec)
			}
		}
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, "/?"+query.Encode(), nil))
		var page pageResponse
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
				t.Fatalf("%s: %v: %s", path, err, rec.Body.String())
			}
		}
		return rec, page
	}
	scopeQuery := func(scope uuid.UUID, kv ...string) url.Values {
		q := url.Values{"scope_id": {scope.String()}}
		for i := 0; i+1 < len(kv); i += 2 {
			q.Set(kv[i], kv[i+1])
		}
		return q
	}
	// identity of one item, used to compare walks across pages.
	ident := func(path string, item map[string]any) string {
		switch path {
		case "runs":
			return item["attempt_id"].(string)
		case "catalog":
			return fmt.Sprint(item["runner_id"], item["task_id"], item["task_version"], item["policy_id"], item["policy_version"])
		}
		return item["id"].(string)
	}

	for _, tc := range []struct {
		path string
		a, b int // rows in scope A and B
		size int
	}{{"jobs", 7, 3, 3}, {"runs", 14, 6, 5}, {"runners", 7, 3, 3}, {"catalog", 28, 12, 10}} {
		t.Run(tc.path, func(t *testing.T) {
			// No params: the first page, in the same JSON shape as before (items) plus next_page_token.
			rec, first := get(tc.path, scopeQuery(pageScopeA))
			if rec.Code != 200 || len(first.Items) != tc.a || first.NextPageToken != "" {
				t.Fatalf("default page = %d items, token %q, status %d: %s", len(first.Items), first.NextPageToken, rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Fatalf("Content-Type = %q", ct)
			}

			// Walk page by page: first page, next token, last page without a token; no duplicates, same order.
			var walked []string
			token, pages := "", 0
			for {
				q := scopeQuery(pageScopeA, "page_size", fmt.Sprint(tc.size))
				if token != "" {
					q.Set("page_token", token)
				}
				rec, page := get(tc.path, q)
				if rec.Code != 200 {
					t.Fatalf("page %d: %d %s", pages, rec.Code, rec.Body.String())
				}
				pages++
				if len(page.Items) > tc.size {
					t.Fatalf("page %d has %d items, page_size %d", pages, len(page.Items), tc.size)
				}
				for _, it := range page.Items {
					walked = append(walked, ident(tc.path, it))
				}
				if page.NextPageToken == "" {
					break
				}
				if len(page.Items) != tc.size {
					t.Fatalf("a non-last page must be full: %d of %d", len(page.Items), tc.size)
				}
				token = page.NextPageToken
			}
			if want := (tc.a + tc.size - 1) / tc.size; pages != want {
				t.Fatalf("pages = %d, want %d", pages, want)
			}
			var all []string
			for _, it := range first.Items {
				all = append(all, ident(tc.path, it))
			}
			if !slices.Equal(walked, all) {
				t.Fatalf("paged walk differs from the single page:\n%v\n%v", walked, all)
			}
			seen := map[string]bool{}
			for _, id := range walked {
				if seen[id] {
					t.Fatalf("duplicate item %s across pages", id)
				}
				seen[id] = true
			}

			// include_total is opt-in.
			if _, page := get(tc.path, scopeQuery(pageScopeA, "page_size", "2")); page.TotalSize != nil {
				t.Fatal("total_size without include_total")
			}
			if _, page := get(tc.path, scopeQuery(pageScopeA, "page_size", "2", "include_total", "true")); page.TotalSize == nil || *page.TotalSize != int64(tc.a) {
				t.Fatalf("total_size = %v, want %d", page.TotalSize, tc.a)
			}

			// A tampered token is rejected (400 invalid_request), never silently restarted.
			_, page := get(tc.path, scopeQuery(pageScopeA, "page_size", "1"))
			for _, bad := range []string{page.NextPageToken + "x", "x" + page.NextPageToken, "not-a-token"} {
				decodeProblem(t, firstRecorder(get(tc.path, scopeQuery(pageScopeA, "page_token", bad))), 400, "invalid_request")
			}

			// Scope isolation: a token minted for scope A is refused for scope B, and B only lists its own rows.
			decodeProblem(t, firstRecorder(get(tc.path, scopeQuery(pageScopeB, "page_token", page.NextPageToken))), 400, "invalid_request")
			_, other := get(tc.path, scopeQuery(pageScopeB))
			if len(other.Items) != tc.b {
				t.Fatalf("scope B has %d items, want %d", len(other.Items), tc.b)
			}
			for _, it := range other.Items {
				if seen[ident(tc.path, it)] {
					t.Fatalf("scope B item %s also in scope A", ident(tc.path, it))
				}
			}

			// Bad paging parameters are 400/422 problems; unsupported ones too.
			decodeProblem(t, firstRecorder(get(tc.path, scopeQuery(pageScopeA, "page_size", "0"))), 400, "invalid_request")
			decodeProblem(t, firstRecorder(get(tc.path, scopeQuery(pageScopeA, "order_by", "slug"))), 400, "invalid_request")
			// page_size above the maximum is clamped, not an error.
			if rec, page := get(tc.path, scopeQuery(pageScopeA, "page_size", "100000")); rec.Code != 200 || len(page.Items) != tc.a {
				t.Fatalf("clamped page_size: %d, %d items", rec.Code, len(page.Items))
			}
		})
	}
}

func firstRecorder(rec *httptest.ResponseRecorder, _ pageResponse) *httptest.ResponseRecorder {
	return rec
}

// Lists are served beyond the former hard LIMIT 500, across pages of the maximum size.
func TestListPaginationBeyondFormerLimit(t *testing.T) {
	dsn := testdb.Reset(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `INSERT INTO cronhub.runners(id,scope_id,name,env)
 SELECT gen_random_uuid(),$1,'bulk-'||lpad(g::text,4,'0'),'test' FROM generate_series(1,520) g`, pageScopeA); err != nil {
		t.Fatal(err)
	}
	p := &Plugin{}
	if err := p.Init(ctx, module.Deps{DB: pool, Authz: &mockAuthz{}, Pages: pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))}); err != nil {
		t.Fatal(err)
	}
	var handler http.HandlerFunc
	for _, spec := range listSpecs {
		if spec.path == "runners" {
			handler = p.listHandler(spec)
		}
	}
	total, token := 0, ""
	for {
		q := url.Values{"scope_id": {pageScopeA.String()}, "page_size": {"200"}, "page_token": {token}}
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, "/?"+q.Encode(), nil))
		var page pageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != 200 {
			t.Fatalf("%d %v %s", rec.Code, err, rec.Body.String())
		}
		total += len(page.Items)
		if token = page.NextPageToken; token == "" {
			break
		}
	}
	if total != 520 {
		t.Fatalf("listed %d runners, want 520", total)
	}
}
