package backend

import (
	"os"
	"testing"
)

// The clock-skew tolerance of the dispatch job (dispatchSkewTolerance) makes dispatch record the next minute's tick, and
// hide it from claims, whenever the wall clock is in the last seconds of a minute. Tests that dispatch on the real clock
// and then claim or count executions would depend on the wall-clock second, so the suite runs without the tolerance; the
// skew tests (dispatch_skew_db_test.go) turn it on explicitly, with the clock pinned.
func TestMain(m *testing.M) {
	dispatchSkewTolerance = 0
	os.Exit(m.Run())
}
