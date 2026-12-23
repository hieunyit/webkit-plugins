package backend

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

func TestCheckObservationRead_ValidCanonicalUUID(t *testing.T) {
	id := uuid.MustParse("550e8400-e29b-41d4-a716-446655440000")
	authz := &mockAuthz{}

	if err := (&Plugin{deps: module.Deps{Authz: authz}}).authorizeObservations(context.Background(), id.String()); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if authz.gotPerm != "cronhub:read" {
		t.Fatalf("expected perm cronhub:read, got %q", authz.gotPerm)
	}
	ref, ok := authz.gotScope.(*module.ScopeRef)
	if !ok || ref == nil {
		t.Fatalf("expected *module.ScopeRef, got %T (%v)", authz.gotScope, authz.gotScope)
	}
	if ref.Module != "cronhub" || ref.Kind != "cronhub_group" || ref.ID != id {
		t.Fatalf("unexpected ScopeRef: %+v", ref)
	}
}

func TestCheckObservationRead_InvalidOrEmptyUUIDUsesNilScope(t *testing.T) {
	cases := []string{
		"",
		"not-a-uuid",
		"550e8400e29b41d4a716446655440000",
		"550E8400-E29B-41D4-A716-446655440000",
	}

	for _, raw := range cases {
		authz := &mockAuthz{}
		if err := (&Plugin{deps: module.Deps{Authz: authz}}).authorizeObservations(context.Background(), raw); err != nil {
			t.Fatalf("raw=%q: expected nil error, got %v", raw, err)
		}
		if authz.gotPerm != "cronhub:read" {
			t.Fatalf("raw=%q: expected perm cronhub:read, got %q", raw, authz.gotPerm)
		}
		if authz.gotScope != (*module.ScopeRef)(nil) {
			t.Fatalf("raw=%q: expected nil scope, got %#v", raw, authz.gotScope)
		}
	}
}

func TestCheckObservationRead_Denied(t *testing.T) {
	errDenied := &module.PermissionError{Permission: "cronhub:read"}

	for _, raw := range []string{"", "550e8400-e29b-41d4-a716-446655440000"} {
		authz := &mockAuthz{err: errDenied}
		err := (&Plugin{deps: module.Deps{Authz: authz}}).authorizeObservations(context.Background(), raw)
		if !errors.Is(err, errDenied) {
			t.Fatalf("raw=%q: expected %v, got %v", raw, errDenied, err)
		}
	}
}

func TestPluginExtensionsAndScopeProvider(t *testing.T) {
	p := &Plugin{}
	ext := p.Extensions()
	if len(ext.Scope) != 1 {
		t.Fatalf("expected 1 scope provider, got %d", len(ext.Scope))
	}
	sp := ext.Scope[0]
	if sp.Kind() != "cronhub_group" {
		t.Fatalf("expected kind cronhub_group, got %q", sp.Kind())
	}
	if len(sp.Label()) == 0 {
		t.Fatal("expected non-empty label map")
	}
	if len(ext.Datasets) != 2 || len(ext.MCPTools) != 1 {
		t.Fatalf("expected two aggregate datasets and one read-only MCP provider, got %d datasets and %d MCP providers", len(ext.Datasets), len(ext.MCPTools))
	}
}

func TestScopeProvider_Condition(t *testing.T) {
	sp := (&Plugin{}).Extensions().Scope[0]
	id1 := uuid.New()
	id2 := uuid.New()

	cond, args := sp.Condition("scope_id", nil, 1)
	if !strings.EqualFold(cond, "FALSE") || len(args) != 0 {
		t.Fatalf("empty nil ids: got (%q, %v)", cond, args)
	}

	cond, args = sp.Condition("scope_id", []uuid.UUID{}, 2)
	if !strings.EqualFold(cond, "FALSE") || len(args) != 0 {
		t.Fatalf("empty slice ids: got (%q, %v)", cond, args)
	}

	cond, args = sp.Condition("scope_id; DROP TABLE cronhub.runners", []uuid.UUID{id1}, 1)
	if !strings.EqualFold(cond, "FALSE") || len(args) != 0 {
		t.Fatalf("untrusted column: got (%q, %v)", cond, args)
	}

	cond, args = sp.Condition("scope_id", []uuid.UUID{id1, id2}, 1)
	if cond != "scope_id = ANY($1)" {
		t.Fatalf("expected 'scope_id = ANY($1)', got %q", cond)
	}
	if len(args) != 1 {
		t.Fatalf("expected 1 arg, got %d", len(args))
	}

	cond, args = sp.Condition("r.scope_id", []uuid.UUID{id1}, 3)
	if cond != "r.scope_id = ANY($3)" {
		t.Fatalf("expected 'r.scope_id = ANY($3)', got %q", cond)
	}
	if len(args) != 1 {
		t.Fatalf("expected 1 arg, got %d", len(args))
	}
}

func TestScopeProvider_NilDBReturnsError(t *testing.T) {
	sp := (&Plugin{}).Extensions().Scope[0]
	if _, err := sp.Get(context.Background(), uuid.New()); err == nil {
		t.Fatal("expected error from Get when DB is nil")
	}
	if _, err := sp.List(context.Background(), "", 10); err == nil {
		t.Fatal("expected error from List when DB is nil")
	}
}
