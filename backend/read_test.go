package backend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend/observations"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

type mockAuthz struct {
	module.Authz
	err      error
	gotPerm  string
	gotScope any
}

func (m *mockAuthz) Check(_ context.Context, perm string, scope *module.ScopeRef) error {
	m.gotPerm = perm
	m.gotScope = scope
	return m.err
}

type mockTxRunner struct {
	err error
}

func (m *mockTxRunner) WithTx(_ context.Context, _ func(pgx.Tx) error) error {
	return m.err
}

func TestHandleGetObservationsForbidden(t *testing.T) {
	validScope := "11111111-1111-4111-8111-111111111111"
	validRunner := "22222222-2222-4222-8222-222222222222"

	tests := []struct {
		name string
		deps module.Deps
	}{
		{
			name: "nil authz",
			deps: module.Deps{},
		},
		{
			name: "authz denied",
			deps: module.Deps{
				Authz: &mockAuthz{err: errors.New("missing permission")},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := &Plugin{}
			if err := p.Init(context.Background(), tc.deps); err != nil {
				t.Fatalf("Init() error = %v", err)
			}

			req := httptest.NewRequest(http.MethodGet, "/cronhub/observations?scope_id="+validScope+"&runner_id="+validRunner, nil)
			rec := httptest.NewRecorder()

			p.handleGetObservations(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
			}
		})
	}
}

func TestHandleGetObservationsInvalidUUID(t *testing.T) {
	validUUID := "11111111-1111-4111-8111-111111111111"
	nonCanonicalUpper := "11111111-1111-4111-8111-11111111111A"
	nonCanonicalNoHyphens := "11111111111141118111111111111111"

	tests := []struct {
		name  string
		query string
	}{
		{name: "missing scope_id", query: "runner_id=" + validUUID},
		{name: "missing runner_id", query: "scope_id=" + validUUID},
		{name: "invalid scope_id", query: "scope_id=not-a-uuid&runner_id=" + validUUID},
		{name: "invalid runner_id", query: "scope_id=" + validUUID + "&runner_id=not-a-uuid"},
		{name: "uppercase non-canonical scope_id", query: "scope_id=" + nonCanonicalUpper + "&runner_id=" + validUUID},
		{name: "no-hyphen non-canonical runner_id", query: "scope_id=" + validUUID + "&runner_id=" + nonCanonicalNoHyphens},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			authz := &mockAuthz{}
			p := &Plugin{}
			if err := p.Init(context.Background(), module.Deps{
				Authz: authz,
				Tx:    &mockTxRunner{},
			}); err != nil {
				t.Fatalf("Init() error = %v", err)
			}

			req := httptest.NewRequest(http.MethodGet, "/cronhub/observations?"+tc.query, nil)
			rec := httptest.NewRecorder()

			p.handleGetObservations(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if authz.gotPerm != "cronhub:read" {
				t.Fatalf("authz perm = %q, want %q", authz.gotPerm, "cronhub:read")
			}
		})
	}
}

func TestHandleGetObservationsStoreErrors(t *testing.T) {
	validScope := "11111111-1111-4111-8111-111111111111"
	validRunner := "22222222-2222-4222-8222-222222222222"

	t.Run("invalid scope error", func(t *testing.T) {
		p := &Plugin{}
		if err := p.Init(context.Background(), module.Deps{
			Authz: &mockAuthz{},
			Tx:    &mockTxRunner{err: observations.ErrInvalidScope},
		}); err != nil {
			t.Fatalf("Init() error = %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "/cronhub/observations?scope_id="+validScope+"&runner_id="+validRunner, nil)
		rec := httptest.NewRecorder()

		p.handleGetObservations(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
	})

	t.Run("db error is not leaked", func(t *testing.T) {
		p := &Plugin{}
		if err := p.Init(context.Background(), module.Deps{
			Authz: &mockAuthz{},
			Tx:    &mockTxRunner{err: errors.New("pg: secret connection string")},
		}); err != nil {
			t.Fatalf("Init() error = %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "/cronhub/observations?scope_id="+validScope+"&runner_id="+validRunner, nil)
		rec := httptest.NewRecorder()

		p.handleGetObservations(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if strings.Contains(rec.Body.String(), "secret connection string") {
			t.Fatalf("response leaked internal error: %s", rec.Body.String())
		}
	})
}
