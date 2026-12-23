package backend

import (
	"context"
	"encoding/json"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend/observations"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

type testReadTx struct {
	tx pgx.Tx
}

func (t *testReadTx) WithTx(_ context.Context, fn func(pgx.Tx) error) error {
	return fn(t.tx)
}

func TestHandleGetObservationsOK(t *testing.T) {
	dsn := testdb.Reset(t)
	testdb.Seed(t, dsn)

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer conn.Close(ctx)

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("conn.Begin: %v", err)
	}
	defer tx.Rollback(ctx)

	const (
		scope  = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1"
		runner = "11111111-1111-1111-1111-111111111101"
	)

	p := &Plugin{
		deps: module.Deps{
			Authz: &mockAuthz{},
			Tx:    &testReadTx{tx: tx},
		},
	}

	url := "/cronhub/observations?scope_id=" + scope + "&runner_id=" + runner

	// Initial GET: version 0, empty entries.
	req := httptest.NewRequest(http.MethodGet, url, nil)
	w := httptest.NewRecorder()
	p.handleGetObservations(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("initial GET status = %d, want 200: %s", w.Code, w.Body.String())
	}

	var resp observationsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal initial response: %v", err)
	}
	if resp.Version != 0 {
		t.Fatalf("initial Version = %d, want 0", resp.Version)
	}
	if len(resp.Entries) != 0 {
		t.Fatalf("initial len(Entries) = %d, want 0", len(resp.Entries))
	}

	// Apply snapshot with 1 entry.
	_, err = observations.NewStore().Apply(ctx, tx, scope, runner, observations.Snapshot{
		ScopeID:  scope,
		RunnerID: runner,
		Version:  1,
		Entries: []observations.Entry{
			{
				Source:   observations.SourceUser,
				Ref:      "daily",
				Calendar: "0 1 * * *",
				TZ:       "UTC",
			},
		},
	})
	if err != nil {
		t.Fatalf("observations.Apply: %v", err)
	}

	// Second GET: version 1, 1 entry with Ref == "daily".
	req = httptest.NewRequest(http.MethodGet, url, nil)
	w = httptest.NewRecorder()
	p.handleGetObservations(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("second GET status = %d, want 200: %s", w.Code, w.Body.String())
	}

	resp = observationsResponse{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal second response: %v", err)
	}
	if resp.Version != 1 {
		t.Fatalf("second Version = %d, want 1", resp.Version)
	}
	if len(resp.Entries) != 1 {
		t.Fatalf("second len(Entries) = %d, want 1", len(resp.Entries))
	}
	if resp.Entries[0].Ref != "daily" {
		t.Fatalf("Entries[0].Ref = %q, want %q", resp.Entries[0].Ref, "daily")
	}
}
