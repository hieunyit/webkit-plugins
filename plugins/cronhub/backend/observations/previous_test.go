package observations

import (
	"errors"
	"testing"
)

func TestPreviousRunnerMismatch(t *testing.T) {
	prev := &Snapshot{ScopeID: "s1", RunnerID: "r2", Version: 1}
	next := Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 2}
	if _, err := Reconcile("s1", "r1", prev, next); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("got %v, want ErrInvalidScope", err)
	}
}
