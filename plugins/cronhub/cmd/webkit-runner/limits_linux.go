package main

import (
	"fmt"
	"strconv"
	"strings"
)

// The shipped unit limits are MemoryMax=256M and TasksMax=64 (webkit-runner.service). Catalog tasks run in the
// runner's own cgroup, so with several Central slots, or a task that runs for hours, they share those limits, and with
// OOMPolicy=stop one task hitting the OOM killer stops the whole runner (managed-scripts.md 3.4, Resources). The
// drop-in packaging/catalog-concurrency.conf raises the limits; the runner refuses such a configuration without it.
const (
	shippedMemoryMax = 256 << 20
	shippedTasksMax  = 64
)

// checkUnitLimits refuses a configuration that needs the drop-in while the runner's cgroup still has the shipped
// limits. read returns the content of a file; a limit that cannot be read counts as unlimited (a container, or a
// host without cgroup v2: the systemd unit is then not what constrains the runner).
func checkUnitLimits(cfg config, read func(path string) ([]byte, error)) error {
	if !cfg.needsUnitLimits() {
		return nil
	}
	group := ownCgroup(read)
	if group == "" {
		return nil
	}
	memory, memoryOK := cgroupLimit(read, "/sys/fs/cgroup"+group+"/memory.max")
	tasks, tasksOK := cgroupLimit(read, "/sys/fs/cgroup"+group+"/pids.max")
	if (memoryOK && memory <= shippedMemoryMax) || (tasksOK && tasks <= shippedTasksMax) {
		return fmt.Errorf("execution.central_slots above 1, or a catalog timeout above 3600 seconds, needs the unit drop-in " +
			"catalog-concurrency.conf (MemoryMax and TasksMax raised above the shipped 256M and 64, OOMPolicy=continue on systemd 243 or later); " +
			"install it under /etc/systemd/system/webkit-runner.service.d/, run systemctl daemon-reload and restart the runner (see the README)")
	}
	return nil
}

// ownCgroup is the cgroup v2 path of this process, "" when it cannot be determined.
func ownCgroup(read func(string) ([]byte, error)) string {
	data, err := read("/proc/self/cgroup")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if path, ok := strings.CutPrefix(line, "0::"); ok && strings.HasPrefix(path, "/") && !strings.Contains(path, "..") {
			return strings.TrimSuffix(path, "/")
		}
	}
	return ""
}

// cgroupLimit parses a cgroup v2 limit file: a number, or "max" (no limit, reported as not ok).
func cgroupLimit(read func(string) ([]byte, error), path string) (int64, bool) {
	data, err := read(path)
	if err != nil {
		return 0, false
	}
	value, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	return value, err == nil
}
