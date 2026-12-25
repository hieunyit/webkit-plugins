package backend

import "testing"

// The routes that mint an enrollment token never let the host store their response.
func TestTokenRoutesAreNoReplayStore(t *testing.T) {
	specs := controlSpecs(&Plugin{})
	for _, path := range []string{"/cronhub/runners", "/cronhub/runners/{id}/reenroll"} {
		spec, ok := specs[path]
		if !ok {
			t.Fatalf("route %s not registered", path)
		}
		if !spec.NoReplayStore || !spec.TransactionalReplay {
			t.Errorf("%s: NoReplayStore=%v TransactionalReplay=%v, want both", path, spec.NoReplayStore, spec.TransactionalReplay)
		}
	}
	if specs["/cronhub/jobs"].NoReplayStore {
		t.Error("/cronhub/jobs must not be NoReplayStore: its response carries no secret")
	}
}
