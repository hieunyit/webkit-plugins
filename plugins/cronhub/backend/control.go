package backend

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/scripts"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

var (
	errInput       = errors.New("invalid request")
	errUnavailable = errors.New("dependency unavailable")
	ident          = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
)

type changeRequest struct {
	Env            string          `json:"env,omitempty"`
	Slug           string          `json:"slug,omitempty"`
	Name           string          `json:"name,omitempty"`
	CatalogID      string          `json:"catalog_id,omitempty"`
	CatalogVersion string          `json:"catalog_version,omitempty"`
	PolicyID       string          `json:"policy_id,omitempty"`
	PolicyVersion  string          `json:"policy_version,omitempty"`
	Mode           governance.Mode `json:"mode,omitempty"`
	TargetIDs      []uuid.UUID     `json:"target_ids,omitempty"`
	Schedule       string          `json:"schedule,omitempty"`
	Timezone       string          `json:"timezone,omitempty"`
	Outcome        string          `json:"outcome,omitempty"`
	// OfflineTTLSeconds is the offline validity window of a Local revision (seconds past the last confirmation);
	// OfflineMaxSeconds is the workspace opt-in, 0 switching Local mode off (settings only).
	OfflineTTLSeconds *int `json:"offline_ttl_seconds,omitempty"`
	OfflineMaxSeconds *int `json:"offline_max_seconds,omitempty"`
	// MaxRunSeconds is the run maximum of a revision (60-21600, default min(21600, max_run_cap_seconds)); immutable once
	// written. MaxRunCapSeconds is the workspace cap on it (settings only, 60-21600, default 21600).
	MaxRunSeconds    *int `json:"max_run_seconds,omitempty"`
	MaxRunCapSeconds *int `json:"max_run_cap_seconds,omitempty"`
	// SelfApproval is the workspace choice on self-approval (settings only; control_approval.go). Absent: unchanged.
	SelfApproval *string `json:"self_approval,omitempty"`
	// MemoryMax is the per-job memory limit of a script revision, in bytes (backend/memory_max.go). Absent: a revise
	// keeps the latest revision's value, a new job has none; null clears it to the machine default.
	MemoryMax memoryField `json:"memory_max,omitzero"`
	// ConcurrencyPolicy (skip, queue, parallel; default skip) and MaxParallel (2-8 with parallel, otherwise 1) are the
	// overlap policy of a revision (managed-scripts.md section 3.1); immutable once written. A revision that names
	// neither keeps the latest revision's pair.
	ConcurrencyPolicy string `json:"concurrency_policy,omitempty"`
	MaxParallel       *int   `json:"max_parallel,omitempty"`
	// Managed scripts (create_script and add_script_version only; every other operation refuses them).
	Description              string          `json:"description,omitempty"`
	Interpreter              string          `json:"interpreter,omitempty"`
	Content                  string          `json:"content,omitempty"`
	Parameters               []scripts.Param `json:"parameters,omitempty"`
	AcknowledgeSecretWarning bool            `json:"acknowledge_secret_warning,omitempty"`
	// Script revisions (create_job and revise, B6): task_kind script pins script_version_id (the digest is the server's),
	// run_as names an account every target advertises, arguments fix parameter values. arguments is also the Manual
	// values of a run.
	TaskKind        string                     `json:"task_kind,omitempty"`
	ScriptVersionID *uuid.UUID                 `json:"script_version_id,omitempty"`
	RunAs           string                     `json:"run_as,omitempty"`
	Arguments       map[string]json.RawMessage `json:"arguments,omitempty"`
	Reason          string                     `json:"reason" validate:"trim,required,runes=..512"`
}
type change struct {
	changeRequest
	scope, actor, key, id, revision uuid.UUID
	version                         governance.Version
	number                          int // script version number of the path ({version})
	// pin is the script version a script revision pins, read by the revision write (nil for a catalog revision).
	pin *scriptPin
	// memory is the resolved memory_max of the revision (nil: the machine default): the request's value, the latest
	// revision's for an unnamed revise, the stored one for an approval, a publication, a run or a rollback.
	memory *int64
	// selfApproval is the workspace setting, read under FOR SHARE by checkTargets.
	selfApproval string
	now          time.Time
	op           string
	machines     module.Machines
}
type changed struct {
	ID       uuid.UUID          `json:"id"`
	Version  governance.Version `json:"version"`
	Token    string             `json:"enrollment_token,omitempty"`
	Expires  *time.Time         `json:"expires_at,omitempty"`
	Revision *uuid.UUID         `json:"revision_id,omitempty"`
	Outcome  string             `json:"outcome,omitempty"`
	// Script writes: the version the call created or revoked. The digest is the one the server computed.
	ScriptVersionID *uuid.UUID `json:"script_version_id,omitempty"`
	VersionNumber   int        `json:"version_number,omitempty"`
	SHA256          string     `json:"sha256,omitempty"`
	// audit holds the extra allowlisted audit fields of the operation. It is not part of the stored receipt: a
	// replay writes no second audit entry.
	audit map[string]any
	// ApprovalKind is independent or self on approve and publish; ScriptAuthorApproved only on approve.
	ApprovalKind         string `json:"approval_kind,omitempty"`
	ScriptAuthorApproved *bool  `json:"script_author_approved,omitempty"`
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
	{"/jobs/{id}/resume", "resume", "manage", transitionJob},
	{"/jobs/{id}/runs", "run", "run", transitionJob}, {"/attempts/{id}/cancel", "cancel", "cancel", cancelAttempt},
	{"/attempts/{id}/reconcile", "reconcile", "manage", reconcileAttempt},
	{"/runners/{id}/reenroll", "reenroll", "manage", changeRunner},
	{"/runners", "bind", "manage", changeRunner}, {"/runners/{id}/revoke", "revoke", "manage", changeRunner}, {"/runners/{id}/disable", "disable", "manage", changeRunner},
	{"/settings", "settings", "manage", changeSettings},
	{"/incidents/{id}/acknowledge", "acknowledge_incident", "manage", transitionIncident},
	{"/incidents/{id}/resolve", "resolve_incident", "manage", transitionIncident},
	// Managed scripts (docs/architecture/managed-scripts.md section 6.2): authoring is part of cronhub:write.
	{"/scripts", "create_script", "write", writeScript}, {"/scripts/{id}/versions", "add_script_version", "write", writeScript},
	{"/scripts/{id}/archive", "archive_script", "write", archiveScript},
	{"/scripts/{id}/versions/{version}/revoke", "revoke_script_version", "manage", revokeScriptVersion},
}

// auditSelfApprove is written instead of cronhub.approve when the approver authored the revision (D4, section 5.3).
const auditSelfApprove = "cronhub.self_approve"

// auditLabels are the vi/en audit-log labels of the human operations and machine events.
var auditLabels = map[string][2]string{
	"create_job":     {"Tạo công việc", "Create job"},
	"revise":         {"Soạn phiên bản công việc", "Revise job"},
	"rollback":       {"Khôi phục phiên bản công việc", "Roll back job revision"},
	"approve":        {"Duyệt phiên bản công việc", "Approve job revision"},
	"publish":        {"Phát hành phiên bản công việc", "Publish job revision"},
	"pause":          {"Tạm dừng công việc", "Pause job"},
	"resume":         {"Tiếp tục công việc", "Resume job"},
	"run":            {"Chạy công việc", "Run job"},
	"cancel":         {"Hủy lần chạy", "Cancel attempt"},
	"reconcile":      {"Đối soát lần chạy chưa xác định", "Reconcile unknown attempt"},
	"reenroll":       {"Đăng ký lại runner", "Re-enroll runner"},
	"bind":           {"Liên kết runner", "Bind runner"},
	"revoke":         {"Thu hồi runner", "Revoke runner"},
	"disable":        {"Vô hiệu hóa runner", "Disable runner"},
	"settings":       {"Đổi cài đặt phạm vi", "Change scope settings"},
	"machine_claim":  {"Runner nhận lần chạy", "Runner claimed attempt"},
	"machine_start":  {"Runner bắt đầu lần chạy", "Runner started attempt"},
	"machine_result": {"Runner báo kết quả lần chạy", "Runner reported attempt result"},

	"machine_local_assign":          {"Runner nhận quyền chạy lịch cục bộ", "Runner took ownership of a local schedule"},
	"machine_local_release":         {"Runner trả quyền chạy lịch cục bộ", "Runner released a local schedule"},
	"machine_local_pause_ack":       {"Runner xác nhận tạm dừng lịch cục bộ", "Runner acknowledged the pause of a local schedule"},
	"machine_local_report":          {"Runner báo kết quả lần chạy cục bộ", "Runner reported a local run"},
	"machine_local_report_expired":  {"Bỏ báo cáo lịch cục bộ quá hạn lưu giữ", "Dropped a local report older than the ledger retention"},
	"machine_local_run_as_mismatch": {"Runner báo chạy không root nhưng danh mục đánh dấu root", "Runner reported a non-root run of an entry its catalog marks as root"},

	"acknowledge_incident": {"Xác nhận đã nhận sự cố", "Acknowledge incident"},
	"resolve_incident":     {"Đóng sự cố", "Resolve incident"},

	"create_script":         {"Tạo script", "Create script"},
	"add_script_version":    {"Thêm phiên bản script", "Add script version"},
	"archive_script":        {"Lưu trữ script", "Archive script"},
	"revoke_script_version": {"Thu hồi phiên bản script", "Revoke script version"},
}

// revisionScriptAuditFields are the audit fields of a script revision (managed-scripts.md section 4.3).
var revisionScriptAuditFields = []string{"run_as", "script_version_id", "script_digest"}

// scriptAuditFields are the allowlisted audit fields of the script writes. Content is never one of them.
var scriptAuditFields = map[string][]string{
	"create_script":         {"script_version_id", "version_number", "sha256", "interpreter", "size_bytes", "secret_warning_acknowledged", "secret_warning_lines"},
	"add_script_version":    {"script_version_id", "version_number", "sha256", "interpreter", "size_bytes", "secret_warning_acknowledged", "secret_warning_lines"},
	"revoke_script_version": {"script_version_id", "version_number", "sha256"},
}

func (p *Plugin) AuditActions() []module.AuditAction {
	var out []module.AuditAction
	for _, o := range operations {
		fields := []string{"version", "revision_id"}
		if o.op == "rollback" {
			fields = append(fields, "rollback_of_id")
		}
		if o.op == "reconcile" {
			fields = append(fields, "outcome")
		}
		if o.op == "create_script" || o.op == "add_script_version" || o.op == "archive_script" || o.op == "revoke_script_version" {
			fields = append([]string{"version"}, scriptAuditFields[o.op]...)
		}
		if o.op == "approve" {
			fields = append(fields, "approval_kind", "script_author_approved", "root_target_ids")
		}
		if o.op == "publish" {
			fields = append(fields, "approval_kind", "script_author_approved", "root_target_ids")
		}
		if o.op == "settings" {
			fields = append(fields, "self_approval", "previous_self_approval")
		}
		// Script revisions (section 4.3): the account and the pinned version ride on every revision write and
		// transition; a Manual run also records its values.
		switch o.op {
		case "create_job", "revise", "rollback", "approve", "publish":
			fields = append(fields, revisionScriptAuditFields...)
		case "run":
			fields = append(append(fields, revisionScriptAuditFields...), "arguments", "arguments_digest")
		}
		out = append(out, module.Action("cronhub."+o.op, auditLabels[o.op][0], auditLabels[o.op][1]).WithFields(fields...))
	}
	out = append(out, module.Action(auditSelfApprove, "Tự duyệt phiên bản công việc", "Self-approve job revision").WithFields(append([]string{"version", "revision_id", "approval_kind", "script_author_approved", "root_target_ids"}, revisionScriptAuditFields...)...))
	out = append(out, module.Action(scopeDeletedAction, "Tạm dừng công việc do xóa nhóm", "Pause jobs of a deleted workspace").WithFields("paused_jobs"))
	out = append(out, module.Action(downloadLogAction, "Tải nhật ký lần chạy", "Download attempt log").WithFields("bytes", "truncated"))
	for _, op := range []string{"claim", "start", "result"} {
		fields := []string{"runner_id", "generation", "revision_id"}
		if op == "start" {
			fields = append(fields, "run_as", "script_digest", "code_ref")
		}
		out = append(out, module.Action("cronhub.machine_"+op, auditLabels["machine_"+op][0], auditLabels["machine_"+op][1]).WithFields(fields...))
	}
	for _, op := range []string{"local_assign", "local_release", "local_pause_ack", "local_report", "local_report_expired", "local_run_as_mismatch"} {
		fields := []string{"runner_id", "generation", "revision_id", "job_id", "attempt_id"}
		if op == "local_report_expired" {
			// No attempt: the report was dropped before anything was written.
			fields = []string{"runner_id", "generation", "revision_id", "job_id", "event_id", "scheduled_for", "status", "reported_run_as", "run_as", "script_digest", "code_ref"}
		}
		if op == "local_report" {
			fields = append(fields, "run_as", "script_digest", "code_ref")
		}
		if op == "local_run_as_mismatch" {
			fields = append(fields, "run_as", "catalog_root")
		}
		out = append(out, module.Action("cronhub.machine_"+op, auditLabels["machine_"+op][0], auditLabels["machine_"+op][1]).WithFields(fields...))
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
		if o.op == "bind" || o.op == "reenroll" {
			// The response carries a one-time enrollment token. TransactionalReplay already keeps it out of the host
			// Idempotency-Key store; NoReplayStore says so explicitly in case that flag's semantics ever change.
			opts = append(opts, module.NoReplayStore())
		}
		register("/cronhub"+o.path, p.humanChange(o), opts...)
	}
}
func (p *Plugin) humanChange(o operation) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		scope, err := exactScope(r)
		if err != nil {
			controlError(w, r, err)
			return
		}
		if p.deps.Human == nil || p.deps.Tx == nil || p.deps.Audit == nil {
			controlError(w, r, errUnavailable)
			return
		}
		actor, ok := module.ActorFrom(ctx)
		if !ok || actor.SubjectType != "user" || actor.SessionID == uuid.Nil {
			controlError(w, r, module.ErrPermissionDenied)
			return
		}
		c := change{machines: p.deps.Machines, scope: scope.ID, actor: actor.ID, op: o.op}
		if o.op == "rollback" {
			var body struct {
				Reason string `json:"reason" validate:"trim,required,runes=..512"`
			}
			err = decodeBody(w, r, &body, 32768)
			c.Reason = body.Reason
		} else {
			limit := int64(32768)
			if o.op == "create_script" || o.op == "add_script_version" {
				// 256 KiB of content can grow sixfold as JSON escapes.
				limit = 2 << 20
			}
			err = decodeBody(w, r, &c.changeRequest, limit)
		}
		if err == nil {
			err = refuseForeignScriptFields(o.op, c.changeRequest)
		}
		if err == nil && strings.ContainsRune(c.Reason, 0) {
			err = invalidField("/reason", apierr.FieldInvalidFormat, "Reason must not contain NUL characters")
		}
		if err != nil {
			controlError(w, r, err)
			return
		}
		c.key, err = uuid.Parse(r.Header.Get("Idempotency-Key"))
		if err != nil || c.key == uuid.Nil {
			controlError(w, r, apierr.InvalidRequest("Idempotency-Key must be a UUID"))
			return
		}
		if strings.Contains(o.path, "{id}") {
			c.id, err = uuid.Parse(r.PathValue("id"))
			if err != nil || c.id == uuid.Nil {
				controlError(w, r, apierr.InvalidRequest("Invalid identifier in the path"))
				return
			}
		}
		if strings.Contains(o.path, "{revision}") {
			c.revision, err = uuid.Parse(r.PathValue("revision"))
			if err != nil || c.revision == uuid.Nil {
				controlError(w, r, apierr.InvalidRequest("Invalid revision identifier"))
				return
			}
		}
		if strings.Contains(o.path, "{version}") {
			c.number, err = strconv.Atoi(r.PathValue("version"))
			if err != nil || c.number < 1 {
				controlError(w, r, apierr.InvalidRequest("Invalid version number in the path"))
				return
			}
		}
		// Revoking a script version is the emergency brake of section 6.7: it needs no version of the script row.
		if (c.id != uuid.Nil && o.op != "revoke_script_version") || o.op == "settings" {
			c.version, err = governance.ParseIfMatch(r.Header.Get("If-Match"))
			if err == nil && c.version == 0 && o.op != "settings" {
				err = governance.ErrStaleVersion
			}
			if err != nil {
				controlError(w, r, err)
				return
			}
		}
		fingerprint := []any{c.id, c.revision, c.version, c.changeRequest}
		if c.number != 0 {
			fingerprint = append(fingerprint, c.number)
		}
		raw, _ := json.Marshal(fingerprint)
		fp := sha256.Sum256(raw)
		var result changed
		err = p.hostTx(ctx, func(tx pgx.Tx) error {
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
			if err := requireLiveScope(ctx, tx, c.scope); err != nil {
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
					return errIdempotencyReused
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
			if result.Outcome != "" {
				fields["outcome"] = result.Outcome
			}
			if c.op == "rollback" {
				fields["rollback_of_id"] = c.revision.String()
			}
			maps.Copy(fields, result.audit)
			action := "cronhub." + c.op
			if result.ApprovalKind != "" {
				fields["approval_kind"] = result.ApprovalKind
			}
			if result.ScriptAuthorApproved != nil {
				fields["script_author_approved"] = *result.ScriptAuthorApproved
			}
			if c.op == "approve" && result.ApprovalKind == approvalSelf {
				// A separate action so a SIEM rule can match on the name (no incident, no notification: D7).
				action = auditSelfApprove
			}
			if err = p.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: action, TargetType: "cronhub", TargetID: result.ID, Changes: fields, Reason: c.Reason, Scope: scope}); err != nil {
				return err
			}
			return verify()
		})
		if err != nil {
			controlError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("ETag", result.Version.ETag())
		writeJSON(w, 200, result)
	}
}
