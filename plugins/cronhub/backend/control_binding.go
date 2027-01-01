package backend

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

func changeRunner(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	if c.machines == nil {
		return changed{}, errUnavailable
	}
	// enrolled_by is core-only on the Webkit side; the plugin keeps its own copy of the enrolling user (the human of this
	// transaction) so the UI can show who registered a runner. It never gates the runner: the credential belongs to the
	// workspace, so disabling that user does not stop it.
	actor, ok := module.ActorFrom(ctx)
	if !ok || actor.SubjectType != "user" || actor.ID == uuid.Nil {
		return changed{}, module.ErrPermissionDenied
	}
	if c.op == "bind" {
		var errs []apierr.FieldError
		if !ident.MatchString(c.Name) {
			errs = append(errs, apierr.Field("/name", apierr.FieldInvalidFormat, "Invalid runner name"))
		}
		if !ident.MatchString(c.Env) || strings.ToLower(c.Env) != c.Env {
			errs = append(errs, apierr.Field("/env", apierr.FieldInvalidFormat, "Environment must be lowercase letters, digits, '.', '_' or '-'"))
		}
		if len(errs) > 0 {
			return changed{}, apierr.Validation(errs...)
		}
		c.id = uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES($1,$2,$3,$4)`, c.id, c.scope, c.Name, c.Env); err != nil {
			return changed{}, err
		}
	} else {
		var version governance.Version
		err := tx.QueryRow(ctx, `SELECT b.version,r.env FROM cronhub.runner_bindings b JOIN cronhub.runners r ON r.id=b.runner_id
 WHERE r.scope_id=$1 AND r.id=$2 FOR UPDATE OF b`, c.scope, c.id).Scan(&version, &c.Env)
		if err != nil {
			return changed{}, err
		}
		if version != c.version {
			return changed{}, governance.ErrStaleVersion
		}
	}
	intent := module.EnrollmentIntent{Human: module.HumanIntent{Permission: "cronhub:manage", Scope: &module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: c.scope}, RequireElevated: true}, RunnerID: c.id, Protocol: "1", Env: c.Env}
	result := changed{ID: c.id, Version: c.version + 1}
	if c.op == "bind" {
		ref, err := c.machines.CreateEnrollmentInTx(ctx, tx, intent)
		if err != nil {
			return changed{}, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO cronhub.runner_bindings(runner_id,enrolled_by,generation) VALUES($1,$2,$3)`, c.id, actor.ID, ref.Generation)
		result.Token = ref.Token
		result.Expires = &ref.ExpiresAt
		return result, err
	}
	if err := c.machines.RevokeInTx(ctx, tx, intent); err != nil {
		return changed{}, err
	}
	if c.op == "reenroll" {
		ref, err := c.machines.CreateEnrollmentInTx(ctx, tx, intent)
		if err != nil {
			return changed{}, err
		}
		_, err = tx.Exec(ctx, `UPDATE cronhub.runner_bindings SET revoked_at=NULL,disabled_at=NULL,catalog='[]',capabilities='{}',profile='{}',generation=$2,enrolled_by=$3,version=version+1 WHERE runner_id=$1`, c.id, ref.Generation, actor.ID)
		result.Token = ref.Token
		result.Expires = &ref.ExpiresAt
		return result, err
	}
	_, err := tx.Exec(ctx, `UPDATE cronhub.runner_bindings SET revoked_at=coalesce(revoked_at,$2),disabled_at=CASE WHEN $3='disable' THEN coalesce(disabled_at,$2) ELSE disabled_at END,version=version+1 WHERE runner_id=$1`, c.id, c.now, c.op)
	return result, err
}
