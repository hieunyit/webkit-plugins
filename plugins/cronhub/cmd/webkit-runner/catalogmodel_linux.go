package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Start-time selection of the catalog model (docs/architecture/runner-privilege.md 3.1):
//
//   - execution.catalog_exec in runner.json, if set;
//   - otherwise "launcher" when the process does not hold CAP_SETUID in its effective set: the Phase 2 drop-in
//     10-catalog-launcher.conf empties the unit's bounding set, or (with a warning at every start) systemd 255 starts a
//     unit with User=, NoNewPrivileges= and a seccomp filter without it although the bounding set has it;
//   - otherwise "in_process".
//
// The default therefore follows the unit's capability set, not a runner.json member, so the Phase 2 flip and its
// rollback touch only the drop-in. "in_process" without CAP_SETUID cannot drop to an entry's uid: the runner refuses
// to start with exitCatalogModel, which the unit lists in RestartPreventExitStatus= (a restart gets the same
// capability set; only fixing runner.json or the unit helps).

// exitCatalogModel is the exit status of `run` when runner.json asks for the in-process catalog model and the process
// lacks CAP_SETUID.
const exitCatalogModel = 8

// errCatalogInProcessWithoutSetuid is wrapped with the cause (catalogModelCause), which names the way out.
var errCatalogInProcessWithoutSetuid = errors.New("execution.catalog_exec is \"in_process\", but the runner does not hold CAP_SETUID: it cannot run catalog entries in process")

// refuseInProcessUnderSystemd is the Phase 3 release switch of runner-privilege.md 3.1 ("Deprecating in-runner catalog
// execution"): a runner whose own cgroup is the unit's refuses the in-process catalog model. It is a build-time
// setting (true in the Phase 3 release, where this code ships; the package variable exists only so tests can flip it),
// not a check of the 20-runner-user.conf drop-in. A drop-in check would leave every host that did not flip (the
// operator pinned in_process, or a distribution outside the lab list) in a state Phase 3 exists to remove, and a file
// that a later edit removes would silently re-enable the in-process uid drop.
//
// The refusal applies only to a runner that has catalog entries (len(Tasks) > 0), the same population as the fleet-view straggler query
// (the fleet view counts runners with catalog entries that lack catalog_launcher/1). A runner without entries never
// runs a catalog task, so its model is inert: refusing it would stop a runner that no gate counts and that Phase 3 does not
// need to change. It is also exempt in a container, the image or a system container (LXC, LXD, Proxmox, nspawn), where
// `systemd-detect-virt --container` reports one (owner decision, 2026-12-25): those hosts stay in_process, and are not
// counted by the gate. A host that is still in_process is caught earlier, by plain `setup` (setupInProcessRefusal), so
// packaging/postinst never restarts the runner into this refusal.
var refuseInProcessUnderSystemd = true

// unitCgroupName is the last component of the runner unit's cgroup path.
const unitCgroupName = runnerUnit

// errCatalogInProcessUnderSystemd: exit status exitCatalogModel too (RestartPreventExitStatus=: a restart cannot help).
var errCatalogInProcessUnderSystemd = errors.New("the catalog model is \"in_process\", which this release refuses under systemd (the runner runs in the cgroup of " + unitCgroupName + ")")

// ownCgroupIsUnit reports whether /proc/self/cgroup puts this process in the runner unit's cgroup: either the cgroup v2
// line ("0::") or the cgroup v1 `name=systemd` line (a pure v1 host, or hybrid) ends in the unit name. The match is on the
// last path component so that a custom Slice= (/foo.slice/webkit-runner.service) is covered too.
//
// It fails open: a file that cannot be read counts as "not the unit", so the refusal does not apply. Failing closed would
// stop a runner (exit status 8, which the unit lists in RestartPreventExitStatus=, so it is never restarted) over a read
// error that does not happen to a process inside its own unit, and the refusal is a backstop only: plain `setup` has
// already refused the same machine at install time, from the unit's capability set and not from this file
// (setupWouldRunInProcess).
func ownCgroupIsUnit(read func(string) ([]byte, error)) bool {
	data, err := read("/proc/self/cgroup")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		v2 := parts[0] == "0" && parts[1] == ""
		v1 := false
		for _, c := range strings.Split(parts[1], ",") {
			if c == "name=systemd" {
				v1 = true
			}
		}
		if (v2 || v1) && filepath.Base(strings.TrimSuffix(parts[2], "/")) == unitCgroupName && strings.HasPrefix(parts[2], "/") {
			return true
		}
	}
	return false
}

// The container verdict has one source, recorded by plain `setup`, so that the setup gate and the runtime check cannot
// disagree. Inside the runner unit the live signals are out of reach: /run/systemd/container is hidden by
// TemporaryFileSystem=/run/systemd:ro, /proc/1/environ needs ptrace access, and /.dockerenv exists under Docker only (LXC,
// LXD, Proxmox and nspawn have none). So `setup`, which runs as root outside the sandbox, writes the type of container to
// the marker file below (root-owned, 0644) and removes the file on a host that is not a container; the runner reads it with the
// trusted-file rules (a root-owned regular file nobody else can write, in root-owned directories), so a non-root runner cannot
// forge it. /.dockerenv stays as an additional runtime signal for the container image. A marker that is missing, unreadable,
// or not trusted means "not a container" (fail closed: the refusal applies).
const containerMarkerName = "container"

var (
	containerMarkerPath = "/etc/webkit-runner/" + containerMarkerName
	// Who must own the marker and how its directories are checked: root and trustedDirectories (variables for the tests).
	containerMarkerOwner    uint32 = 0
	containerMarkerDirCheck        = trustedDirectories
)

// detectContainerKind is the live verdict of setup (outside the unit): the type systemd recorded in /run/systemd/container,
// "docker" for /.dockerenv, or container= in PID 1's environment (an extra positive signal: a failure to read it never changes
// the verdict). "" is not a container.
func detectContainerKind(read func(string) ([]byte, error), exists func(string) bool) string {
	if data, err := read("/run/systemd/container"); err == nil {
		if kind := strings.TrimSpace(string(data)); kind != "" {
			return kind
		}
	}
	if exists("/.dockerenv") {
		return "docker"
	}
	if data, err := read("/proc/1/environ"); err == nil {
		for _, kv := range strings.Split(string(data), "\x00") {
			if v, ok := strings.CutPrefix(kv, "container="); ok && v != "" {
				return v
			}
		}
	}
	return ""
}

// containerExistsFn is a variable for the tests.
var containerExistsFn = osExists

func osExists(p string) bool { _, err := os.Stat(p); return err == nil }

// machineIDPath binds the marker to the machine: the marker holds the container type and, on a second line, the content of
// /etc/machine-id. The runner ignores a marker whose id is not this machine's, so an image cloned from a container
// (marker included) onto a host or another machine does not carry the exemption along; `setup` rewrites the marker with the new
// id. An unreadable or empty machine-id is recorded as an empty id, which matches only another empty id.
const machineIDPath = "/etc/machine-id"

// machineIDFn reads this machine's id (a variable for the tests).
var machineIDFn = func() string {
	data, err := os.ReadFile(machineIDPath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// markerText is the content of the marker for a container type and a machine id.
func markerText(kind, id string) string { return kind + "\n" + id + "\n" }

// markerMatches: the marker names a container type and the id on its second line is this machine's.
func markerMatches(data []byte, id string) bool {
	lines := strings.Split(string(data), "\n")
	return strings.TrimSpace(lines[0]) != "" && len(lines) > 1 && strings.TrimSpace(lines[1]) == id
}

// containerAtRuntime is the runner's verdict: the trusted marker written by setup for this machine, or /.dockerenv.
func containerAtRuntime() bool {
	if data, err := readTrustedFileOwned(containerMarkerPath, 128, false, containerMarkerOwner, containerMarkerDirCheck); err == nil && markerMatches(data, machineIDFn()) {
		return true
	}
	return containerExistsFn("/.dockerenv")
}

// The marker is refreshed at every start of the runner, not only by `setup`: plain setup installs the drop-in below, whose
// ExecStartPre=-+ runs `webkit-runner setup --record-container` as root outside the sandbox (the `+`), so a container
// that was cloned, re-templated or had its machine-id regenerated has a current marker before the runner reads it. The `-`
// means a failing refresh never blocks the start: the marker is then stale or missing and the fail-closed rules above apply
// (the machine-id binding stays as defence in depth for exactly that case).
const (
	recordContainerDropIn = "05-record-container.conf"
	recordContainerText   = `# Installed by "webkit-runner setup" (docs/architecture/runner-privilege.md 3.5, sub-PR 3D). Do not edit: setup rewrites a file
# that differs. It refreshes /etc/webkit-runner/container, which tells the runner whether this host is a container (it cannot
# see that from inside its sandbox). "+" runs it as root outside the sandbox; "-" lets the runner start whatever the result.
[Service]
ExecStartPre=-+` + installedBinary + ` setup --record-container
`
)

func recordContainerDropInPath(unitDir string) string {
	return filepath.Join(unitDir, runnerUnit+".d", recordContainerDropIn)
}

// installRecordContainerDropIn writes the drop-in when it is missing or differs, and reloads systemd then. It is part of plain
// setup only when deps.containerDropIn is set (the real host).
func installRecordContainerDropIn(deps setupDeps, out io.Writer) error {
	if !deps.containerDropIn {
		return nil
	}
	path := recordContainerDropInPath(deps.unitDir)
	if have, err := os.ReadFile(path); err == nil && string(have) == recordContainerText {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := writeUnitFile(path, recordContainerText); err != nil {
		return fmt.Errorf("install %s: %w", path, err)
	}
	if err := deps.systemctl("daemon-reload"); err != nil {
		return fmt.Errorf("reload systemd after installing %s: %w", path, err)
	}
	fmt.Fprintf(out, "installed %s (the container marker is refreshed at every runner start)\n", path)
	return nil
}

// runRecordContainer is the hidden `setup --record-container`: it only computes the verdict and syncs the marker. It reads a few
// files, calls no systemctl, loads no configuration and is idempotent (it prints nothing when the marker is current).
func runRecordContainer(deps setupDeps, out io.Writer) error {
	_, err := syncContainerMarker(deps, out)
	return err
}

// recordContainerDeps are the host interfaces of runRecordContainer (a variable for the tests).
var recordContainerDeps = func() setupDeps {
	return setupDeps{readFile: os.ReadFile, stat: os.Stat, containerMarker: containerMarkerPath,
		systemctl: func(args ...string) error { return errors.New("--record-container never calls systemctl") }}
}

// setupContainerKind is setup's verdict from its own deps.
func setupContainerKind(deps setupDeps) string {
	return detectContainerKind(deps.readFile, func(p string) bool { _, err := deps.stat(p); return err == nil })
}

// syncContainerMarker records the verdict of setupContainerKind in deps.containerMarker (empty: not recorded, as in unit
// tests of other things): the file is written when it differs, and removed on a host that is not a container. It fails when a
// container's marker cannot be written, because the runner would then not know it is exempt and would refuse to start.
func syncContainerMarker(deps setupDeps, out io.Writer) (kind string, err error) {
	kind = setupContainerKind(deps)
	if deps.containerMarker == "" {
		return kind, nil
	}
	if kind == "" {
		switch err := os.Remove(deps.containerMarker); {
		case err == nil:
			fmt.Fprintf(out, "removed %s (this host is not a container)\n", deps.containerMarker)
		case !errors.Is(err, os.ErrNotExist):
			return kind, fmt.Errorf("remove %s: %w", deps.containerMarker, err)
		}
		return kind, nil
	}
	id := ""
	if data, err := deps.readFile(machineIDPath); err == nil {
		id = strings.TrimSpace(string(data))
	}
	want := markerText(kind, id)
	if have, err := os.ReadFile(deps.containerMarker); err == nil && string(have) == want {
		if info, err := os.Lstat(deps.containerMarker); err == nil && info.Mode().IsRegular() && info.Mode().Perm() == 0o644 {
			return kind, nil
		}
	}
	if err := writeUnitFile(deps.containerMarker, want); err != nil {
		return kind, fmt.Errorf("record that this host is a container (%s): %w; the runner could not tell and would refuse in_process", deps.containerMarker, err)
	}
	fmt.Fprintf(out, "recorded container type %q in %s (in_process stays allowed here)\n", kind, deps.containerMarker)
	return kind, nil
}

// checkInProcessUnderSystemd refuses the resolved model "in_process" when the runner has catalog entries and runs in
// its unit's cgroup outside a container. The presence of /run/systemd/system is no test: the unit hides it.
func checkInProcessUnderSystemd(model string, tasks int, read func(string) ([]byte, error), container func() bool) error {
	if !refuseInProcessUnderSystemd || model != catalogExecInProcess || tasks == 0 || !ownCgroupIsUnit(read) || container() {
		return nil
	}
	return fmt.Errorf("%w: set execution.catalog_exec to \"launcher\" (or remove it and run `webkit-runner setup --catalog-launcher`); "+
		"if this host is a container (LXC, LXD, Proxmox, nspawn), run `webkit-runner setup` as root to record it, and in_process stays allowed", errCatalogInProcessUnderSystemd)
}

// setupWouldRunInProcess: this machine would end in the refusal above once the runner restarts: it has catalog entries,
// is not a container, and runs (or will run) in_process, either pinned or by default because the unit still holds
// CAP_SETUID. It fails closed: when `systemctl show` fails the bounding set is unknown and counts as holding it.
func setupWouldRunInProcess(cfg config, deps setupDeps) (bool, string) {
	if !refuseInProcessUnderSystemd || len(cfg.Tasks) == 0 || cfg.Execution.CatalogExec == catalogExecLauncher ||
		setupContainerKind(deps) != "" {
		return false, ""
	}
	if cfg.Execution.CatalogExec == catalogExecInProcess {
		return true, "remove execution.catalog_exec from runner.json (or set \"launcher\"), then run `webkit-runner setup --catalog-launcher`"
	}
	caps, err := deps.show("CapabilityBoundingSet", runnerUnit)
	if err != nil || boundingSetHoldsSetuid(caps) {
		return true, "run `webkit-runner setup --catalog-launcher` (the Phase 2 switch)"
	}
	return false, ""
}

// undoWouldRunInProcess: after `setup --catalog-launcher --undo` the unit holds CAP_SETUID again, so unless runner.json
// pins "launcher" the model is in_process.
func undoWouldRunInProcess(cfg config, deps setupDeps) bool {
	return refuseInProcessUnderSystemd && len(cfg.Tasks) > 0 && cfg.Execution.CatalogExec != catalogExecLauncher &&
		setupContainerKind(deps) == ""
}

// exitSetupNeedsLauncherSwitch is the exit status of plain `setup` when the machine would run in_process: it is not a
// failure to install anything (the launcher units were installed, nothing was restarted), it says the Phase 2 switch is
// still to be made. packaging/postinst goes on to its step 2b on this status, and fails there if the switch did not happen.
const exitSetupNeedsLauncherSwitch = 9

// errSetupInProcessRefusal: plain `setup` found a machine that would run the in-process model. Exit status
// exitSetupNeedsLauncherSwitch.
var errSetupInProcessRefusal = errors.New("this release refuses the in-process catalog model under systemd (outside containers), and this machine would run it")

// setupInProcessRefusal is the early failure of plain `setup` for such a machine: it stops postinst before it restarts
// the runner into the refusal. runSetup installs the launcher units before it returns this, so that the command it names
// (`setup --catalog-launcher`) works; nothing else is changed.
func setupInProcessRefusal(cfg config, deps setupDeps) error {
	if bad, way := setupWouldRunInProcess(cfg, deps); bad {
		return fmt.Errorf("%w: %s. The running runner was not touched", errSetupInProcessRefusal, way)
	}
	return nil
}

// procCaps is CAP_SETUID in this process's effective and bounding sets (/proc/self/status CapEff and CapBnd).
type procCaps struct {
	effSetuid, bndSetuid bool
}

// The causes of a runner without CAP_SETUID in its effective set.
const (
	// The bounding set lacks it: the Phase 2 drop-in (or another drop-in) emptied CapabilityBoundingSet=.
	causeBoundingSet = "the unit's CapabilityBoundingSet= lacks CAP_SETUID (the drop-in 10-catalog-launcher.conf, or another drop-in)"
	// The bounding set holds it but the effective set does not: on systemd 255 a unit with User= (even User=root),
	// NoNewPrivileges= and a seccomp filter starts the process without it.
	causeSystemd255 = "the unit sets User= with NoNewPrivileges and a seccomp filter; systemd 255 drops CAP_SETUID; " +
		"remove User=/Group= from webkit-runner.service (see README systemd 255 note)"
)

// catalogModelCause names why the effective set lacks CAP_SETUID.
func catalogModelCause(c procCaps) string {
	if c.bndSetuid {
		return causeSystemd255
	}
	return causeBoundingSet
}

// resolveCatalogModel applies the rules above. caps is not asked when runner.json selects "launcher" (that model needs
// no capability). warning is non-empty when the model was selected by a state the operator did not ask for (systemd
// 255 and User=); the caller logs it at every start.
func resolveCatalogModel(e executionConfig, caps func() (procCaps, error)) (model, reason, warning string, err error) {
	if e.CatalogExec == catalogExecLauncher {
		return catalogExecLauncher, "execution.catalog_exec", "", nil
	}
	c, err := caps()
	if err != nil {
		return "", "", "", fmt.Errorf("read the runner's capabilities: %w", err)
	}
	switch {
	case e.CatalogExec == catalogExecInProcess && !c.effSetuid:
		way := "remove catalog_exec from runner.json (the runner then selects \"launcher\"), or undo the switch with `webkit-runner setup --catalog-launcher --undo`"
		if c.bndSetuid {
			way = "remove catalog_exec from runner.json meanwhile (the runner then selects \"launcher\")"
		}
		return "", "", "", fmt.Errorf("%w: %s; %s", errCatalogInProcessWithoutSetuid, catalogModelCause(c), way)
	case e.CatalogExec == catalogExecInProcess:
		return catalogExecInProcess, "execution.catalog_exec", "", nil
	case !c.effSetuid && c.bndSetuid:
		// in_process cannot work in this state, so the launcher model is kept, but never silently.
		return catalogExecLauncher, "catalog_exec unset and the process lacks CAP_SETUID", "WARNING: the runner does not hold CAP_SETUID although its unit's bounding set has it: " +
			causeSystemd255 + "; running the catalog through the launcher meanwhile", nil
	case !c.effSetuid:
		return catalogExecLauncher, "catalog_exec unset and " + causeBoundingSet, "", nil
	}
	return catalogExecInProcess, "catalog_exec unset and the process holds CAP_SETUID", "", nil
}

// applyCatalogModel resolves the model once at start and writes it into the runner's copy of the configuration, so that
// everything after it (the launcher client, the unit-limit check, the host checks, the in-process executor, the
// advertisement) follows the resolved model, not only runner.json's member. runner.json itself is not changed.
func applyCatalogModel(cfg config, caps func() (procCaps, error)) (config, error) {
	model, why, warning, err := resolveCatalogModel(cfg.Execution, caps)
	if err != nil {
		return cfg, err
	}
	if warning != "" {
		log.Print(warning)
	}
	cfg.Execution.CatalogExec = model
	if len(cfg.Tasks) > 0 || model == catalogExecLauncher {
		log.Printf("catalog model: %s (%s)", model, why)
	}
	return cfg, nil
}

// processCaps is the production capability probe.
func processCaps() (procCaps, error) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return procCaps{}, err
	}
	return statusCaps(data)
}

func statusCaps(data []byte) (procCaps, error) {
	eff, err := statusHasCap(data, capSetuid)
	if err != nil {
		return procCaps{}, err
	}
	bnd, err := statusLineHasCap(data, "CapBnd:", capSetuid)
	if err != nil {
		return procCaps{}, err
	}
	return procCaps{effSetuid: eff, bndSetuid: bnd}, nil
}

// processHasSetuid is CAP_SETUID in this process's effective set.
func processHasSetuid() (bool, error) {
	c, err := processCaps()
	return c.effSetuid, err
}

// statusHasCap reads the CapEff line of a /proc/<pid>/status text.
func statusHasCap(status []byte, capability uint) (bool, error) {
	return statusLineHasCap(status, "CapEff:", capability)
}

// statusLineHasCap reads one capability mask line (CapEff:, CapBnd:, ...) of a /proc/<pid>/status text.
func statusLineHasCap(status []byte, prefix string, capability uint) (bool, error) {
	for _, line := range strings.Split(string(status), "\n") {
		value, ok := strings.CutPrefix(line, prefix)
		if !ok {
			continue
		}
		mask, err := strconv.ParseUint(strings.TrimSpace(value), 16, 64)
		if err != nil {
			return false, fmt.Errorf("parse %s %q: %w", prefix, strings.TrimSpace(value), err)
		}
		return mask&(1<<capability) != 0, nil
	}
	return false, fmt.Errorf("no %s line in the process status", prefix)
}
