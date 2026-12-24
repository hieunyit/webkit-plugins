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
	var sa uuid.UUID
	if c.op == "bind" {
		var errs []apierr.FieldError
		if !ident.MatchString(c.Name) {
			errs = append(errs, apierr.Field("/name", apierr.FieldInvalidFormat, "Invalid runner name"))
		}
		if !ident.MatchString(c.Env) || strings.ToLower(c.Env) != c.Env {
			errs = append(errs, apierr.Field("/env", apierr.FieldInvalidFormat, "Environment must be lowercase letters, digits, '.', '_' or '-'"))
		}
		if c.ServiceAccountID == nil || *c.ServiceAccountID == uuid.Nil {
			errs = append(errs, apierr.Field("/service_account_id", apierr.FieldRequired, "A service account is required"))
		}
		if len(errs) > 0 {
			return changed{}, apierr.Validation(errs...)
		}
		c.id = uuid.New()
		sa = *c.ServiceAccountID
		if _, err := tx.Exec(ctx, `INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES($1,$2,$3,$4)`, c.id, c.scope, c.Name, c.Env); err != nil {
			return changed{}, err
		}
	} else {
		var version governance.Version
		err := tx.QueryRow(ctx, `SELECT b.version,r.env,b.service_account_id FROM cronhub.runner_bindings b JOIN cronhub.runners r ON r.id=b.runner_id
 WHERE r.scope_id=$1 AND r.id=$2 FOR UPDATE OF b`, c.scope, c.id).Scan(&version, &c.Env, &sa)
		if err != nil {
			return changed{}, err
		}
		if version != c.version {
			return changed{}, governance.ErrStaleVersion
		}
	}
	intent := module.EnrollmentIntent{Human: module.HumanIntent{Permission: "cronhub:manage", Scope: &module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: c.scope}, RequireElevated: true}, RunnerID: c.id, ServiceAccountID: sa, Protocol: "1", Env: c.Env}
	result := changed{ID: c.id, Version: c.version + 1}
	if c.op == "bind" {
		ref, err := c.machines.CreateEnrollmentInTx(ctx, tx, intent)
		if err != nil {
			return changed{}, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO cronhub.runner_bindings(runner_id,service_account_id,generation) VALUES($1,$2,$3)`, c.id, sa, ref.Generation)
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
		_, err = tx.Exec(ctx, `UPDATE cronhub.runner_bindings SET revoked_at=NULL,disabled_at=NULL,catalog='[]',capabilities='{}',profile='{}',generation=$2,version=version+1 WHERE runner_id=$1`, c.id, ref.Generation)
		result.Token = ref.Token
		result.Expires = &ref.ExpiresAt
		return result, err
	}
	_, err := tx.Exec(ctx, `UPDATE cronhub.runner_bindings SET revoked_at=coalesce(revoked_at,$2),disabled_at=CASE WHEN $3='disable' THEN coalesce(disabled_at,$2) ELSE disabled_at END,version=version+1 WHERE runner_id=$1`, c.id, c.now, c.op)
	return result, err
}
