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

var errDrainPending = errors.New("attempts are still in flight")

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
	return len(s.running) > 0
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
			Running *json.RawMessage `json:"running"`
		} `json:"jobs"`
	}
	if json.Unmarshal(data, &state) != nil {
		return 0, 0, errors.New("cannot read the Local schedule state")
	}
	for _, job := range state.Jobs {
		if job.Running != nil && string(*job.Running) != "null" {
			local++
		}
	}
	return attempts, local, nil
}

// drainDeps are the pieces `drain` takes from the environment, replaced in tests.
type drainDeps struct {
	sleep func(context.Context, time.Duration) error
	now   func() time.Time
	// running reports whether a runner process holds the state directory.
	running func(dir string) bool
}

func realDrainDeps() drainDeps {
	return drainDeps{sleep: sleepContext, now: time.Now, running: runnerHoldsState}
}

// runnerHoldsState probes the state directory lock the running runner holds.
func runnerHoldsState(dir string) bool {
	file, err := os.OpenFile(filepath.Join(dir, "runner.lock"), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return true
	}
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	return false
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
		case attempts+local == 0:
			fmt.Fprintln(out, "no attempt is in flight")
			return nil
		case !wait:
			fmt.Fprintf(out, "%d attempt record(s) and %d Local run(s) in flight\n", attempts, local)
			return nil
		case probe:
			fmt.Fprintf(out, "%d attempt record(s) and %d Local run(s) in flight\n", attempts, local)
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
