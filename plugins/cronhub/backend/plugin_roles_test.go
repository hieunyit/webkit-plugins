package backend

import (
	"slices"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// Default role grants must stay least-privilege: viewers never write, editors never approve or manage,
// and the machine permission is not granted to any human role.
func TestDefaultRoleGrantsAreLeastPrivilege(t *testing.T) {
	want := map[string][]string{
		"cronhub:read":     {module.RoleOwner, module.RoleEditor, module.RoleViewer},
		"cronhub:logs":     {module.RoleOwner, module.RoleEditor, module.RoleViewer},
		"cronhub:download": {module.RoleOwner, module.RoleEditor},
		"cronhub:write":    {module.RoleOwner, module.RoleEditor},
		"cronhub:run":      {module.RoleOwner, module.RoleEditor},
		"cronhub:approve":  {module.RoleOwner},
		"cronhub:publish":  {module.RoleOwner},
		"cronhub:cancel":   {module.RoleOwner},
		"cronhub:manage":   {module.RoleOwner},
		"cronhub:runner":   nil,
	}
	for _, perm := range (&Plugin{}).Permissions() {
		roles, ok := want[perm.Code]
		if !ok {
			t.Errorf("unexpected permission %s", perm.Code)
			continue
		}
		got := slices.Clone(perm.DefaultRoles)
		slices.Sort(got)
		slices.Sort(roles)
		if !slices.Equal(got, roles) {
			t.Errorf("%s default roles = %v, want %v", perm.Code, got, roles)
		}
		delete(want, perm.Code)
	}
	for code := range want {
		t.Errorf("permission %s missing", code)
	}
}
