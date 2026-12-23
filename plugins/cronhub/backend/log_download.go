package backend

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

const (
	downloadLogPermission = "cronhub:download"
	logsPermission        = "cronhub:logs"
	// downloadLogAction is audited on every download (plugin-cronhub.md line 98: "audit truy cập theo chính sách").
	downloadLogAction = "cronhub.download_log"
)

// downloadLog streams the stored, already redacted output of one attempt as an attachment. Reading needs
// cronhub:logs and downloading cronhub:download, both on the exact workspace and re-checked on every request; the
// response carries no URL that outlives a revoked permission. The read and its audit entry share a transaction: if
// the audit cannot be written nothing is sent (503), so a delivered log always has its trail.
func (p *Plugin) downloadLog(w http.ResponseWriter, r *http.Request) {
	scope, err := exactScope(r)
	if err != nil {
		controlError(w, r, err)
		return
	}
	for _, perm := range []string{downloadLogPermission, logsPermission} {
		if err := p.authorize(r.Context(), perm, scope); err != nil {
			controlError(w, r, err)
			return
		}
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || id == uuid.Nil {
		controlError(w, r, apierr.InvalidRequest("Invalid identifier in the path"))
		return
	}
	if p.deps.Tx == nil || p.deps.Audit == nil {
		controlError(w, r, errUnavailable)
		return
	}
	var (
		output    string
		truncated bool
	)
	err = p.deps.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		// The final result's output when there is one, otherwise the chunks received so far, in order. Without a final
		// result the output is cut when the chunk quota (64 KiB, enforced by the log route) was reached.
		if err := tx.QueryRow(r.Context(), `SELECT coalesce(res.output,(SELECT string_agg(l.output,'' ORDER BY l.seq) FROM cronhub.attempt_log_chunks l WHERE l.attempt_id=a.id),''),coalesce(res.truncated,(SELECT sum(octet_length(l.output))>=65536 FROM cronhub.attempt_log_chunks l WHERE l.attempt_id=a.id),false)
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 LEFT JOIN LATERAL (SELECT output,truncated FROM cronhub.attempt_results WHERE attempt_id=a.id ORDER BY (status='unknown') LIMIT 1) res ON true
 WHERE t.scope_id=$1 AND a.id=$2`, scope.ID, id).Scan(&output, &truncated); err != nil {
			return err
		}
		return p.deps.Audit.InTx(r.Context(), tx, module.AuditEntry{
			Action: downloadLogAction, TargetType: "cronhub", TargetID: id, Scope: scope,
			Changes: map[string]any{"bytes": len(output), "truncated": truncated},
		})
	})
	if err != nil {
		controlError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="attempt-`+id.String()+`.log"`)
	h.Set("Content-Length", strconv.Itoa(len(output)))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if truncated {
		h.Set("X-Log-Truncated", "true")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(output))
}
