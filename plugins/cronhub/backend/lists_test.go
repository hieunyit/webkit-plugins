package backend

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// The paged lists answer scope, authorization and dependency failures as problem+json before touching the DB.
func TestListHandlersProblems(t *testing.T) {
	const scope = "11111111-1111-4111-8111-111111111111"
	cases := []struct {
		name, query string
		authz       module.Authz
		status      int
		code        string
	}{
		{"missing scope_id", "", &mockAuthz{}, 422, "validation_failed"},
		{"invalid scope_id", "scope_id=nope", &mockAuthz{}, 422, "validation_failed"},
		{"repeated scope_id", "scope_id=" + scope + "&scope_id=" + scope, &mockAuthz{}, 422, "validation_failed"},
		{"denied", "scope_id=" + scope, &mockAuthz{err: &module.PermissionError{Permission: "cronhub:read"}}, 403, "permission_denied"},
		{"authz infrastructure failure", "scope_id=" + scope, &mockAuthz{err: errors.New("authz down")}, 503, "unavailable"},
		{"no database", "scope_id=" + scope, &mockAuthz{}, 503, "unavailable"},
	}
	for _, spec := range listSpecs {
		for _, tc := range cases {
			t.Run(spec.path+"/"+tc.name, func(t *testing.T) {
				p := &Plugin{deps: module.Deps{Authz: tc.authz}}
				rec := httptest.NewRecorder()
				p.listHandler(spec)(rec, httptest.NewRequest(http.MethodGet, "/?"+tc.query, nil))
				decodeProblem(t, rec, tc.status, tc.code)
			})
		}
	}
}
