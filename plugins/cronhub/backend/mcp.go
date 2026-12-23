package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

var (
	errInvalidToolScope           = errors.New("cronhub: expected a single canonical scope_id")
	errDatasetRegistryUnavailable = errors.New("cronhub: dataset registry unavailable")
)

// Decode exactly one field. Reject repeated keys, alternate spellings, null,
// trailing values and arbitrary filters even if a caller bypasses Validate.
func toolScope(raw json.RawMessage) (uuid.UUID, error) {
	if len(raw) > 256 {
		return uuid.Nil, errInvalidToolScope
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return uuid.Nil, errInvalidToolScope
	}
	if tok, err := dec.Token(); err != nil || tok != "scope_id" {
		return uuid.Nil, errInvalidToolScope
	}
	var value string
	if err := dec.Decode(&value); err != nil || dec.More() {
		return uuid.Nil, errInvalidToolScope
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return uuid.Nil, errInvalidToolScope
	}
	if _, err := dec.Token(); err != io.EOF {
		return uuid.Nil, errInvalidToolScope
	}
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil || id.String() != value {
		return uuid.Nil, errInvalidToolScope
	}
	return id, nil
}

// MCP tools share the dataset authorization and SQL but expose only a fixed
// aggregate per group. No object identifiers or raw fields are returned.
func (p *Plugin) MCPTools() []module.MCPTool {
	makeTool := func(name, description, id string, query module.DatasetQuery) module.MCPTool {
		return module.MCPTool{
			Name: name, Description: description, Permission: cronhubReadPermission, ReadOnly: true,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"scope_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36}},"required":["scope_id"],"additionalProperties":false}`),
			Validate:    func(raw json.RawMessage) error { _, err := toolScope(raw); return err },
			Call: func(ctx context.Context, raw json.RawMessage) (any, error) {
				group, err := toolScope(raw)
				if err != nil {
					return nil, err
				}
				actor, ok := module.ActorFrom(ctx)
				if !ok || actor.ID == uuid.Nil || p.deps.Authz == nil {
					return nil, module.ErrPermissionDenied
				}
				scope := module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: group}
				if err := p.deps.Authz.Check(ctx, cronhubReadPermission, &scope); err != nil {
					return nil, err
				}
				if p.deps.Datasets == nil {
					return nil, errDatasetRegistryUnavailable
				}
				q := query
				q.Filters = append(slices.Clone(query.Filters), module.DatasetFilterValue{
					Field: scopeIDFilter, Op: module.FilterEq, Values: []string{group.String()},
				})
				return p.deps.Datasets.Query(ctx, id, q)
			},
		}
	}
	return []module.MCPTool{
		makeTool("list_failing_runs", "Count executions with a failed, timed out or missed target by UTC creation day for the last seven calendar days, including today, in one CronHub group.",
			executionDaily, module.DatasetQuery{GroupBy: []string{"day"}, Metrics: []string{"failing"}, Limit: 7}),
		makeTool("list_offline_runners", "Count runners in one CronHub group last seen at least 90 seconds ago. Unknown contact times are excluded.",
			runnerHealth, module.DatasetQuery{Filters: []module.DatasetFilterValue{{Field: "status", Values: []string{"offline"}}}, Limit: 1}),
		p.incidentListTool(), p.incidentGetTool(), p.scriptListTool(), p.revisionSummaryTool(),
	}
}
