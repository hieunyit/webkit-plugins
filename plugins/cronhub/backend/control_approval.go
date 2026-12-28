package backend

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

// The workspace setting self_approval (scope_settings; docs/architecture/managed-scripts.md section 5).
const (
	// selfApprovalAllowed is the default and D4: a holder of cronhub:approve may approve their own revision.
	selfApprovalAllowed = "allowed"
	// selfApprovalForbiddenPrivileged asks for an independent approver on a managed script and on anything that runs, or
	// may run, as root.
	selfApprovalForbiddenPrivileged = "forbidden_privileged"
	// selfApprovalForbidden asks for an independent approver on every revision.
	selfApprovalForbidden = "forbidden"
)

var selfApprovalValues = []string{selfApprovalAllowed, selfApprovalForbiddenPrivileged, selfApprovalForbidden}

// privilegedCatalogSQL holds when a target of the catalog revision $1 runs, or may run, its entry as root: the
// runner marked the entry (root_target_ids), or it may run root work and does not mark entries
// (root_unreported_target_ids, rootUnreportedSQL). The unreported case counts as root: the check fails closed.
const privilegedCatalogSQL = `SELECT EXISTS(SELECT FROM cronhub.job_revisions r JOIN cronhub.runner_bindings b ON b.runner_id=ANY(r.target_ids)
 WHERE r.id=$1 AND (` + catalogRootSQL + ` OR (` + rootUnreportedSQL + `)))`

// requireIndependentApprover refuses (409 independent_approval_required) an approval of c.revision by approver that the
// workspace setting does not accept. Independent means approver is neither the author of the revision nor, for a script
// revision, the author of the script version it pins, whether or not that version is new to the job.
//
// c.selfApproval must have been read by checkTargets in this transaction: that read holds FOR SHARE on the settings row
// until commit, so a concurrent change of the setting either is seen here or waits for this write.
func requireIndependentApprover(ctx context.Context, tx pgx.Tx, c change, rs revisionScript, author, approver uuid.UUID) error {
	if c.selfApproval == selfApprovalAllowed {
		return nil
	}
	script := rs.kind == taskKindScript
	// Any value other than the two known ones is treated as the strictest.
	if c.selfApproval == selfApprovalForbiddenPrivileged && !script {
		var privileged bool
		if err := tx.QueryRow(ctx, privilegedCatalogSQL, c.revision).Scan(&privileged); err != nil {
			return err
		}
		if !privileged {
			return nil
		}
	}
	independent := approver != author
	if independent && script {
		if err := tx.QueryRow(ctx, `SELECT created_by<>$2 FROM cronhub.script_versions WHERE id=$1`, rs.version, approver).Scan(&independent); err != nil {
			return err
		}
	}
	if !independent {
		return apierr.New(codeIndependentApproval).WithDetail("This workspace requires an approver who wrote neither the revision nor its script version")
	}
	return nil
}

// requirePublishableApproval applies the current setting to the stored approval of c.revision, so that tightening the
// setting also covers revisions approved earlier and not yet published. Published jobs are not touched.
func requirePublishableApproval(ctx context.Context, tx pgx.Tx, c change, rs revisionScript, author uuid.UUID) error {
	if c.selfApproval == selfApprovalAllowed {
		return nil
	}
	var approver uuid.UUID
	err := tx.QueryRow(ctx, `SELECT decided_by FROM cronhub.job_approvals WHERE job_id=$1 AND revision_id=$2 AND decision='approve'`, c.id, c.revision).Scan(&approver)
	if errors.Is(err, pgx.ErrNoRows) {
		return governance.ErrConflict // not approved
	}
	if err != nil {
		return err
	}
	return requireIndependentApprover(ctx, tx, c, rs, author, approver)
}
