package backend

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	errInput       = errors.New("invalid request")
	errUnavailable = errors.New("dependency unavailable")
	ident          = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
)

func controlError(w http.ResponseWriter, err error) {
	status, msg := 500, "internal error"
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, errInput), errors.Is(err, ledger.ErrInvalid), errors.Is(err, governance.ErrInvalid):
		status, msg = 400, "invalid request"
	case errors.Is(err, errUnavailable):
		status, msg = 503, "dependency unavailable"
	case errors.Is(err, module.ErrReauthenticationRequired):
		status, msg = 403, "reauthentication_required"
	case errors.Is(err, module.ErrPermissionDenied), errors.Is(err, governance.ErrSelfApproval):
		status, msg = 403, "forbidden"
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, ledger.ErrNotFound), errors.Is(err, governance.ErrNotFound):
		status, msg = 404, "not found"
	case errors.Is(err, governance.ErrPreconditionRequired):
		status, msg = 428, "If-Match required"
	case errors.Is(err, governance.ErrStaleVersion):
		status, msg = 412, "stale version"
	case errors.Is(err, ledger.ErrConflict), errors.Is(err, ledger.ErrTransition), errors.Is(err, ledger.ErrOwner), errors.Is(err, governance.ErrConflict):
		status, msg = 409, "state conflict"
	case errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "23503" || pg.Code == "40001" || pg.Code == "40P01"):
		status, msg = 409, "concurrent or conflicting change"
	}
	writeJSONError(w, status, msg)
}

type changeRequest struct {
	Env              string          `json:"env,omitempty"`
	Slug             string          `json:"slug,omitempty"`
	Name             string          `json:"name,omitempty"`
	ServiceAccountID *uuid.UUID      `json:"service_account_id,omitempty"`
	CatalogID        string          `json:"catalog_id,omitempty"`
	CatalogVersion   string          `json:"catalog_version,omitempty"`
	PolicyID         string          `json:"policy_id,omitempty"`
	PolicyVersion    string          `json:"policy_version,omitempty"`
	Mode             governance.Mode `json:"mode,omitempty"`
	TargetIDs        []uuid.UUID     `json:"target_ids,omitempty"`
	Schedule         string          `json:"schedule,omitempty"`
	Timezone         string          `json:"timezone,omitempty"`
	Reason           string          `json:"reason"`
}
type change struct {
	changeRequest
	scope, actor, key, id, revision uuid.UUID
	version                         governance.Version
	now                             time.Time
	op                              string
	machines                        module.Machines
}
type changed struct {
	ID       uuid.UUID          `json:"id"`
	Version  governance.Version `json:"version"`
	Token    string             `json:"enrollment_token,omitempty"`
	Expires  *time.Time         `json:"expires_at,omitempty"`
	Revision *uuid.UUID         `json:"revision_id,omitempty"`
}
type operation struct {
	path, op, perm string
	apply          func(context.Context, pgx.Tx, change) (changed, error)
}

var operations = []operation{
	{"/jobs", "create_job", "write", writeRevision}, {"/jobs/{id}/revisions", "revise", "write", writeRevision},
	{"/jobs/{id}/revisions/{revision}/rollback", "rollback", "publish", rollbackRevision},
	{"/jobs/{id}/revisions/{revision}/approve", "approve", "approve", transitionJob},
	{"/jobs/{id}/revisions/{revision}/publish", "publish", "publish", transitionJob}, {"/jobs/{id}/pause", "pause", "manage", transitionJob},
	{"/jobs/{id}/runs", "run", "run", transitionJob}, {"/attempts/{id}/cancel", "cancel", "cancel", cancelAttempt},
	{"/runners/{id}/reenroll", "reenroll", "manage", changeRunner},
	{"/runners", "bind", "manage", changeRunner}, {"/runners/{id}/revoke", "revoke", "manage", changeRunner}, {"/runners/{id}/disable", "disable", "manage", changeRunner},
	{"/settings", "settings", "manage", changeSettings},
}

// auditLabels are the vi/en audit-log labels of the human operations and machine events.
var auditLabels = map[string][2]string{
	"create_job":     {"Tạo công việc", "Create job"},
	"revise":         {"Soạn phiên bản công việc", "Revise job"},
	"rollback":       {"Khôi phục phiên bản công việc", "Roll back job revision"},
	"approve":        {"Duyệt phiên bản công việc", "Approve job revision"},
	"publish":        {"Phát hành phiên bản công việc", "Publish job revision"},
	"pause":          {"Tạm dừng công việc", "Pause job"},
	"run":            {"Chạy công việc", "Run job"},
	"cancel":         {"Hủy lần chạy", "Cancel attempt"},
	"reenroll":       {"Đăng ký lại runner", "Re-enroll runner"},
	"bind":           {"Liên kết runner", "Bind runner"},
	"revoke":         {"Thu hồi runner", "Revoke runner"},
	"disable":        {"Vô hiệu hóa runner", "Disable runner"},
	"settings":       {"Đổi cài đặt phạm vi", "Change scope settings"},
	"machine_claim":  {"Runner nhận lần chạy", "Runner claimed attempt"},
	"machine_start":  {"Runner bắt đầu lần chạy", "Runner started attempt"},
	"machine_result": {"Runner báo kết quả lần chạy", "Runner reported attempt result"},
}

func (p *Plugin) AuditActions() []module.AuditAction {
	var out []module.AuditAction
	for _, o := range operations {
		fields := []string{"version", "revision_id"}
		if o.op == "rollback" {
			fields = append(fields, "rollback_of_id")
		}
		out = append(out, module.Action("cronhub."+o.op, auditLabels[o.op][0], auditLabels[o.op][1]).WithFields(fields...))
	}
	for _, op := range []string{"claim", "start", "result"} {
		out = append(out, module.Action("cronhub.machine_"+op, auditLabels["machine_"+op][0], auditLabels["machine_"+op][1]).WithFields("runner_id", "generation", "revision_id"))
	}
	return out
}

// controlWrites marks every admin write TransactionalReplay: humanChange owns duplicate
// handling itself (cronhub.mutation_receipts keyed by Idempotency-Key, with the token scrubbed
// from the stored response) and re-runs Human.RequireInTx on every attempt including replays.
// The host HTTP idempotency store must not cache or replay these responses, and the core
// machine adapter requires the flag to mint an enrollment token (bind, reenroll).
func (p *Plugin) controlWrites(router module.Router) {
	for _, o := range operations {
		opts := []module.RouteOption{module.Require("cronhub:" + o.perm), module.AnyScope("cronhub." + cronhubScopeKind), module.TransactionalReplay(), module.Summary("CronHub " + o.op)}
		register := router.POST
		if o.op == "settings" {
			// Router-enforced 415 (merge-patch only) and 428 (If-Match missing); the handler still compares the version (412).
			register = router.PATCH
			opts = append(opts, module.MergePatch(), module.RequireIfMatch())
		}
		register("/cronhub"+o.path, p.humanChange(o), opts...)
	}
}
func decodeBody(w http.ResponseWriter, r *http.Request, out any, max int64) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return errInput
	}
	if d.Decode(new(any)) != io.EOF {
		return errInput
	}
	return nil
}
func (p *Plugin) humanChange(o operation) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		scope, err := exactScope(r)
		if err != nil {
			controlError(w, err)
			return
		}
		if p.deps.Human == nil || p.deps.Tx == nil || p.deps.Audit == nil {
			controlError(w, errUnavailable)
			return
		}
		actor, ok := module.ActorFrom(ctx)
		if !ok || actor.SubjectType != "user" || actor.SessionID == uuid.Nil {
			controlError(w, module.ErrPermissionDenied)
			return
		}
		c := change{machines: p.deps.Machines, scope: scope.ID, actor: actor.ID, op: o.op}
		if o.op == "rollback" {
			var body struct {
				Reason string `json:"reason"`
			}
			err = decodeBody(w, r, &body, 32768)
			c.Reason = body.Reason
		} else {
			err = decodeBody(w, r, &c.changeRequest, 32768)
		}
		if err != nil || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 512 || strings.ContainsRune(c.Reason, 0) {
			controlError(w, errInput)
			return
		}
		c.key, err = uuid.Parse(r.Header.Get("Idempotency-Key"))
		if err != nil || c.key == uuid.Nil {
			controlError(w, errInput)
			return
		}
		if strings.Contains(o.path, "{id}") {
			c.id, err = uuid.Parse(r.PathValue("id"))
			if err != nil || c.id == uuid.Nil {
				controlError(w, errInput)
				return
			}
		}
		if strings.Contains(o.path, "{revision}") {
			c.revision, err = uuid.Parse(r.PathValue("revision"))
			if err != nil || c.revision == uuid.Nil {
				controlError(w, errInput)
				return
			}
		}
		if c.id != uuid.Nil || o.op == "settings" {
			if o.op != "settings" || strings.TrimSpace(r.Header.Get("If-Match")) != `"0"` {
				c.version, err = governance.ParseIfMatch(r.Header.Get("If-Match"))
				if err != nil {
					controlError(w, err)
					return
				}
			}
		}
		raw, _ := json.Marshal([]any{c.id, c.revision, c.version, c.changeRequest})
		fp := sha256.Sum256(raw)
		var result changed
		err = p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
			intent := module.HumanIntent{Permission: "cronhub:" + o.perm, Scope: scope, RequireElevated: true}
			verify := func() error {
				ref, e := p.deps.Human.RequireInTx(ctx, tx, intent)
				if e != nil {
					return e
				}
				if ref.UserID != actor.ID || ref.SessionID != actor.SessionID {
					return module.ErrPermissionDenied
				}
				return nil
			}
			if err := verify(); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&c.now); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO cronhub.mutation_receipts(scope_id,actor_id,operation,request_key,fingerprint)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, c.scope, c.actor, c.op, c.key, fp[:])
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				var same bool
				var data []byte
				err := tx.QueryRow(ctx, `SELECT fingerprint=$5,response FROM cronhub.mutation_receipts WHERE scope_id=$1 AND actor_id=$2 AND operation=$3 AND request_key=$4`, c.scope, c.actor, c.op, c.key, fp[:]).Scan(&same, &data)
				if err != nil {
					return err
				}
				if !same {
					return ledger.ErrConflict
				}
				if err = json.Unmarshal(data, &result); err != nil {
					return err
				}
				return verify()
			}
			result, err = o.apply(ctx, tx, c)
			if err != nil {
				return err
			}
			receipt := result
			receipt.Token = ""
			receipt.Expires = nil
			data, err := json.Marshal(receipt)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE cronhub.mutation_receipts SET response=$5 WHERE scope_id=$1 AND actor_id=$2 AND operation=$3 AND request_key=$4`, c.scope, c.actor, c.op, c.key, data); err != nil {
				return err
			}
			fields := map[string]any{"version": result.Version}
			if result.Revision != nil {
				fields["revision_id"] = result.Revision.String()
			}
			if c.op == "rollback" {
				fields["rollback_of_id"] = c.revision.String()
			}
			if err = p.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: "cronhub." + c.op, TargetType: "cronhub", TargetID: result.ID, Changes: fields, Reason: c.Reason, Scope: scope}); err != nil {
				return err
			}
			return verify()
		})
		if err != nil {
			controlError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("ETag", result.Version.ETag())
		writeJSON(w, 200, result)
	}
}
