package main

import (
	"errors"
	"fmt"
	"log"
	"os"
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
// that a later edit removes would silently re-enable the in-process uid drop. The container keeps in_process (Q2):
// its cgroup is not the unit's. A host that is still in_process is caught earlier, by plain `setup` (setupInProcessRefusal), so
// packaging/postinst never restarts the runner into this refusal; the release gate (OQ2) guarantees no fleet host
// is in that state.
var refuseInProcessUnderSystemd = true

// runnerUnitCgroup is the cgroup of the runner's own unit.
const runnerUnitCgroup = "/system.slice/" + runnerUnit

// errCatalogInProcessUnderSystemd: exit status exitCatalogModel too (RestartPreventExitStatus=: a restart cannot help).
var errCatalogInProcessUnderSystemd = errors.New("the catalog model is \"in_process\", which this release refuses under systemd (the runner's cgroup is " + runnerUnitCgroup + ")")

// checkInProcessUnderSystemd refuses the resolved model "in_process" when the runner runs in its unit's cgroup. The
// presence of /run/systemd/system is no test: the unit hides it.
func checkInProcessUnderSystemd(model string, read func(string) ([]byte, error)) error {
	if !refuseInProcessUnderSystemd || model != catalogExecInProcess || ownCgroup(read) != runnerUnitCgroup {
		return nil
	}
	return fmt.Errorf("%w: set execution.catalog_exec to \"launcher\" (or remove it and run `webkit-runner setup --catalog-launcher`); only the container image keeps in_process", errCatalogInProcessUnderSystemd)
}

// setupInProcessRefusal is the early failure of plain `setup` for a host that the refusal above would stop: an
// explicit pin, or no pin while the unit still holds CAP_SETUID (no Phase 2 drop-in), so the default is in_process.
// Nothing is changed and postinst stops before it restarts anything.
func setupInProcessRefusal(cfg config, deps setupDeps) error {
	if !refuseInProcessUnderSystemd || cfg.Execution.CatalogExec == catalogExecLauncher {
		return nil
	}
	way := "run `webkit-runner setup --catalog-launcher` (Phase 2) first"
	if cfg.Execution.CatalogExec == catalogExecInProcess {
		way = "remove execution.catalog_exec from runner.json (or set \"launcher\") and run `webkit-runner setup --catalog-launcher`"
	} else if caps, err := deps.show("CapabilityBoundingSet", runnerUnit); err != nil || !boundingSetHoldsSetuid(caps) {
		return nil
	}
	return fmt.Errorf("this release refuses the in-process catalog model under systemd, and this machine would run it: %s. The running runner was not touched", way)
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
