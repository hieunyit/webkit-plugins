package backend

import (
	"context"
	"encoding/json"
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

// problem is the application/problem+json body of a failed response.
type problem struct {
	Code               string `json:"code"`
	Status             int    `json:"status"`
	RequiredPermission string `json:"required_permission"`
	Errors             []struct {
		Pointer   string `json:"pointer"`
		Parameter string `json:"parameter"`
		Code      string `json:"code"`
	} `json:"errors"`
}

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) problem {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d: %s", rec.Code, wantStatus, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("Content-Type = %q, want application/problem+json", ct)
	}
	var p problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if p.Code != wantCode || p.Status != wantStatus {
		t.Fatalf("problem = %+v, want code %q status %d", p, wantCode, wantStatus)
	}
	return p
}

// A real denial is 403 permission_denied naming the permission. An Authz infrastructure failure (or a missing
// Authz dependency) is 503 unavailable: it must never be disguised as forbidden.
func TestHandleGetObservationsAuthorization(t *testing.T) {
	validScope := "11111111-1111-4111-8111-111111111111"
	validRunner := "22222222-2222-4222-8222-222222222222"

	tests := []struct {
		name       string
		deps       module.Deps
		wantStatus int
		wantCode   string
	}{
		{"missing authz", module.Deps{}, http.StatusServiceUnavailable, "unavailable"},
		{"authz denies", module.Deps{Authz: &mockAuthz{err: &module.PermissionError{Permission: "cronhub:read"}}}, http.StatusForbidden, "permission_denied"},
		{"authz infrastructure failure", module.Deps{Authz: &mockAuthz{err: errors.New("authz store down")}}, http.StatusServiceUnavailable, "unavailable"},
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

			got := decodeProblem(t, rec, tc.wantStatus, tc.wantCode)
			if tc.wantStatus == http.StatusForbidden && got.RequiredPermission != "cronhub:read" {
				t.Fatalf("required_permission = %q, want cronhub:read", got.RequiredPermission)
			}
			if strings.Contains(rec.Body.String(), "authz store down") {
				t.Fatalf("response leaked the infrastructure error: %s", rec.Body.String())
			}
		})
	}
}

func TestHandleGetObservationsInvalidUUID(t *testing.T) {
	validUUID := "11111111-1111-4111-8111-111111111111"
	nonCanonicalUpper := "11111111-1111-4111-8111-11111111111A"
	nonCanonicalNoHyphens := "11111111111141118111111111111111"

	tests := []struct {
		name      string
		query     string
		parameter string
	}{
		{name: "missing scope_id", query: "runner_id=" + validUUID, parameter: "scope_id"},
		{name: "missing runner_id", query: "scope_id=" + validUUID, parameter: "runner_id"},
		{name: "invalid scope_id", query: "scope_id=not-a-uuid&runner_id=" + validUUID, parameter: "scope_id"},
		{name: "invalid runner_id", query: "scope_id=" + validUUID + "&runner_id=not-a-uuid", parameter: "runner_id"},
		{name: "uppercase non-canonical scope_id", query: "scope_id=" + nonCanonicalUpper + "&runner_id=" + validUUID, parameter: "scope_id"},
		{name: "no-hyphen non-canonical runner_id", query: "scope_id=" + validUUID + "&runner_id=" + nonCanonicalNoHyphens, parameter: "runner_id"},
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

			got := decodeProblem(t, rec, http.StatusUnprocessableEntity, "validation_failed")
			if len(got.Errors) != 1 || got.Errors[0].Parameter != tc.parameter || got.Errors[0].Code != "invalid_format" && got.Errors[0].Code != "required" {
				t.Fatalf("errors = %+v, want one error on parameter %q", got.Errors, tc.parameter)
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

		decodeProblem(t, rec, http.StatusUnprocessableEntity, "validation_failed")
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

		decodeProblem(t, rec, http.StatusInternalServerError, "internal")
		if strings.Contains(rec.Body.String(), "secret connection string") {
			t.Fatalf("response leaked internal error: %s", rec.Body.String())
		}
	})
}
