package backend

import (
	"errors"
	"net/http"

	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/httpx"
	"github.com/hieunyit/webkit/go/platform/validate"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// codeIdempotencyConflict keeps the historical 409 for an Idempotency-Key replayed with another request body
// (the core idempotency_key_reused code is 422, which would change this endpoint's status contract).
const codeIdempotencyConflict = "idempotency_key_conflict"

func init() {
	apierr.Register(codeIdempotencyConflict, http.StatusConflict, "Idempotency key reused with a different request")
}

// errIdempotencyReused marks an Idempotency-Key replayed with a different request fingerprint.
var errIdempotencyReused = errors.New("idempotency key reused with a different request")

// controlError answers err as application/problem+json (docs/guides/module-authoring.md, "Lỗi"): every
// CronHub failure carries a stable `code`, and validation failures carry `errors[].pointer` / `.parameter`.
// Status codes: 400 malformed, 403 denied, 404 missing or outside scope, 409 state conflict (self_action_forbidden), 412 stale
// version, 422 field validation, 428 If-Match missing, 503 dependency unavailable, 500 anything else
// (the cause is logged by the host and never put in the body).
func controlError(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, toProblem(err))
}

func toProblem(err error) error {
	if e, ok := apierr.As(err); ok {
		return e
	}
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, errInput), errors.Is(err, ledger.ErrInvalid), errors.Is(err, governance.ErrInvalid):
		return apierr.InvalidRequest("Invalid request").WithCause(err)
	case errors.Is(err, errUnavailable):
		return apierr.Unavailable(0).WithCause(err)
	case errors.Is(err, module.ErrReauthenticationRequired), errors.Is(err, module.ErrPermissionDenied):
		return apierr.From(err)
	case errors.Is(err, governance.ErrSelfApproval):
		return apierr.New("self_action_forbidden").WithDetail("The author of a revision cannot decide its approval").WithCause(err)
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, ledger.ErrNotFound), errors.Is(err, governance.ErrNotFound):
		return apierr.NotFound().WithCause(err)
	case errors.Is(err, governance.ErrPreconditionRequired):
		return apierr.IfMatchRequired().WithCause(err)
	case errors.Is(err, governance.ErrStaleVersion):
		return apierr.ETagMismatch().WithCause(err)
	case errors.Is(err, errIdempotencyReused):
		return apierr.New(codeIdempotencyConflict).WithCause(err)
	case errors.Is(err, ledger.ErrConflict), errors.Is(err, ledger.ErrTransition), errors.Is(err, ledger.ErrOwner), errors.Is(err, governance.ErrConflict):
		return apierr.InvalidStateTransition("The resource state does not allow this operation").WithCause(err)
	case errors.As(err, &pg) && pg.Code == "23505":
		return apierr.AlreadyExists("").WithCause(err)
	case errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "40001" || pg.Code == "40P01"):
		return apierr.InvalidStateTransition("Concurrent or conflicting change").WithCause(err)
	}
	return apierr.Internal(err)
}

// invalidParam is a 422 for one query parameter (apierr.Param).
func invalidParam(name, code, msg string) error {
	return apierr.Validation(apierr.Param(name, code, msg))
}

// invalidField is a 422 for one request-body field; pointer is a JSON pointer such as "/schedule".
func invalidField(pointer, code, msg string) error {
	return apierr.Validation(apierr.Field(pointer, code, msg))
}

// decodeBody reads a strict JSON body of at most max bytes with validate.DecodeMergePatch (PATCH routes also take merge-patch+json): 413 beyond max, 415 for a
// wrong Content-Type, 422 unknown_field with a pointer, 422 validation_failed from the `validate` struct tags.
func decodeBody(w http.ResponseWriter, r *http.Request, out any, max int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	return validate.DecodeMergePatch(r, out)
}
