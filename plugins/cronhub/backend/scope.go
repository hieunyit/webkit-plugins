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

func (s *cronhubGroupScopeProvider) groupsSQL() string {
	// Include persisted observation scopes for compatibility with deployments
	// that collected observations before binding runners to IAM groups.
	const observed = `SELECT DISTINCT scope_id AS id, scope_id::text AS name FROM cronhub.runners`
	if !s.p.deps.Capabilities.Has(module.CapGroupsPublic) {
		return observed
	}
	return `SELECT id,name FROM core_api.groups_public
		UNION ALL SELECT historic.id,historic.name FROM (` + observed + `) historic
		WHERE NOT EXISTS (SELECT FROM core_api.groups_public g WHERE g.id=historic.id)`
}

// scopeGetSQL is the keyed lookup behind Get ($1 = scope id; at most one row). The filter is inside each branch: the
// list query in groupsSQL builds DISTINCT scope_id over every runner first, which the load run measured at 4 ms per
// call at 100 runners.
//
// With groups_public the group wins; a scope id that is no group (a historic id whose group was deleted, or one only
// the runners ever knew) resolves from cronhub.runners with the id as its name. The runners branch is guarded by
// NOT EXISTS over the group lookup. That lookup is the CTE g, evaluated once and shared by both branches: the
// groups_public view runs core.plugin_may_read() on every reference, so spelling the guard as a second
// "SELECT FROM core_api.groups_public WHERE id=$1" doubled that work (and the key probe) on every miss, i.e. every
// historic or unknown scope. The two branches stay mutually exclusive, so the row does not depend on Append order.
func scopeGetSQL(withGroupsPublic bool) string {
	if withGroupsPublic {
		return scopeGetWithGroupsSQL
	}
	return scopeGetRunnersOnlySQL
}

const (
	scopeGetRunnersSQL     = `SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE scope_id=$1`
	scopeGetRunnersOnlySQL = `SELECT id,name FROM (` + scopeGetRunnersSQL + `) groups LIMIT 1`
	scopeGetWithGroupsSQL  = `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1)
		SELECT id,name FROM (SELECT id,name FROM g UNION ALL ` + scopeGetRunnersSQL + ` AND NOT EXISTS (SELECT FROM g)) groups LIMIT 1`
)

func (s *cronhubGroupScopeProvider) Get(ctx context.Context, id uuid.UUID) (*module.ScopeInfo, error) {
	if s.p == nil || s.p.deps.DB == nil {
		return nil, errDBNotConfigured
	}

	// The host resolves the scope of every authorization check (every runner request, every admin write) through
	// this method, so it is a keyed lookup (see scopeGetSQL).
	var info module.ScopeInfo
	err := s.p.deps.DB.QueryRow(ctx, scopeGetSQL(s.p.deps.Capabilities.Has(module.CapGroupsPublic)), id).Scan(&info.ID, &info.Name)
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
	rows, err := s.p.deps.DB.Query(ctx, `SELECT id,name FROM (`+s.groupsSQL()+`) groups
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
