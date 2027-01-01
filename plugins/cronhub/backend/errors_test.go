package backend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Every domain error maps to a stable problem+json code with the status the endpoints always had.
func TestControlErrorProblemMapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{errInput, 400, "invalid_request"},
		{ledger.ErrInvalid, 400, "invalid_request"},
		{governance.ErrInvalid, 400, "invalid_request"},
		{errUnavailable, 503, "unavailable"},
		{fmt.Errorf("%w: authz check", errUnavailable), 503, "unavailable"},
		{fmt.Errorf("%w: waiting for a transaction slot: %w", errUnavailable, context.DeadlineExceeded), 503, "unavailable"},
		{module.ErrReauthenticationRequired, 403, "reauthentication_required"},
		{module.ErrPermissionDenied, 403, "permission_denied"},
		{&module.PermissionError{Permission: "cronhub:run"}, 403, "permission_denied"},
		{pgx.ErrNoRows, 404, "not_found"},
		{ledger.ErrNotFound, 404, "not_found"},
		{governance.ErrNotFound, 404, "not_found"},
		{governance.ErrPreconditionRequired, 428, "if_match_required"},
		{governance.ErrStaleVersion, 412, "etag_mismatch"},
		{errIdempotencyReused, 422, "idempotency_key_reused"},
		{ledger.ErrConflict, 409, "invalid_state_transition"},
		{ledger.ErrTransition, 409, "invalid_state_transition"},
		{governance.ErrConflict, 409, "invalid_state_transition"},
		{&pgconn.PgError{Code: "23505"}, 409, "already_exists"},
		{&pgconn.PgError{Code: "40001"}, 409, "invalid_state_transition"},
		{errors.New("pg: secret connection string"), 500, "internal"},
	}
	for _, tc := range cases {
		t.Run(tc.code+"/"+tc.err.Error(), func(t *testing.T) {
			rec := httptest.NewRecorder()
			controlError(rec, httptest.NewRequest(http.MethodGet, "/", nil), tc.err)
			decodeProblem(t, rec, tc.status, tc.code)
		})
	}
}

// A request the browser aborted is answered 499, not 500 (a 5xx is logged at ERROR by the host); a cancellation that does
// not come from the request context keeps the ordinary mapping.
func TestControlErrorClientClosedRequest(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	cases := []struct {
		name   string
		ctx    context.Context
		err    error
		status int
		code   string
	}{
		{"canceled", cancelled, fmt.Errorf("begin: %w", context.Canceled), 499, "client_closed_request"},
		{"canceled inside pgx", cancelled, fmt.Errorf("query: %w", &pgconn.PgError{Code: "57014", Message: "x"}), 503, "unavailable"},
		{"canceled, request alive", context.Background(), context.Canceled, 500, "internal"},
		{"deadline", context.Background(), context.DeadlineExceeded, 503, "unavailable"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPatch, "/api/v1/cronhub/settings", nil).WithContext(c.ctx)
			rec := httptest.NewRecorder()
			controlError(rec, req, c.err)
			if rec.Code != c.status || !strings.Contains(rec.Body.String(), `"code":"`+c.code+`"`) {
				t.Fatalf("status %d body %s, want %d %s", rec.Code, rec.Body.String(), c.status, c.code)
			}
		})
	}
}
