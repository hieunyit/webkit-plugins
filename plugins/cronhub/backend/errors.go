package backend

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/httpx"
	"github.com/hieunyit/webkit/go/platform/validate"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Stable codes of the lease renewal refusals (all 409). A runner treats each as the definitive loss of the attempt.
const (
	codeLeaseLost    = "lease_lost"
	codeLeaseExpired = "lease_expired"
	codeLeaseLimit   = "lease_limit_reached"
	codeLeaseRevoked = "lease_revoked"
	codeRenewalOrder = "renewal_out_of_order"

	// Managed scripts (docs/architecture/managed-scripts.md section 7).
	codeScriptSecret    = "script_contains_secret"
	codeScriptUnchanged = "script_version_unchanged"
	codeScriptRevoked   = "script_revoked"
	codeScriptArchived  = "script_archived"
	codeScriptQuota     = "script_quota_exceeded"

	// The workspace setting self_approval asks for a second person (approve and publish).
	codeIndependentApproval = "independent_approval_required"

	// The browser closed the request before the answer (nginx's 499). Nobody reads the response; the host logs it below ERROR.
	codeClientClosed = "client_closed_request"
)

func init() {
	apierr.Register(codeLeaseLost, http.StatusConflict, "Attempt lease is no longer held")
	apierr.Register(codeLeaseExpired, http.StatusConflict, "Attempt lease expired")
	apierr.Register(codeLeaseLimit, http.StatusConflict, "Attempt reached its maximum duration")
	apierr.Register(codeLeaseRevoked, http.StatusConflict, "Attempt is no longer authorized to run")
	apierr.Register(codeRenewalOrder, http.StatusConflict, "Lease renewal is out of order")
	apierr.Register(codeScriptSecret, http.StatusUnprocessableEntity, "Script content or a parameter looks like a secret")
	apierr.Register(codeScriptUnchanged, http.StatusConflict, "The script version is identical to the latest version")
	apierr.Register(codeScriptRevoked, http.StatusConflict, "The script version is revoked")
	apierr.Register(codeScriptArchived, http.StatusConflict, "The script is archived")
	apierr.Register(codeScriptQuota, http.StatusConflict, "The workspace script quota is exhausted")
	apierr.Register(codeClientClosed, 499, "Client closed the request")
	apierr.Register(codeIndependentApproval, http.StatusConflict, "This workspace requires an independent approver")
}

// errIdempotencyReused marks an Idempotency-Key replayed with a different request fingerprint.
var errIdempotencyReused = errors.New("idempotency key reused with a different request")

// controlError answers err as application/problem+json (docs/guides/module-authoring.md, "Lỗi"): every
// CronHub failure carries a stable `code`, and validation failures carry `errors[].pointer` / `.parameter`.
// Status codes: 400 malformed, 403 denied, 404 missing or outside scope, 409 state conflict, 412 stale
// version, 422 field validation or idempotency_key_reused, 428 If-Match missing, 499 the caller closed the request, 503 dependency unavailable, 500 anything else
// (the cause is logged by the host and never put in the body).
func controlError(w http.ResponseWriter, r *http.Request, err error) {
	// A cancellation that comes from the request context itself is the caller leaving, not a server fault: 499, which the
	// host's access log records as a warning. Any other cancellation (or a deadline, which core answers 503) keeps its mapping.
	if errors.Is(err, context.Canceled) && errors.Is(r.Context().Err(), context.Canceled) {
		httpx.Fail(w, r, apierr.New(codeClientClosed).WithCause(err))
		return
	}
	if errors.Is(err, errUnavailable) {
		logUnavailable(r, err)
	}
	if e, ok := apierr.As(err); ok && e.Code == codeRunnerProtocolTooOld {
		logProtocolFloor(r, e)
	}
	httpx.Fail(w, r, toProblem(err))
}

// unavailableLog is the plugin logger, set by Init. A 503 `unavailable` is the plugin's own answer (a dependency
// missing or a wait ended); the 503 `plugin_unavailable` of the Webkit host (concurrency or rate ceiling of the
// plugin, with Retry-After) never reaches the plugin and is not logged here.
var (
	unavailableLog     atomic.Pointer[slog.Logger]
	unavailableLastLog atomic.Int64 // unix nanoseconds of the last record
	unavailableSkipped atomic.Int64 // records suppressed since then
)

// unavailableLogEvery bounds the log under a storm: one record a second per process, with the number skipped.
const unavailableLogEvery = time.Second

// logUnavailable records why the plugin answered 503, with keys of the Webkit log allowlist only (never the path,
// which carries identifiers).
func logUnavailable(r *http.Request, err error) {
	log := unavailableLog.Load()
	if log == nil {
		return
	}
	now := time.Now().UnixNano()
	last := unavailableLastLog.Load()
	if now-last < int64(unavailableLogEvery) || !unavailableLastLog.CompareAndSwap(last, now) {
		unavailableSkipped.Add(1)
		return
	}
	log.Warn("cronhub: request answered 503", "reason", "dependency_unavailable", "method", r.Method,
		"err", err.Error(), "count", unavailableSkipped.Swap(0)+1)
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
		return apierr.Unavailable(1).WithCause(err)
	case errors.Is(err, module.ErrReauthenticationRequired), errors.Is(err, module.ErrPermissionDenied):
		return apierr.From(err)
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, ledger.ErrNotFound), errors.Is(err, governance.ErrNotFound):
		return apierr.NotFound().WithCause(err)
	case errors.Is(err, governance.ErrPreconditionRequired):
		return apierr.IfMatchRequired().WithCause(err)
	case errors.Is(err, governance.ErrStaleVersion):
		return apierr.ETagMismatch().WithCause(err)
	case errors.Is(err, errIdempotencyReused):
		return apierr.New("idempotency_key_reused").WithCause(err)
	case errors.Is(err, ledger.ErrLeaseLost):
		return apierr.New(codeLeaseLost).WithCause(err)
	case errors.Is(err, ledger.ErrLeaseExpired):
		return apierr.New(codeLeaseExpired).WithCause(err)
	case errors.Is(err, ledger.ErrLeaseLimit):
		return apierr.New(codeLeaseLimit).WithCause(err)
	case errors.Is(err, ledger.ErrLeaseRevoked):
		return apierr.New(codeLeaseRevoked).WithCause(err)
	case errors.Is(err, ledger.ErrRenewalOrder):
		return apierr.New(codeRenewalOrder).WithCause(err)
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
