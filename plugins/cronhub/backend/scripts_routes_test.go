package backend_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend"
)

func TestScriptRoutesAreRegisteredOnce(t *testing.T) {
	want := map[string]string{
		"POST /cronhub/scripts":                                "cronhub:write",
		"POST /cronhub/scripts/{id}/versions":                  "cronhub:write",
		"POST /cronhub/scripts/{id}/archive":                   "cronhub:write",
		"POST /cronhub/scripts/{id}/versions/{version}/revoke": "cronhub:manage",
		"GET /cronhub/scripts":                                 "cronhub:read",
		"GET /cronhub/scripts/{id}":                            "cronhub:read",
		"GET /cronhub/scripts/{id}/versions":                   "cronhub:read",
		"GET /cronhub/scripts/{id}/versions/{version}":         "cronhub:read",
		"GET /cronhub/scripts/{id}/versions/{version}/diff":    "cronhub:read",
	}
	router := &stubRouter{}
	backend.New().Routes(router)
	got := map[string]string{}
	for _, route := range router.routes {
		if strings.HasPrefix(route.path, "/cronhub/scripts") {
			key := route.method + " " + route.path
			if _, dup := got[key]; dup {
				t.Errorf("%s registered twice", key)
			}
			got[key] = route.spec.Perms[0]
			if route.method == "POST" && !route.spec.TransactionalReplay {
				t.Errorf("%s must be TransactionalReplay", key)
			}
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("routes\n got %v\nwant %v", got, want)
	}
}
