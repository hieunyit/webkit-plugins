package main

import (
	"strings"
	"testing"
)

// A nit of the review: --no-restart on an already switched runner.

// ---- nit: --no-restart on a host whose runner already has what the unit says prints no false promise

func TestCatalogLauncherFlipNoRestartOnAnAlreadySwitchedRunnerSaysNothingIsPending(t *testing.T) {
	f := newFlipRun(t)
	f.runningProcess(capsNone) // a Phase 2 or Phase 3 runner: no CAP_SETUID
	if err := f.flip(false, true); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	out := f.out.String()
	if strings.Contains(out, "takes effect at its next start") || !strings.Contains(out, "nothing to restart (--no-restart)") {
		t.Fatalf("output:\n%s", out)
	}
	// A runner that still holds the capabilities does have a change pending.
	f = newFlipRun(t)
	f.runningProcess(capsShipped)
	if err := f.flip(false, true); err != nil || !strings.Contains(f.out.String(), "takes effect at its next start") {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	// A runner that is not running has nothing running to compare: the old message.
	f = newFlipRun(t)
	f.setProp("ActiveState "+runnerUnit, "inactive")
	if err := f.flip(false, true); err != nil || !strings.Contains(f.out.String(), "takes effect at its next start") {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
}
