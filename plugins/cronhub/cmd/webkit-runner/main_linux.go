package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"
)

func main() {
	// The launcher and the task helper make themselves non-dumpable before anything else (managed-scripts.md 4.4).
	if len(os.Args) > 1 && (os.Args[1] == "launcher" || os.Args[1] == "task-exec") {
		run := runLauncher
		if os.Args[1] == "task-exec" {
			run = runTaskExec
		}
		if err := run(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := runCLI(ctx, os.Args[1:], os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errReenrollRequired) {
			os.Exit(exitReenrollRequired)
		}
		if errors.Is(err, errDrainPending) {
			os.Exit(exitDrainPending)
		}
		if errors.Is(err, errDrainUnsupported) {
			os.Exit(exitDrainUnsupported)
		}
		if errors.Is(err, errBusReachableAtStart) {
			os.Exit(exitBusReachableAtStart)
		}
		if errors.Is(err, errBusReachable) {
			os.Exit(exitBusReachable)
		}
		os.Exit(1)
	}
}

func runCLI(ctx context.Context, args []string, input io.Reader) error {
	if len(args) == 0 || (args[0] != "run" && args[0] != "enroll" && args[0] != "drain" && args[0] != "setup") {
		return errors.New("usage: webkit-runner {run|enroll|drain|setup} --config PATH (drain: [--wait] [--timeout D]; setup: [--catalog-launcher --check]); " +
			"webkit-runner launcher --config PATH and webkit-runner task-exec are started by systemd units only")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	path := flags.String("config", "/etc/webkit-runner/runner.json", "absolute path to local runner configuration")
	var token, tokenFile *string
	if args[0] == "enroll" {
		token = flags.String("token", "", "one-time enrollment token, or - to read standard input")
		tokenFile = flags.String("token-file", "", "protected file containing the one-time enrollment token")
	}
	var wait, catalogLauncher, check *bool
	var timeout *time.Duration
	if args[0] == "setup" {
		catalogLauncher = flags.Bool("catalog-launcher", false, "Phase 2 preparation: with --check, report whether catalog entries can run in task units")
		check = flags.Bool("check", false, "with --catalog-launcher: only report, change nothing; exit non-zero when a check fails")
	}
	if args[0] == "drain" {
		wait = flags.Bool("wait", false, "wait until no attempt is in flight")
		timeout = flags.Duration("timeout", -1, "with --wait: give up after this long; 0 only reports and asks for nothing; default no limit")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected additional runner arguments")
	}
	if os.Geteuid() != 0 {
		return errors.New("runner supervisor requires root to isolate task credentials")
	}
	cfg, err := loadConfig(*path)
	if err != nil {
		return err
	}
	if args[0] == "setup" {
		return dispatchSetup(ctx, cfg, *path, *catalogLauncher, *check, realSetupDeps(), os.Stdout)
	}
	if args[0] == "drain" {
		if err := trustedDirectories(cfg.StateDir); err != nil {
			return fmt.Errorf("check runner state directory: %w", err)
		}
		return runDrain(ctx, cfg.StateDir, *wait, *timeout, os.Stdout, realDrainDeps())
	}
	state, err := openStateStore(cfg.StateDir)
	if err != nil {
		return err
	}
	defer state.lock.Close()
	if args[0] == "run" {
		// Announced right after the lock is taken (so the startup window never looks like a runner before 0.6) and
		// removed before the lock is released, after everything else has ended (deferred calls run in reverse).
		if err := writeDrainMarker(cfg.StateDir); err != nil {
			return err
		}
		defer removeDrainMarker(cfg.StateDir)
	}

	if args[0] == "enroll" {
		value, err := readEnrollmentToken(*token, *tokenFile, input)
		if err != nil {
			return err
		}
		return enroll(ctx, cfg, state, value)
	}
	// SIGUSR1 starts a drain; installed before anything slow so that an early signal never takes the default action
	// (terminate). The goroutine that acts on it starts once the runner exists.
	drainSignal := make(chan os.Signal, 1)
	signal.Notify(drainSignal, syscall.SIGUSR1)
	defer signal.Stop(drainSignal)
	if err := requireNoNewPrivileges(); err != nil {
		return err
	}
	// The unit hides systemd's unit-management endpoints. Reachable at start means the unit does not hide them: refuse
	// to run (status 7, not restarted). Reachable later means a path came back: stop (status 6, so Restart= rebuilds
	// the namespace). Running tasks end as on any other exit.
	if err := checkBusHidden(busEndpoints, dialUnixEndpoint, errBusReachableAtStart); err != nil {
		return err
	}
	ctx, stopForBus := context.WithCancelCause(ctx)
	defer stopForBus(nil)
	go guardBus(ctx, busCheckInterval, busEndpoints, dialUnixEndpoint, stopForBus)
	if err := checkUnitLimits(cfg, os.ReadFile); err != nil {
		return err
	}
	// Records of an earlier release move into attempts/ now, so a state that cannot be migrated stops the start.
	if err := state.migrateLegacyAttempt(); err != nil {
		return err
	}
	// A drain asked for before this start has done its job (the process that drained is gone).
	if err := clearDrainFile(cfg.StateDir); err != nil {
		return err
	}
	if err := becomeSubreaper(); err != nil {
		return fmt.Errorf("become child subreaper: %w", err)
	}
	go orphans.run(ctx)
	patterns, err := logPatterns(cfg.Redact)
	if err != nil {
		return err
	}
	creds, err := cfg.loadCredentials()
	if err != nil {
		return err
	}
	client, err := newAPIClient(cfg, creds)
	if err != nil {
		return err
	}
	service := newServiceRunner(cfg, client, state, patterns, *path)
	cfg = service.config
	defer func() { service.client.http.CloseIdleConnections() }()
	client.advertise = service.advertisement
	go service.killSwitchLoop(ctx, killSwitchInterval)
	if cfg.Execution.needsLauncher() {
		// Scripts and root tasks run through the task launcher (managed-scripts.md 4.4), and with catalog_exec
		// "launcher" every catalog entry (runner-privilege.md 2.1). Until the launcher answers (launcher/2 for the
		// catalog) and the startup sweep has stopped every task unit left by an earlier process, none is advertised
		// or started.
		server := newExecServer(execSocketPath, identifyPeer)
		if err := server.listen(); err != nil {
			return fmt.Errorf("open the exec socket %s: %w", execSocketPath, err)
		}
		go server.serve(ctx)
		service.managed = newManagedExec(socketLauncher{path: launcherSocket}, server)
		service.managed.needV2 = cfg.Execution.catalogLauncher()
		service.managed.fixedCap = cfg.Execution.fixedMemoryCap()
		service.managed.onChange = service.heartbeatSoon
		go service.managed.probeLoop(ctx, launcherProbeInterval)
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-drainSignal:
				service.beginDrain("SIGUSR1")
			}
		}
	}()
	err = service.run(ctx, creds)
	if cause := context.Cause(ctx); errors.Is(cause, errBusReachable) {
		return cause
	}
	return err
}

// newServiceRunner builds the runner of `webkit-runner run`. Host checks (L2): an account or catalog entry the host
// makes unsafe is disabled, the rest runs. A function of its own so that a test can prove `run` applies them.
func newServiceRunner(cfg config, client *apiClient, state *stateStore, patterns []*regexp.Regexp, configPath string) *runner {
	cfg = prepareRunConfig(cfg)
	runTask := runAsTaskUser
	if cfg.Execution.catalogLauncher() {
		// TODO(runner-privilege.md 3.1, Phase 2): also select the launcher model when catalog_exec is unset and the
		// process lacks CAP_SETUID, and refuse in_process without it. Phase 1 selects it by catalog_exec only.
		log.Printf("catalog model: launcher (execution.catalog_exec); catalog entries run in cronhub-task units through launcher/2")
		runTask = refuseInProcess
	} else if len(cfg.Tasks) > 0 {
		log.Printf("catalog model: in_process; catalog entries run in the runner's own cgroup")
	}
	return &runner{client: client, state: state, config: cfg, patterns: patterns, runTask: runTask,
		switches: newKillSwitches(configPath), cache: newScriptCache(cfg.StateDir, time.Now), spreadStart: true}
}

// refuseInProcess replaces the in-process drop in the launcher model: every catalog entry is routed to the launcher
// (catalogViaLauncher), so reaching this is a bug, and the entry is never run in the runner's process tree.
func refuseInProcess(_ context.Context, t task, _ int, _ []*regexp.Regexp) outcome {
	log.Printf("catalog entry %q reached the in-process path in the launcher model; it is not run", t.ID)
	return outcome{status: "failed"}
}

func readEnrollmentToken(token, file string, input io.Reader) (string, error) {
	if (token == "") == (file == "") {
		return "", errors.New("specify exactly one of --token or --token-file")
	}
	if file == "" && token != "-" {
		return token, nil
	}
	var (
		data []byte
		err  error
	)
	if file != "" {
		data, err = readTrustedFile(file, 128, true)
	} else {
		data, err = readBounded(input, 128)
	}
	return strings.TrimSpace(string(data)), err
}

func requireNoNewPrivileges() error {
	const prGetNoNewPrivs = 39
	mode, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prGetNoNewPrivs, 0, 0, 0, 0, 0)
	if errno != 0 || mode != 1 {
		return errors.New("start the supervisor with Linux no_new_privs enabled")
	}
	return nil
}
