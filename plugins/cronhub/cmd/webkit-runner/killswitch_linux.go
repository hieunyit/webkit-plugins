package main

import (
	"errors"
	"path/filepath"
	"sync/atomic"
	"time"
)

// killSwitchInterval is the local ticker of the kill switch (4.5).
const killSwitchInterval = 2 * time.Second

// Kill switch on the machine (docs/architecture/managed-scripts.md 4.5). The files /etc/webkit-runner/deny-root and
// /etc/webkit-runner/deny-scripts (next to runner.json, any content) stop root tasks and managed scripts: nothing
// matching starts (policy_denied), what runs is killed through the exec socket and reported failed with reason
// kill_switch, and the heartbeat stops offering them. The runner checks before every start and on a local two-second
// ticker of its own, independent of the network. A file whose stat fails for any reason but "not found" counts as
// present (fail closed). The launcher applies the same files on every start request.
const (
	denyRootFile    = "deny-root"
	denyScriptsFile = "deny-scripts"
	// Reasons of a result or Local report (the optional reason field).
	reasonKillSwitch          = "kill_switch"
	reasonDraining            = "draining"
	reasonLauncherUnavailable = "launcher_unavailable"
	// reasonConfigRefused: the host checks of the runner or the launcher refused the account, catalog entry or root
	// directory (L2). A server from migration 00030 on accepts it with policy_denied; an older one refuses it as not_in_enum
	// and apiClient drops it (wireReason), so the result's log carries the explanation on every server.
	reasonConfigRefused = "config_refused"
)

// errKillSwitch is the cancellation cause of a task stopped by a kill switch.
var errKillSwitch = errors.New("machine kill switch")

type killSwitches struct {
	dir   string
	state atomic.Uint32 // bit 0 deny-root, bit 1 deny-scripts, as last read
}

func newKillSwitches(configPath string) *killSwitches {
	return &killSwitches{dir: filepath.Dir(configPath)}
}

// read checks the files now, remembers the result and reports whether it changed.
func (k *killSwitches) read() (root, scripts, changed bool) {
	if k == nil {
		return false, false, false
	}
	root = switchOn(filepath.Join(k.dir, denyRootFile))
	scripts = switchOn(filepath.Join(k.dir, denyScriptsFile))
	var bits uint32
	if root {
		bits |= 1
	}
	if scripts {
		bits |= 2
	}
	return root, scripts, k.state.Swap(bits) != bits
}

// blocks reports whether a task of this kind may not start now (read fresh, never from the remembered state).
func (k *killSwitches) blocks(script, root bool) bool {
	if k == nil {
		return false
	}
	return (root && switchOn(filepath.Join(k.dir, denyRootFile))) || (script && switchOn(filepath.Join(k.dir, denyScriptsFile)))
}

// last is the state of the latest read (for the heartbeat).
func (k *killSwitches) last() (root, scripts bool) {
	if k == nil {
		return false, false
	}
	bits := k.state.Load()
	return bits&1 != 0, bits&2 != 0
}
