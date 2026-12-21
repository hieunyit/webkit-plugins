package backend

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/dataset"
)

const (
	executionDaily = "cronhub.execution_daily"
	runnerHealth   = "cronhub.runner_health"
	offlineAfter   = 90 * time.Second
)

type summaryDataset struct {
	plugin *Plugin
	id     string
}

func (d summaryDataset) Dataset() module.DatasetSpec {
	label := func(vi, en string) module.I18n { return module.I18n{"vi": vi, "en": en} }
	spec := module.DatasetSpec{
		ID: d.id, Permissions: []string{cronhubReadPermission}, Scoped: true,
		Timeout: 3 * time.Second, NoCache: true,
	}
	switch d.id {
	case executionDaily:
		spec.Title = label("Lượt thực thi theo ngày", "Daily executions")
		spec.Description = label("Ngày tạo theo UTC. Một lượt có thể có cả đích lỗi và đích chưa rõ kết quả.", "UTC creation day. One execution may have both failed and unresolved targets.")
		spec.TimeDimension, spec.DefaultDays, spec.MaxDays, spec.MaxRows = "day", 7, 31, 32
		spec.Dimensions = []module.DatasetDimension{{Name: "day", Type: module.DatasetDate, Label: label("Ngày tạo (UTC)", "Created (UTC)")}}
		spec.Metrics = []module.DatasetMetric{
			{Name: "executions", Type: module.DatasetInteger, Aggregation: module.AggCountDistinct, Label: label("Lượt thực thi", "Executions")},
			{Name: "failing", Type: module.DatasetInteger, Aggregation: module.AggCountDistinct, Label: label("Có đích lỗi, quá hạn hoặc lỡ lịch", "With failed, timed out or missed targets")},
			{Name: "unknown", Type: module.DatasetInteger, Aggregation: module.AggCountDistinct, Label: label("Có đích chưa rõ kết quả", "With unresolved targets")},
		}
	case runnerHealth:
		spec.Title = label("Trạng thái kết nối máy", "Runner connectivity")
		spec.Description = label("Mất kết nối khi lần liên hệ cuối cách đây ít nhất 90 giây.", "Offline after at least 90 seconds without contact.")
		spec.MaxRows = 3
		status := module.DatasetDimension{Name: "status", Type: module.DatasetString, Label: label("Kết nối", "Connectivity"),
			Values:      []string{"online", "offline", "unknown"},
			ValueLabels: map[string]module.I18n{"online": label("Trực tuyến", "Online"), "offline": label("Mất kết nối", "Offline"), "unknown": label("Chưa rõ", "Unknown")},
		}
		spec.Dimensions = []module.DatasetDimension{status}
		spec.Filters = []module.DatasetFilter{{Name: status.Name, Label: status.Label, Type: status.Type, Values: status.Values}}
		spec.Metrics = []module.DatasetMetric{{Name: "runners", Type: module.DatasetInteger, Aggregation: module.AggCount, Label: label("Số máy", "Runners")}}
	}
	return spec
}

// Use the most recent attempt per target. A fan-out contributes at most one
// execution to each metric, including when several targets failed.
func (d summaryDataset) source(now time.Time) dataset.Source {
	if d.id == executionDaily {
		return dataset.Source{
			From: `cronhub.job_executions e
				JOIN cronhub.execution_targets t ON t.execution_id=e.id AND t.scope_id=e.scope_id
				JOIN LATERAL (
					SELECT status FROM cronhub.execution_attempts
					WHERE target_id=t.id ORDER BY attempt_no DESC LIMIT 1
				) latest ON true`,
			Time: "e.created_at", Columns: map[string]string{"day": "(e.created_at AT TIME ZONE 'UTC')::date"},
			Metrics: map[string]string{
				"executions": "count(DISTINCT e.id)",
				"failing":    "count(DISTINCT e.id) FILTER (WHERE latest.status IN ('failed','timed_out','missed'))",
				"unknown":    "count(DISTINCT e.id) FILTER (WHERE latest.status='unknown')",
			},
		}
	}
	return dataset.Source{
		From: "cronhub.runners e CROSS JOIN (SELECT $1::timestamptz AS as_of, $2::timestamptz AS cutoff) bounds",
		Args: []any{now, now.Add(-offlineAfter)},
		Columns: map[string]string{"status": `CASE WHEN e.last_seen_at IS NULL OR e.last_seen_at>bounds.as_of THEN 'unknown'
			WHEN e.last_seen_at<=bounds.cutoff THEN 'offline' ELSE 'online' END`},
		Metrics: map[string]string{"runners": "count(*)"},
	}
}

func (d summaryDataset) Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
	return d.query(ctx, q, nil)
}

// A dataset may aggregate across the actor's groups. A tool always supplies
// one explicit group and must also pass a direct check for that group.
func (d summaryDataset) query(ctx context.Context, q module.DatasetQuery, group *uuid.UUID) (*module.DatasetResult, error) {
	spec := d.Dataset()
	ctx, cancel := context.WithTimeout(ctx, spec.Timeout)
	defer cancel()
	deps := d.plugin.deps
	actor, ok := module.ActorFrom(ctx)
	if !ok || actor.ID == uuid.Nil || deps.Authz == nil {
		return nil, module.ErrPermissionDenied
	}
	set, err := deps.Authz.ScopeFilter(ctx, cronhubReadPermission, "cronhub."+cronhubScopeKind)
	if err != nil {
		return nil, err
	}
	if !set.All && len(set.IDs) == 0 {
		return nil, module.ErrPermissionDenied
	}
	if group != nil {
		if *group == uuid.Nil || (!set.All && !slices.Contains(set.IDs, *group)) {
			return nil, module.ErrPermissionDenied
		}
		scope := module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: *group}
		if err := deps.Authz.Check(ctx, cronhubReadPermission, &scope); err != nil {
			return nil, err
		}
		set = module.ScopeSet{IDs: []uuid.UUID{*group}}
	}
	if deps.Clock == nil {
		return nil, errors.New("cronhub: clock not configured")
	}
	now := deps.Clock.Now().UTC()
	q, err = spec.Normalize(q, now)
	if err != nil {
		return nil, err
	}
	src := d.source(now)
	if !set.All {
		predicate, args := (&cronhubGroupScopeProvider{}).Condition("e.scope_id", set.IDs, len(src.Args)+1)
		src.Where = []string{predicate}
		src.Args = append(src.Args, args...)
	}
	if deps.DB == nil {
		return nil, errDBNotConfigured
	}
	return dataset.Run(ctx, deps.DB, spec, q, src)
}
