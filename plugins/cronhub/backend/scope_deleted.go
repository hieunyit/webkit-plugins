package backend

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

const (
	// scopeDeletedEvent is published by the Webkit core, in the transaction that deletes an IAM group.
	scopeDeletedEvent = "scope.deleted"
	// scopeDeletedAction is the audit action of the system pause (no actor: the entry is recorded as "system").
	scopeDeletedAction = "cronhub.scope_deleted"
	// scopeDeletedReason is stored as the pause reason of every job the deletion paused.
	scopeDeletedReason = "workspace deleted"
)

// Events subscribes to the deletion of a workspace (an IAM group). Delivery is at-least-once, once per cluster and
// unordered, so the handler is one idempotent statement.
func (p *Plugin) Events() []module.Subscription {
	return []module.Subscription{{
		Name: "cronhub.scope_deleted", Event: scopeDeletedEvent, Handle: p.onScopeDeleted, Unordered: true,
	}}
}

// scopeDeletedID returns the group id of a scope.deleted payload, false for any other module or kind and for a payload
// that cannot be read (retrying a payload that is malformed would never help).
func scopeDeletedID(data json.RawMessage) (uuid.UUID, bool) {
	var d struct {
		Module string `json:"module"`
		Kind   string `json:"kind"`
		ID     string `json:"id"`
	}
	if json.Unmarshal(data, &d) != nil || d.Module != "iam" || d.Kind != "group" {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(d.ID)
	return id, err == nil && id != uuid.Nil
}

// onScopeDeleted keeps the data of a deleted workspace and stops its work: every job that is not paused or archived
// gets the same pause a person's pause sets (pause_requested_at), in one set-based statement.
//
// What the pause stops: the scheduler selects no paused job, claim offers no attempt of a paused job (a queued attempt
// is cancelled by the next reconcile), and a claimed attempt that has not started is never started. A run that already
// started drains (managed-scripts.md 2.4); the core revokes the runners' credentials in the deletion transaction, so
// nothing of the workspace reaches a runner afterwards. History, logs and audit stay and age out with the retention.
// The workspace is hidden from Get, List and the scope filter by the scope provider, which reads only live groups.
//
// A second delivery matches no row: it pauses nothing and writes no second audit entry. The pause is requested by
// uuid.Nil, the marker of the system (no person paused it).
func (p *Plugin) onScopeDeleted(ctx context.Context, e module.Event) error {
	id, ok := scopeDeletedID(e.Data)
	if !ok {
		return nil
	}
	if p.deps.Tx == nil || p.deps.Audit == nil {
		return errUnavailable // retried by the outbox
	}
	return p.hostTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE cronhub.jobs SET version=version+1,pause_requested_by=$2,pause_requested_at=clock_timestamp(),pause_reason=$3
 WHERE scope_id=$1 AND pause_requested_at IS NULL AND archived_at IS NULL`, id, uuid.Nil, scopeDeletedReason)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return p.deps.Audit.InTx(ctx, tx, module.AuditEntry{
			Action: scopeDeletedAction, TargetType: "scope", TargetID: id, Reason: scopeDeletedReason,
			Scope:   &module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: id},
			Changes: map[string]any{"paused_jobs": tag.RowsAffected()},
		})
	})
}
