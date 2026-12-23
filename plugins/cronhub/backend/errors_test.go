package backend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
		{governance.ErrSelfApproval, 409, "self_action_forbidden"},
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
