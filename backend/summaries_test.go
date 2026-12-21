package backend

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5/pgxpool"
)

type scopedTestAuthz struct{ allowed map[uuid.UUID]bool }

func (a scopedTestAuthz) Check(_ context.Context, permission string, scope *module.ScopeRef) error {
	if permission != cronhubReadPermission || scope == nil || scope.Module != "cronhub" ||
		scope.Kind != cronhubScopeKind || !a.allowed[scope.ID] {
		return &module.PermissionError{Permission: permission}
	}
	return nil
}

func (a scopedTestAuthz) ScopeFilter(_ context.Context, permission, kind string) (module.ScopeSet, error) {
	if permission != cronhubReadPermission || kind != "cronhub."+cronhubScopeKind {
		return module.ScopeSet{}, module.ErrPermissionDenied
	}
	ids := make([]uuid.UUID, 0, len(a.allowed))
	for id := range a.allowed {
		ids = append(ids, id)
	}
	return module.ScopeSet{IDs: ids}, nil
}

func TestCronHubSummaryDatasetSpecs(t *testing.T) {
	for _, id := range []string{executionDaily, runnerHealth} {
		spec := (summaryDataset{plugin: &Plugin{}, id: id}).Dataset()
		if err := spec.Validate(); err != nil {
			t.Errorf("%s: invalid dataset spec: %v", id, err)
		}
		if !spec.Scoped || spec.MaxRows < 1 || spec.MaxRows > 32 || len(spec.Permissions) != 1 || spec.Permissions[0] != cronhubReadPermission {
			t.Errorf("%s: unsafe scope, row limit or permission: %+v", id, spec)
		}
		allowed := map[string]bool{"day": true, "status": true, "executions": true, "failing": true, "unknown": true, "runners": true}
		for _, dimension := range spec.Dimensions {
			if !allowed[dimension.Name] {
				t.Errorf("%s: unexpected output dimension %q", id, dimension.Name)
			}
		}
		for _, metric := range spec.Metrics {
			if !allowed[metric.Name] {
				t.Errorf("%s: unexpected output metric %q", id, metric.Name)
			}
		}
	}
}

func TestCronHubMCPToolsValidateAndEnforceOneScope(t *testing.T) {
	groupA, groupB := uuid.New(), uuid.New()
	plugin := &Plugin{}
	tools := plugin.MCPTools()
	if len(tools) != 2 {
		t.Fatalf("got %d MCP tool providers, want 2", len(tools))
	}
	wantNames := map[string]bool{"list_failing_runs": true, "list_offline_runners": true}
	for _, tool := range tools {
		if !wantNames[tool.Name] || !tool.ReadOnly || tool.Permission != cronhubReadPermission {
			t.Errorf("unexpected tool contract: %+v", tool)
		}
		delete(wantNames, tool.Name)
		valid, _ := json.Marshal(map[string]string{"scope_id": groupA.String()})
		if err := tool.Validate(valid); err != nil {
			t.Errorf("%s rejected canonical scope: %v", tool.Name, err)
		}
		for _, raw := range [][]byte{
			[]byte(`{}`),
			[]byte(`{"scope_id":"` + groupA.String() + `","other":true}`),
			[]byte(`{"scope_id":"` + groupA.String() + `","scope_id":"` + groupA.String() + `"}`),
			[]byte(`{"scope_id":null}`),
			[]byte(`{"scope_id":"` + uuid.Nil.String() + `"}`),
			[]byte(`{"scope_id":"` + groupA.String() + `"} {}`),
		} {
			if err := tool.Validate(raw); err == nil {
				t.Errorf("%s accepted invalid input %s", tool.Name, raw)
			}
		}

		plugin.deps.Authz = scopedTestAuthz{allowed: map[uuid.UUID]bool{groupA: true}}
		plugin.deps.Clock = module.ClockFunc(func() time.Time { return time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC) })
		ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
		outside, _ := json.Marshal(map[string]string{"scope_id": groupB.String()})
		if _, err := tool.Call(ctx, outside); !errors.Is(err, module.ErrPermissionDenied) {
			t.Errorf("%s read an unauthorized group: %v", tool.Name, err)
		}
		inside, _ := json.Marshal(map[string]string{"scope_id": groupA.String()})
		if _, err := tool.Call(ctx, inside); !errors.Is(err, errDBNotConfigured) {
			t.Errorf("%s authorized group did not proceed to the DB boundary: %v", tool.Name, err)
		}
	}
	if len(wantNames) != 0 {
		t.Fatalf("missing tool(s): %v", wantNames)
	}
}

func TestCronHubSummaryQueriesAreScopeBounded(t *testing.T) {
	groupA, groupB := uuid.New(), uuid.New()
	plugin := &Plugin{}
	plugin.deps.Authz = scopedTestAuthz{allowed: map[uuid.UUID]bool{groupA: true}}
	plugin.deps.Clock = module.ClockFunc(func() time.Time { return time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC) })
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
	for _, id := range []string{executionDaily, runnerHealth} {
		d := summaryDataset{plugin: plugin, id: id}
		if _, err := d.query(ctx, module.DatasetQuery{}, &groupB); !errors.Is(err, module.ErrPermissionDenied) {
			t.Errorf("%s queried another scope: %v", id, err)
		}
		if _, err := d.query(ctx, module.DatasetQuery{}, &groupA); !errors.Is(err, errDBNotConfigured) {
			t.Errorf("%s did not pass authorized scope to DB boundary: %v", id, err)
		}
	}
}

func TestRunnerHealthDatasetAndMCPApplyDatabaseScope(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	groupA, groupB := uuid.New(), uuid.New()
	rows := []struct {
		id, scope uuid.UUID
		name      string
		lastSeen  time.Time
	}{
		{uuid.New(), groupA, "cronhub-test-a-old", now.Add(-2 * time.Minute)},
		{uuid.New(), groupA, "cronhub-test-a-recent", now.Add(-30 * time.Second)},
		{uuid.New(), groupB, "cronhub-test-b-old", now.Add(-2 * time.Minute)},
	}
	defer func() {
		_, _ = db.Exec(ctx, `DELETE FROM cronhub.runners WHERE scope_id = ANY($1::uuid[])`, []uuid.UUID{groupA, groupB})
	}()
	for _, row := range rows {
		if _, err := db.Exec(ctx, `INSERT INTO cronhub.runners(id,scope_id,name,env,last_seen_at) VALUES($1,$2,$3,'test',$4)`,
			row.id, row.scope, row.name, row.lastSeen); err != nil {
			t.Fatal(err)
		}
	}

	plugin := &Plugin{}
	plugin.deps.DB = db
	plugin.deps.Authz = scopedTestAuthz{allowed: map[uuid.UUID]bool{groupA: true}}
	plugin.deps.Clock = module.ClockFunc(func() time.Time { return now })
	ctx = module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New()})
	result, err := (summaryDataset{plugin: plugin, id: runnerHealth}).Query(ctx, module.DatasetQuery{
		GroupBy: []string{"status"}, Metrics: []string{"runners"}, Limit: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, row := range result.Rows {
		counts[row[0].(string)] = row[1].(int64)
	}
	if counts["offline"] != 1 || counts["online"] != 1 || counts["unknown"] != 0 {
		t.Fatalf("scope A dataset included wrong counts (scope B has an extra offline runner): %#v", counts)
	}

	var offline module.MCPTool
	for _, candidate := range plugin.MCPTools() {
		if candidate.Name == "list_offline_runners" {
			offline = candidate
		}
	}
	input, _ := json.Marshal(map[string]string{"scope_id": groupA.String()})
	value, err := offline.Call(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	mcpResult, ok := value.(*module.DatasetResult)
	if !ok || len(mcpResult.Rows) != 1 || mcpResult.Rows[0][0] != int64(1) {
		t.Fatalf("MCP summary did not return the single authorized offline count: %#v", value)
	}
}
