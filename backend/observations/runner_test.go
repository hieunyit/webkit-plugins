package observations

import (
	"errors"
	"testing"
)

func TestReconcileRunnerMismatch(t *testing.T) {
	prev := &Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1}
	next := Snapshot{ScopeID: "s1", RunnerID: "r2", Version: 2}
	if _, err := Reconcile("s1", "r1", prev, next); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("got err=%v, want ErrInvalidScope", err)
	}
}

func TestReconcileAddedEntry(t *testing.T) {
	prev := &Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1}
	next := Snapshot{
		ScopeID:  "s1",
		RunnerID: "r1",
		Version:  2,
		Entries: []Entry{{
			Source:   SourceUser,
			Ref:      "daily",
			Calendar: "0 3 * * *",
			TZ:       "Asia/Ho_Chi_Minh",
		}},
	}
	diff, err := Reconcile("s1", "r1", prev, next)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(diff.Added) != 1 {
		t.Fatalf("got len(Added)=%d, want 1", len(diff.Added))
	}
}
