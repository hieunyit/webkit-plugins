package backend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5/pgxpool"
)

// permissionAuthz grants every permission on the workspace except the denied ones.
type permissionAuthz struct {
	module.Authz
	workspace uuid.UUID
	denied    map[string]bool
	checked   []string
}

func (a *permissionAuthz) Check(_ context.Context, perm string, scope *module.ScopeRef) error {
	a.checked = append(a.checked, perm)
	if a.denied[perm] || scope == nil || scope.ID != a.workspace {
		return &module.PermissionError{Permission: perm}
	}
	return nil
}

func TestDownloadLogWithPostgres(t *testing.T) {
	dsn := testdb.Reset(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seedPages(t, pool, pageScopeA, 1)
	seedPages(t, pool, pageScopeB, 1)
	attemptOf := func(scope uuid.UUID) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1 ORDER BY a.id LIMIT 1`, scope).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := attemptOf(pageScopeA), attemptOf(pageScopeB)
	// A has a final result; a second attempt of the same scope only has chunks (still running).
	if _, err := pool.Exec(ctx, `INSERT INTO cronhub.attempt_results(attempt_id,source_id,status,fingerprint,exit_code,output,truncated) VALUES($1,$2,'succeeded','\x00',0,$3,true)`, a, uuid.New(), "line one\nline two\n"); err != nil {
		t.Fatal(err)
	}
	var running uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1 AND a.id<>$2 LIMIT 1`, pageScopeA, a).Scan(&running); err != nil {
		t.Fatal(err)
	}
	for i, chunk := range []string{"part-0 ", "part-1"} {
		if _, err := pool.Exec(ctx, `INSERT INTO cronhub.attempt_log_chunks(attempt_id,event_id,seq,output) VALUES($1,$2,$3,$4)`, running, uuid.New(), i, chunk); err != nil {
			t.Fatal(err)
		}
	}

	audit := &testControlAudit{}
	newPlugin := func(authz module.Authz) *Plugin {
		return &Plugin{deps: module.Deps{DB: pool, Authz: authz, Tx: testControlTx{pool}, Audit: audit}}
	}
	call := func(p *Plugin, scope, attempt uuid.UUID) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/?scope_id="+scope.String(), nil)
		r.SetPathValue("id", attempt.String())
		w := httptest.NewRecorder()
		p.downloadLog(w, r)
		return w
	}

	authz := &permissionAuthz{workspace: pageScopeA, denied: map[string]bool{}}
	w := call(newPlugin(authz), pageScopeA, a)
	if w.Code != 200 || w.Body.String() != "line one\nline two\n" {
		t.Fatalf("download = %d %q", w.Code, w.Body.String())
	}
	h := w.Header()
	if h.Get("Content-Disposition") != `attachment; filename="attempt-`+a.String()+`.log"` || h.Get("Content-Type") != "text/plain; charset=utf-8" ||
		h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Log-Truncated") != "true" ||
		h.Get("Content-Length") != strconv.Itoa(len("line one\nline two\n")) {
		t.Fatalf("headers: %v", h)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(audit.entries))
	}
	if e := audit.entries[0]; e.Action != "cronhub.download_log" || e.TargetID != a || e.Scope == nil || e.Scope.ID != pageScopeA || e.Changes["bytes"] != len("line one\nline two\n") || e.Changes["truncated"] != true {
		t.Fatalf("audit entry %+v", e)
	}
	// Both permissions are required, on the exact workspace, on every request.
	if len(authz.checked) != 2 || authz.checked[0] != "cronhub:download" || authz.checked[1] != "cronhub:logs" {
		t.Fatalf("checked %v, want download then logs", authz.checked)
	}
	// Still running: the chunks received so far, in order.
	if w := call(newPlugin(authz), pageScopeA, running); w.Code != 200 || w.Body.String() != "part-0 part-1" || w.Header().Get("X-Log-Truncated") != "" {
		t.Fatalf("chunk download = %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	// A running attempt that used the whole chunk quota (64 KiB) has lost output: the download says so.
	if _, err := pool.Exec(ctx, `INSERT INTO cronhub.attempt_log_chunks(attempt_id,event_id,seq,output) VALUES($1,$2,2,$3)`, running, uuid.New(), strings.Repeat("x", 65536-len("part-0 part-1"))); err != nil {
		t.Fatal(err)
	}
	if w := call(newPlugin(authz), pageScopeA, running); w.Code != 200 || w.Body.Len() != 65536 || w.Header().Get("X-Log-Truncated") != "true" {
		t.Fatalf("full-quota download = %d %d bytes %v", w.Code, w.Body.Len(), w.Header())
	}
	if _, err := pool.Exec(ctx, `DELETE FROM cronhub.attempt_log_chunks WHERE attempt_id=$1 AND seq=2`, running); err != nil {
		t.Fatal(err)
	}
	for _, perm := range []string{"cronhub:download", "cronhub:logs"} {
		before := len(audit.entries)
		denied := &permissionAuthz{workspace: pageScopeA, denied: map[string]bool{perm: true}}
		if w := call(newPlugin(denied), pageScopeA, a); w.Code != http.StatusForbidden || w.Body.Len() == 0 || w.Header().Get("Content-Disposition") != "" || len(audit.entries) != before {
			t.Fatalf("without %s: %d %q (audit %d)", perm, w.Code, w.Body.String(), len(audit.entries)-before)
		}
	}
	// Another workspace's permission and another workspace's attempt never download.
	before := len(audit.entries)
	if w := call(newPlugin(&permissionAuthz{workspace: pageScopeB}), pageScopeA, a); w.Code != http.StatusForbidden {
		t.Fatalf("other workspace grant = %d", w.Code)
	}
	if w := call(newPlugin(&permissionAuthz{workspace: pageScopeA}), pageScopeA, b); w.Code != http.StatusNotFound {
		t.Fatalf("attempt of another workspace = %d, want 404", w.Code)
	}
	if w := call(newPlugin(&permissionAuthz{workspace: pageScopeA}), pageScopeA, uuid.New()); w.Code != http.StatusNotFound {
		t.Fatalf("unknown attempt = %d, want 404", w.Code)
	}
	if len(audit.entries) != before {
		t.Fatal("a refused download left an audit entry")
	}
	// No audit, no log: a failing audit rolls the read back and nothing is sent.
	audit.fail = true
	if w := call(newPlugin(&permissionAuthz{workspace: pageScopeA}), pageScopeA, a); w.Code != http.StatusServiceUnavailable || w.Header().Get("Content-Disposition") != "" {
		t.Fatalf("audit failure = %d %q", w.Code, w.Body.String())
	}
	audit.fail = false
	// Missing dependencies and a malformed request are not a 200 either.
	if w := call(&Plugin{deps: module.Deps{DB: pool, Authz: &permissionAuthz{workspace: pageScopeA}}}, pageScopeA, a); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no audit dependency = %d, want 503", w.Code)
	}
	r := httptest.NewRequest(http.MethodGet, "/?scope_id=x", nil)
	r.SetPathValue("id", a.String())
	w = httptest.NewRecorder()
	newPlugin(authz).downloadLog(w, r)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad scope_id = %d, want 422", w.Code)
	}
}
