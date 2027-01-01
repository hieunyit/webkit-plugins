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

// authorizeObservations checks cronhub:read on the canonical scope_id, or system-wide when scope_id is absent or
// malformed (the handler then answers 422 after the access decision). Denials are 403, infrastructure failures 503.
func (p *Plugin) authorizeObservations(ctx context.Context, rawScopeID string) error {
	if id, err := uuid.Parse(rawScopeID); err == nil && id.String() == rawScopeID {
		return p.authorize(ctx, cronhubReadPermission, &module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: id})
	}
	return p.authorize(ctx, cronhubReadPermission, nil)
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
		Notifications: []module.NotificationType{{
			Code:            incidentNotificationType,
			Label:           module.I18n{"vi": "Sự cố CronHub mới", "en": "New CronHub incident"},
			DefaultChannels: []string{"in_app"},
		}},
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

// GroupScope tells the core that a cronhub_group scope id is an IAM group id: the core revokes the runners' credentials
// of a deleted group in the deletion transaction and publishes scope.deleted (see scope_deleted.go).
func (s *cronhubGroupScopeProvider) GroupScope() bool { return true }

var _ module.GroupScope = (*cronhubGroupScopeProvider)(nil)

// groupsSQL lists the live workspaces: the groups the core knows. A deleted group is gone from every answer (its jobs
// are paused by scope_deleted.go, its data stays until retention), and so is an id only the runners ever knew.
const groupsSQL = `SELECT id,name FROM core_api.groups_public`

// scopeGetSQL is the keyed lookup behind Get ($1 = scope id; at most one row), a live group only. The host resolves the
// scope of every authorization check (every runner request, every admin write) through it.
const scopeGetSQL = `SELECT id,name FROM core_api.groups_public WHERE id=$1`

func (s *cronhubGroupScopeProvider) Get(ctx context.Context, id uuid.UUID) (*module.ScopeInfo, error) {
	if s.p == nil || s.p.deps.DB == nil {
		return nil, errDBNotConfigured
	}

	// The host resolves the scope of every authorization check (every runner request, every admin write) through
	// this method, so it is a keyed lookup (see scopeGetSQL).
	var info module.ScopeInfo
	err := s.p.deps.DB.QueryRow(ctx, scopeGetSQL, id).Scan(&info.ID, &info.Name)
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

	return s.search(ctx, q, limit, nil)
}

// search lists scope objects by name or id, optionally restricted to ids (the scopes an actor holds a permission
// on). The caller bounds limit.
func (s *cronhubGroupScopeProvider) search(ctx context.Context, q string, limit int, ids []uuid.UUID) ([]module.ScopeInfo, error) {
	pattern := "%" + likeEscaper.Replace(q) + "%"
	restrict := ""
	args := []any{pattern, limit}
	if ids != nil {
		restrict = " AND id = ANY($3)"
		args = append(args, ids)
	}
	rows, err := s.p.deps.DB.Query(ctx, `SELECT id,name FROM (`+groupsSQL+`) groups
		WHERE (name ILIKE $1 ESCAPE '\' OR id::text ILIKE $1 ESCAPE '\')`+restrict+`
		ORDER BY name,id LIMIT $2`, args...)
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
