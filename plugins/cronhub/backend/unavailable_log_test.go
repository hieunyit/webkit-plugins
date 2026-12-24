package backend

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The plugin's own 503 carries a Retry-After and is logged once a second with allowlisted keys; the 503
// plugin_unavailable of the Webkit host (concurrency or rate ceiling) is the host's and never gets here.
func TestUnavailableAnswerIsLoggedWithAllowlistedKeysAndRateLimited(t *testing.T) {
	var buf bytes.Buffer
	unavailableLog.Store(slog.New(slog.NewJSONHandler(&buf, nil)))
	unavailableLastLog.Store(0)
	unavailableSkipped.Store(0)
	t.Cleanup(func() { unavailableLog.Store(nil) })
	var last *httptest.ResponseRecorder
	for range 3 {
		last = httptest.NewRecorder()
		controlError(last, httptest.NewRequest(http.MethodPost, "/api/v1/cronhub/runners/secret-id/claim", nil), fmt.Errorf("%w: authz check: boom", errUnavailable))
	}
	if last.Code != http.StatusServiceUnavailable || last.Header().Get("Retry-After") != "1" {
		t.Fatalf("answer %d Retry-After %q", last.Code, last.Header().Get("Retry-After"))
	}
	lines := bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n"))
	if len(lines) != 1 {
		t.Fatalf("a storm must log once a second, got %d records: %s", len(lines), buf.String())
	}
	var rec map[string]any
	if err := json.Unmarshal(lines[0], &rec); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"time": true, "level": true, "msg": true, "reason": true, "method": true, "err": true, "count": true}
	for k := range rec {
		if !allowed[k] {
			t.Fatalf("log key %q is not allowlisted: %v", k, rec)
		}
	}
	if bytes.Contains(buf.Bytes(), []byte("secret-id")) || rec["reason"] != "dependency_unavailable" {
		t.Fatalf("record %v", rec)
	}
}
