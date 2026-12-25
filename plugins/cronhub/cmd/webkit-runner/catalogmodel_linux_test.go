package main

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
)

// probe is a capability-probe seam that counts its calls.
type probe struct {
	setuid bool // CAP_SETUID in the effective set
	bnd    bool // ... and in the bounding set (systemd 255 with User=: bounding yes, effective no)
	err    error
	calls  int
}

func (p *probe) hasSetuid() (procCaps, error) {
	p.calls++
	return procCaps{effSetuid: p.setuid, bndSetuid: p.bnd || p.setuid}, p.err
}

// The order of runner-privilege.md 3.1: runner.json's catalog_exec wins; otherwise the capability decides; in_process
// without CAP_SETUID refuses to start.
func TestResolveCatalogModelMatrix(t *testing.T) {
	for _, tc := range []struct {
		catalogExec string
		setuid      bool
		want        string // "" = refused
		probed      bool
	}{
		{"", true, catalogExecInProcess, true},
		{"", false, catalogExecLauncher, true},
		{catalogExecInProcess, true, catalogExecInProcess, true},
		{catalogExecInProcess, false, "", true},
		{catalogExecLauncher, true, catalogExecLauncher, false},
		{catalogExecLauncher, false, catalogExecLauncher, false},
	} {
		p := &probe{setuid: tc.setuid}
		got, why, _, err := resolveCatalogModel(executionConfig{CatalogExec: tc.catalogExec}, p.hasSetuid)
		name := tc.catalogExec + "/setuid=" + map[bool]string{true: "yes", false: "no"}[tc.setuid]
		if tc.want == "" {
			if !errors.Is(err, errCatalogInProcessWithoutSetuid) || got != "" {
				t.Errorf("%s: got %q %v, want the refusal", name, got, err)
			}
			continue
		}
		if err != nil || got != tc.want || why == "" {
			t.Errorf("%s: got %q (%s) %v, want %q", name, got, why, err, tc.want)
		}
		if (p.calls > 0) != tc.probed {
			t.Errorf("%s: probed %d times, want probed=%v", name, p.calls, tc.probed)
		}
	}
	// A probe that fails is an error (start refused, restartable), never a guess.
	p := &probe{err: errors.New("no /proc")}
	if _, _, _, err := resolveCatalogModel(executionConfig{}, p.hasSetuid); err == nil || errors.Is(err, errCatalogInProcessWithoutSetuid) {
		t.Fatalf("probe failure: %v", err)
	}
}

// The resolved model is what the rest of the start reads: without CAP_SETUID and without catalog_exec, the runner
// creates the launcher client, needs launcher/2, skips the shared-cgroup limit check and never runs in process.
func TestApplyCatalogModelDrivesTheRunner(t *testing.T) {
	cfg := config{Tasks: []task{catalogTask("a")}, Execution: executionConfig{CentralSlots: 2}}
	if !cfg.needsUnitLimits() || cfg.Execution.needsLauncher() {
		t.Fatal("precondition: the in-process configuration needs the drop-in limits and no launcher")
	}
	got, err := applyCatalogModel(cfg, (&probe{setuid: false}).hasSetuid)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Execution.catalogLauncher() || !got.Execution.needsLauncher() || got.needsUnitLimits() {
		t.Fatalf("resolved %+v", got.Execution)
	}
	r := newServiceRunner(got, nil, nil, nil, shippedConfigPath)
	if out := r.runTask(t.Context(), catalogTask("a"), 0, nil); out.status != "failed" {
		t.Fatalf("the in-process executor ran: %+v", out)
	}
	// With CAP_SETUID nothing changes.
	same, err := applyCatalogModel(cfg, (&probe{setuid: true}).hasSetuid)
	if err != nil || same.Execution.CatalogExec != catalogExecInProcess || same.Execution.needsLauncher() {
		t.Fatalf("%+v %v", same.Execution, err)
	}
	// in_process pinned without the capability: the start is refused with its own status.
	pinned := cfg
	pinned.Execution.CatalogExec = catalogExecInProcess
	if _, err := applyCatalogModel(pinned, (&probe{setuid: false}).hasSetuid); !errors.Is(err, errCatalogInProcessWithoutSetuid) {
		t.Fatalf("got %v", err)
	}
}

func TestStatusHasCap(t *testing.T) {
	status := "Name:\twebkit-runner\nCapInh:\t0000000000000000\nCapPrm:\t00000000000000e0\nCapEff:\t%s\nCapBnd:\t00000000000000e0\n"
	for eff, want := range map[string]bool{
		"00000000000000e0": true,  // CAP_SETGID CAP_SETUID CAP_KILL (the shipped unit)
		"0000000000000080": true,  // CAP_SETUID alone
		"0000000000000040": false, // CAP_SETGID alone
		"0000000000000000": false, // the Phase 2 drop-in
		"000001ffffffffff": true,  // full root
	} {
		got, err := statusHasCap([]byte(strings.Replace(status, "%s", eff, 1)), capSetuid)
		if err != nil || got != want {
			t.Errorf("CapEff %s: %v %v, want %v", eff, got, err, want)
		}
	}
	for _, bad := range []string{"Name:\tx\n", "CapEff:\tzz\n"} {
		if _, err := statusHasCap([]byte(bad), capSetuid); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

// Status 8 is distinct from every other exit status and is not restarted by systemd: a restart gets the same
// capability set.
func TestCatalogModelExitStatusIsNotRestarted(t *testing.T) {
	for _, other := range []int{1, exitReenrollRequired, exitDrainPending, exitDrainUnsupported, exitBusReachable, exitBusReachableAtStart} {
		if other == exitCatalogModel {
			t.Fatalf("exit status %d is already used", other)
		}
	}
	listed := false
	for _, value := range serviceSettings(t, "webkit-runner.service")["RestartPreventExitStatus"] {
		for _, f := range strings.Fields(value) {
			if f == "8" {
				listed = true
			}
		}
	}
	if !listed || exitCatalogModel != 8 {
		t.Fatalf("RestartPreventExitStatus= must list %d", exitCatalogModel)
	}
}

func TestExitStatusMapping(t *testing.T) {
	for err, want := range map[error]int{
		errors.New("other"): 1,
		fmt.Errorf("start: %w", errCatalogInProcessWithoutSetuid): exitCatalogModel,
		fmt.Errorf("x: %w", errReenrollRequired):                  exitReenrollRequired,
		errDrainPending:                                           exitDrainPending,
		errDrainUnsupported:                                       exitDrainUnsupported,
		errBusReachableAtStart:                                    exitBusReachableAtStart,
		errBusReachable:                                           exitBusReachable,
	} {
		if got := exitStatus(err); got != want {
			t.Errorf("%v: %d, want %d", err, got, want)
		}
	}
}

// The three capability states of a runner without catalog_exec (runner-privilege.md 3.1): the shipped unit, the Phase 2
// drop-in, and systemd 255 with User= (bounding set holds CAP_SETUID, effective set does not). The last selects the
// launcher too, because in_process cannot work there, but warns at every start and names the cause.
func TestCatalogModelCapabilityStates(t *testing.T) {
	for name, tc := range map[string]struct {
		caps    procCaps
		model   string
		warning string // substring; "" = none
		exit8   string // substring of the refusal with catalog_exec "in_process"; "" = not refused
	}{
		"holds setuid":   {procCaps{effSetuid: true, bndSetuid: true}, catalogExecInProcess, "", ""},
		"drop-in switch": {procCaps{}, catalogExecLauncher, "", "--undo"},
		"systemd 255":    {procCaps{bndSetuid: true}, catalogExecLauncher, "systemd 255 drops CAP_SETUID", "remove User=/Group= from webkit-runner.service"},
	} {
		t.Run(name, func(t *testing.T) {
			caps := func() (procCaps, error) { return tc.caps, nil }
			model, _, warning, err := resolveCatalogModel(executionConfig{}, caps)
			if err != nil || model != tc.model {
				t.Fatalf("model %q %v, want %q", model, err, tc.model)
			}
			if (tc.warning == "") != (warning == "") || !strings.Contains(warning, tc.warning) {
				t.Fatalf("warning %q, want %q", warning, tc.warning)
			}
			if tc.warning != "" && (!strings.Contains(warning, "User=") || !strings.Contains(warning, "running the catalog through the launcher meanwhile")) {
				t.Fatalf("warning %q", warning)
			}
			_, _, _, err = resolveCatalogModel(executionConfig{CatalogExec: catalogExecInProcess}, caps)
			if tc.exit8 == "" {
				if err != nil {
					t.Fatalf("in_process refused: %v", err)
				}
				return
			}
			if !errors.Is(err, errCatalogInProcessWithoutSetuid) || exitStatus(err) != exitCatalogModel || !strings.Contains(err.Error(), tc.exit8) {
				t.Fatalf("refusal %v, want %q", err, tc.exit8)
			}
			if tc.caps.bndSetuid && strings.Contains(err.Error(), "--undo") {
				t.Fatalf("the systemd 255 refusal must not suggest --undo: %v", err)
			}
		})
	}
}

// The warning is logged at every start (applyCatalogModel runs once per start).
func TestApplyCatalogModelLogsTheSystemd255Warning(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	cfg := config{Tasks: []task{catalogTask("a")}}
	for range 2 {
		if _, err := applyCatalogModel(cfg, (&probe{bnd: true}).hasSetuid); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(buf.String(), "WARNING: the runner does not hold CAP_SETUID"); n != 2 {
		t.Fatalf("warned %d times:\n%s", n, buf.String())
	}
	buf.Reset()
	if _, err := applyCatalogModel(cfg, (&probe{}).hasSetuid); err != nil || strings.Contains(buf.String(), "WARNING") {
		t.Fatalf("the drop-in state warned: %v\n%s", err, buf.String())
	}
}

func TestStatusCaps(t *testing.T) {
	for text, want := range map[string]procCaps{
		"CapEff:\t00000000000000e0\nCapBnd:\t00000000000000e0\n": {true, true},
		"CapEff:\t0000000000000000\nCapBnd:\t00000000000000e0\n": {false, true},
		"CapEff:\t0000000000000000\nCapBnd:\t0000000000000000\n": {false, false},
		"CapEff:\t0000000000000000\nCapBnd:\t0000000000000040\n": {false, false},
	} {
		got, err := statusCaps([]byte(text))
		if err != nil || got != want {
			t.Errorf("%q: %+v %v, want %+v", text, got, err, want)
		}
	}
	if _, err := statusCaps([]byte("CapEff:\t0\n")); err == nil {
		t.Fatal("no CapBnd line must be an error")
	}
}
