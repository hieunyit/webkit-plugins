package backend

import (
	"errors"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// A denied Authz.Check stays 403; an infrastructure failure must surface as 503, not be swallowed as forbidden.
func TestAuthorizeSeparatesDenialFromInfrastructureFailure(t *testing.T) {
	scope := &module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind}
	ctx := t.Context()
	cases := []struct {
		name  string
		authz module.Authz
		want  error
	}{
		{"allowed", &mockAuthz{}, nil},
		{"denied", &mockAuthz{err: &module.PermissionError{Permission: "cronhub:read"}}, module.ErrPermissionDenied},
		{"infrastructure", &mockAuthz{err: errors.New("db down")}, errUnavailable},
		{"missing dependency", nil, errUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &Plugin{deps: module.Deps{Authz: tc.authz}}
			err := p.authorize(ctx, "cronhub:read", scope)
			if tc.want == nil && err != nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("authorize() = %v, want %v", err, tc.want)
			}
		})
	}
}
