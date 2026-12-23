package backend

import "testing"

// Standard crud.md / module-authoring: PATCH routes are merge-patch only and require If-Match at the router.
func TestSettingsPatchUsesRouterMergePatchAndIfMatch(t *testing.T) {
	specs := controlSpecs(&Plugin{})
	spec, ok := specs["/cronhub/settings"]
	if !ok {
		t.Fatal("/cronhub/settings not registered")
	}
	if !spec.MergePatchOnly {
		t.Error("PATCH /cronhub/settings must use module.MergePatch()")
	}
	if !spec.IfMatch {
		t.Error("PATCH /cronhub/settings must use module.RequireIfMatch()")
	}
	if !spec.TransactionalReplay {
		t.Error("PATCH /cronhub/settings must stay TransactionalReplay")
	}
}
