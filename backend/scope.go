package backend

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

const (
	cronhubScopeKind      = "cronhub_group"
	cronhubReadPermission = "cronhub:read"
	maxScopeQueryLen      = 128
)

var (
	errDBNotConfigured = errors.New("cronhub: database not configured")
	trustedColumnRe    = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*)*$`)
	likeEscaper        = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
)

func checkObservationRead(ctx context.Context, authz module.Authz, rawScopeID string) error {
	if id, err := uuid.Parse(rawScopeID); err == nil && id.String() == rawScopeID {
		return authz.Check(ctx, cronhubReadPermission, &module.ScopeRef{
			Module: "cronhub",
			Kind:   cronhubScopeKind,
			ID:     id,
		})
	}
	return authz.Check(ctx, cronhubReadPermission, nil)
}

// Extensions registers CronHub module extensions.
func (p *Plugin) Extensions() module.Extensions {
	return module.Extensions{
		Scope: []module.ScopeProvider{
			&cronhubGroupScopeProvider{p: p},
		},
		Datasets: []module.DatasetProvider{
			summaryDataset{plugin: p, id: executionDaily},
			summaryDataset{plugin: p, id: runnerHealth},
		},
		MCPTools: []module.MCPToolProvider{p},
	}
}

type cronhubGroupScopeProvider struct {
	p *Plugin
}

func (s *cronhubGroupScopeProvider) Kind() string {
	return cronhubScopeKind
}

func (s *cronhubGroupScopeProvider) Label() module.I18n {
	return module.I18n{
		"en": "CronHub Group",
		"vi": "Nhóm CronHub",
	}
}

func (s *cronhubGroupScopeProvider) Get(ctx context.Context, id uuid.UUID) (*module.ScopeInfo, error) {
	if s.p == nil || s.p.deps.DB == nil {
		return nil, errDBNotConfigured
	}

	var info module.ScopeInfo
	err := s.p.deps.DB.QueryRow(
		ctx,
		`SELECT DISTINCT scope_id, scope_id::text
		 FROM cronhub.runners
		 WHERE scope_id = $1
		 LIMIT 1`,
		id,
	).Scan(&info.ID, &info.Name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, module.ErrNotFound
		}
		return nil, err
	}
	return &info, nil
}

func (s *cronhubGroupScopeProvider) List(ctx context.Context, q string, limit int) ([]module.ScopeInfo, error) {
	if s.p == nil || s.p.deps.DB == nil {
		return nil, errDBNotConfigured
	}

	if limit < 1 {
		limit = 1
	} else if limit > 100 {
		limit = 100
	}

	q = strings.TrimSpace(q)
	if len(q) > maxScopeQueryLen {
		return nil, nil
	}

	var (
		rows pgx.Rows
		err  error
	)
	if q == "" {
		rows, err = s.p.deps.DB.Query(
			ctx,
			`SELECT DISTINCT scope_id, scope_id::text
			 FROM cronhub.runners
			 ORDER BY scope_id::text
			 LIMIT $1`,
			limit,
		)
	} else {
		pattern := "%" + likeEscaper.Replace(q) + "%"
		rows, err = s.p.deps.DB.Query(
			ctx,
			`SELECT DISTINCT scope_id, scope_id::text
			 FROM cronhub.runners
			 WHERE scope_id::text ILIKE $1 ESCAPE '\'
			 ORDER BY scope_id::text
			 LIMIT $2`,
			pattern,
			limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []module.ScopeInfo
	for rows.Next() {
		var info module.ScopeInfo
		if err := rows.Scan(&info.ID, &info.Name); err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *cronhubGroupScopeProvider) Condition(column string, ids []uuid.UUID, argStart int) (string, []any) {
	if len(ids) == 0 || !trustedColumnRe.MatchString(column) {
		return "FALSE", nil
	}
	if argStart < 1 {
		argStart = 1
	}
	return fmt.Sprintf("%s = ANY($%d)", column, argStart), []any{ids}
}
