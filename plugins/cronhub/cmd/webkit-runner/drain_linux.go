package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Asynchronous drain (docs/architecture/managed-scripts.md 2.2, "Runner upgrade").
//
// SIGUSR1, or the file <state_dir>/drain, puts the runner in drain: it stops claiming Central work and starting Local
// ticks, keeps renewing and reporting what is in flight, and exits 0 when nothing is left. There is no blocking
// reload: `webkit-runner drain --wait` creates the file and waits, reading the state directory, until the attempt
// records are gone. After a clean drain the runner stays stopped (Restart=on-failure); the runbook is drain,
// install, start.

// exitDrainPending is the exit status of `drain` when attempts are still in flight (probe, or the wait timed out).
const exitDrainPending = 4

// exitDrainUnsupported is the exit status of `drain` when attempts are in flight and the runner process that holds the
// state directory is a release before 0.6, which knows neither the drain file nor SIGUSR1 (SIGUSR1 would kill it).
const exitDrainUnsupported = 5

// drainMarker is written into the state directory by a runner that can drain, holding its PID, and removed when it
// exits. A marker whose PID is gone is stale and means nothing, so an older runner started after a downgrade is not
// mistaken for a drain-capable one.
const drainMarker = "drain-capable"

var (
	errDrainPending     = errors.New("attempts are still in flight")
	errDrainUnsupported = errors.New("attempts are in flight in a runner that cannot drain")
)

func writeDrainMarker(dir string) error {
	return os.WriteFile(filepath.Join(dir, drainMarker), []byte(strconv.Itoa(os.Getpid())+"\n"), 0600)
}

func removeDrainMarker(dir string) { _ = os.Remove(filepath.Join(dir, drainMarker)) }

// drainCapable reports whether the runner holding the state directory lock announced itself as drain-capable: the
// marker's PID must be the PID of the lock holder, so a marker left by a dead process, or by a runner that was replaced
// by an older one, means nothing.
func drainCapable(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, drainMarker))
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid < 1 {
		return false
	}
	holder, ok := lockHolder(dir)
	return ok && holder == pid
}

// beginDrain starts draining; it is idempotent.
func (r *runner) beginDrain(reason string) {
	if r.draining.CompareAndSwap(false, true) {
		log.Printf("draining (%s): no new work is claimed or started; the runner exits once every run has been reported", reason)
		r.wakeUp()
	}
}

// checkDrainFile starts draining when <state_dir>/drain exists.
func (r *runner) checkDrainFile() {
	if r.state == nil || r.draining.Load() {
		return
	}
	if _, err := os.Lstat(filepath.Join(r.state.dir, drainFile)); err == nil {
		r.beginDrain("drain file")
	}
}

// drained reports whether a drain has finished: nothing runs, no attempt record is left, no Local run is in flight.
func (r *runner) drained() bool {
	if !r.draining.Load() {
		return false
	}
	r.mu.Lock()
	running := len(r.active)
	local := r.local
	r.mu.Unlock()
	if running > 0 || local != nil && local.busy() {
		return false
	}
	records, err := r.state.readAttempts(r.api().runner)
	return err == nil && len(records) == 0
}

// finishDrain leaves the state as an earlier release would find it (no attempts/, no drain file), then run returns
// nil and the process exits 0.
func (r *runner) finishDrain() error {
	if err := r.state.removeEmptyAttemptsDir(); err != nil {
		return fmt.Errorf("remove the empty attempt directory: %w", err)
	}
	if err := clearDrainFile(r.state.dir); err != nil {
		return err
	}
	log.Printf("drained: no attempt is in flight; exiting")
	return nil
}

// clearDrainFile removes a drain request. A starting runner calls it too: a drain asked for before a restart must
// not make the new process drain at once.
func clearDrainFile(dir string) error {
	if err := os.Remove(filepath.Join(dir, drainFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove the drain file: %w", err)
	}
	return nil
}

// busy reports whether a Local run is in flight.
func (s *localScheduler) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range s.st.Jobs {
		if len(job.Runs) > 0 {
			return true
		}
	}
	return false
}

// inFlight counts what a drain waits for: attempt records (current and legacy) and Local runs.
func inFlight(dir string) (attempts, local int, err error) {
	entries, err := os.ReadDir(filepath.Join(dir, attemptsDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, 0, err
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			attempts++
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, attemptFile)); err == nil {
		attempts++
	}
	data, err := os.ReadFile(filepath.Join(dir, localDir, localStateFile))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return attempts, 0, nil
		}
		return 0, 0, err
	}
	var state struct {
		Jobs map[string]struct {
			Running *json.RawMessage  `json:"running"` // a state file of an earlier runner
			Runs    []json.RawMessage `json:"runs"`
		} `json:"jobs"`
	}
	if json.Unmarshal(data, &state) != nil {
		return 0, 0, errors.New("cannot read the Local schedule state")
	}
	for _, job := range state.Jobs {
		if job.Running != nil && string(*job.Running) != "null" {
			local++
		}
		local += len(job.Runs)
	}
	return attempts, local, nil
}

// drainDeps are the pieces `drain` takes from the environment, replaced in tests.
type drainDeps struct {
	sleep func(context.Context, time.Duration) error
	now   func() time.Time
	// running reports whether a runner process holds the state directory; capable whether that runner can drain.
	running func(dir string) bool
	capable func(dir string) bool
}

func realDrainDeps() drainDeps {
	return drainDeps{sleep: sleepContext, now: time.Now, running: runnerHoldsState, capable: drainCapable}
}

// runnerHoldsState reports whether a process holds the state directory lock (the runner takes flock on runner.lock
// for its whole life). It reads /proc/locks instead of trying the lock, so that probing can never make a runner that
// is starting lose the lock to the probe.
func runnerHoldsState(dir string) bool {
	_, ok := lockHolder(dir)
	return ok
}

// lockHolder returns the PID that holds the flock of <dir>/runner.lock, matched by device and inode.
func lockHolder(dir string) (int, bool) {
	info, err := os.Stat(filepath.Join(dir, "runner.lock"))
	if err != nil {
		return 0, false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	data, err := os.ReadFile("/proc/locks")
	if err != nil {
		return 0, false
	}
	major := uint32((stat.Dev>>8)&0xfff | (stat.Dev>>32)&^0xfff)
	minor := uint32(stat.Dev&0xff | (stat.Dev>>12)&^0xff)
	return parseLockHolder(string(data), major, minor, stat.Ino)
}

// parseLockHolder finds the FLOCK write lock on (major:minor, inode) in /proc/locks text. A line looks like
// `1: FLOCK  ADVISORY  WRITE 1234 08:01:131075 0 EOF`: the device is hexadecimal, the inode decimal.
func parseLockHolder(table string, major, minor uint32, inode uint64) (int, bool) {
	want := fmt.Sprintf("%02x:%02x:%d", major, minor, inode)
	for _, line := range strings.Split(table, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 || fields[1] != "FLOCK" || fields[5] != want {
			continue
		}
		if pid, err := strconv.Atoi(fields[4]); err == nil {
			return pid, true
		}
	}
	return 0, false
}

const drainPoll = time.Second

// runDrain implements `webkit-runner drain [--wait] [--timeout D]`.
//
//	drain                  ask for a drain and return (exit 0).
//	drain --wait           ask for a drain and wait, without limit, until nothing is in flight.
//	drain --wait --timeout D  the same, for at most D; with D = 0 only report, asking for nothing (the package
//	                       post-install script uses it to decide whether a restart is safe).
//
// It returns errDrainPending (exit status 4) when attempts are in flight at the end.
func runDrain(ctx context.Context, dir string, wait bool, timeout time.Duration, out io.Writer, deps drainDeps) error {
	probe := wait && timeout == 0
	if !probe && deps.running(dir) && !deps.capable(dir) {
		// Asking would do nothing (the file) or kill it (the signal); say what to do instead.
		if attempts, local, err := inFlight(dir); err == nil && attempts+local > 0 {
			fmt.Fprintf(out, "the running runner predates drain (%d attempt record(s), %d Local run(s) in flight): it cannot be asked to drain. "+
				"Wait until `drain --wait --timeout 0` exits 0, then run `systemctl restart webkit-runner`; such a runner has gaps between attempts, so try again\n", attempts, local)
			return errDrainUnsupported
		}
	}
	// Decided once, before asking: the marker disappears while the runner shuts down, and a runner that was drain-capable
	// at the start must still be waited for until its process (the lock) is gone.
	waitForExit := wait && !probe && deps.running(dir) && deps.capable(dir)
	if !probe {
		if err := os.WriteFile(filepath.Join(dir, drainFile), nil, 0600); err != nil {
			return fmt.Errorf("ask the runner to drain: %w", err)
		}
		fmt.Fprintln(out, "drain requested: the runner stops claiming work and exits when nothing is in flight")
	}
	deadline := deps.now().Add(timeout)
	for {
		attempts, local, err := inFlight(dir)
		if err != nil {
			return fmt.Errorf("read the runner state: %w", err)
		}
		switch {
		case attempts+local == 0 && waitForExit && deps.running(dir):
			// The records are gone but the process has not exited: wait for it, or an install could replace the binary
			// under a runner that is still shutting down.
			if timeout > 0 && !deps.now().Before(deadline) {
				fmt.Fprintln(out, "timed out waiting for the runner process to exit")
				return errDrainPending
			}
		case attempts+local == 0:
			fmt.Fprintln(out, "no attempt is in flight")
			return nil
		case !wait:
			fmt.Fprintf(out, "%d attempt record(s) and %d Local run(s) in flight\n", attempts, local)
			return nil
		case probe:
			fmt.Fprintf(out, "%d attempt record(s) and %d Local run(s) in flight\n", attempts, local)
			if deps.running(dir) && !deps.capable(dir) {
				return errDrainUnsupported // a runner before 0.6: it cannot drain, the caller must wait and restart
			}
			return errDrainPending
		case !deps.running(dir):
			fmt.Fprintf(out, "the runner is not running and %d attempt record(s) remain; start it so it can report them\n", attempts)
			return errDrainPending
		case timeout > 0 && !deps.now().Before(deadline):
			fmt.Fprintf(out, "timed out with %d attempt record(s) and %d Local run(s) in flight\n", attempts, local)
			return errDrainPending
		}
		if err := deps.sleep(ctx, drainPoll); err != nil {
			return err
		}
	}
}
