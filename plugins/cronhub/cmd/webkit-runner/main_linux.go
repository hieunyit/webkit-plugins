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

// Seams of runCLI: the caller's euid, /etc/passwd, the configuration reader and the two process probes.
var (
	geteuidFn                = os.Geteuid
	readPasswdFn             = os.ReadFile
	loadConfigFn             = loadConfig
	requireNoNewPrivilegesFn = requireNoNewPrivileges
	processCapsFn            = processCaps
	// The reads of the in_process refusal (catalogmodel_linux.go): /proc/self/cgroup and the container markers.
	inProcessReadFn      = os.ReadFile
	inProcessContainerFn = containerAtRuntime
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
	// The probe of check (g) of `setup --runner-user`, run by systemd-run as the runner user (setup_procview_linux.go).
	if len(os.Args) == 2 && os.Args[1] == "probe-proc" {
		runProbeProc("/proc", os.Stdout)
		os.Exit(0)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := runCLI(ctx, os.Args[1:], os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(exitStatus(err))
	}
}

// exitStatus maps an error of runCLI to the process exit status (the unit's RestartPreventExitStatus= lists 3, 7, 8).
func exitStatus(err error) int {
	for _, m := range exitCodes {
		if errors.Is(err, m.err) {
			return m.code
		}
	}
	return 1
}

func runCLI(ctx context.Context, args []string, input io.Reader) error {
	if len(args) == 0 || (args[0] != "run" && args[0] != "enroll" && args[0] != "drain" && args[0] != "setup" && args[0] != "migrate-state" && args[0] != "probe-read") {
		return errors.New("usage: webkit-runner {run|enroll|drain|setup|migrate-state} --config PATH (drain: [--wait] [--timeout D]; setup: [--catalog-launcher | --runner-user] [--check | --undo] [--no-restart]; migrate-state: --to-user | --to-root); " +
			"webkit-runner launcher --config PATH and webkit-runner task-exec are started by systemd units only")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	path := flags.String("config", "/etc/webkit-runner/runner.json", "absolute path to local runner configuration")
	var token, tokenFile *string
	if args[0] == "enroll" {
		token = flags.String("token", "", "one-time enrollment token, or - to read standard input")
		tokenFile = flags.String("token-file", "", "protected file containing the one-time enrollment token")
	}
	// The internal flag of the re-exec'd child is taken out of the arguments before parsing, so -h never shows it.
	asOwner := false
	if args[0] == "enroll" || args[0] == "drain" || args[0] == "probe-read" {
		rest := make([]string, 0, len(args))
		for _, a := range args[1:] {
			if a == "--"+asOwnerFlag || a == "-"+asOwnerFlag {
				asOwner = true
				continue
			}
			rest = append(rest, a)
		}
		args = append([]string{args[0]}, rest...)
	}
	// The hidden `setup --record-container` (refreshes the container marker; run by the drop-in of plain setup) is taken out
	// before parsing, so -h never shows it.
	recordContainer := false
	if args[0] == "setup" {
		rest := make([]string, 0, len(args))
		for _, a := range args[1:] {
			if a == "--record-container" || a == "-record-container" {
				recordContainer = true
				continue
			}
			rest = append(rest, a)
		}
		args = append([]string{args[0]}, rest...)
	}
	var wait *bool
	var sf setupFlags
	var timeout *time.Duration
	if args[0] == "setup" {
		flags.BoolVar(&sf.catalogLauncher, "catalog-launcher", false, "Phase 2 switch: check, then install the drop-in 10-catalog-launcher.conf (empty CapabilityBoundingSet=) and restart the runner after a drain probe")
		flags.BoolVar(&sf.runnerUser, "runner-user", false, "Phase 3 switch: check, then run the runner as the user "+runnerUserName+" (drop-in 20-runner-user.conf, tmpfiles file, launcher socket variant) and restart it after a drain probe; with --undo the rollback")
		flags.BoolVar(&sf.check, "check", false, "with --catalog-launcher or --runner-user: only report, change nothing; exit non-zero when a check fails")
		flags.BoolVar(&sf.undo, "undo", false, "with --catalog-launcher or --runner-user: remove the drop-in (rollback) and restart the runner after a drain probe")
		flags.BoolVar(&sf.noRestart, "no-restart", false, "with --catalog-launcher or --runner-user: change the drop-in and reload systemd, but leave the runner restart to the caller")
	}
	var toUser, toRoot *bool
	if args[0] == "migrate-state" {
		toUser = flags.Bool("to-user", false, "give the state directory to the "+runnerUserName+" user (directories 0700, files 0600)")
		toRoot = flags.Bool("to-root", false, "give the state directory back to root (rollback of the Phase 3 switch)")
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
	euid := uint32(geteuidFn())
	id, idErr := lookupRunnerIdentity(readPasswdFn)
	if err := checkCaller(euid, args[0], asOwner, id, idErr); err != nil {
		return err
	}
	if recordContainer {
		if len(args) > 1 {
			return errors.New("--record-container takes no other argument")
		}
		return runRecordContainer(recordContainerDeps(), os.Stdout)
	}
	if args[0] == "probe-read" {
		return runProbeRead(*path, int(euid), os.Stdout)
	}
	if args[0] == "migrate-state" && *toUser == *toRoot {
		return errors.New("migrate-state needs exactly one of --to-user and --to-root")
	}
	cfg, err := loadConfigFn(*path)
	if err != nil {
		return err
	}
	if args[0] == "migrate-state" {
		return runMigrateState(cfg, *toUser, realMigrateDeps(), os.Stdout)
	}
	if args[0] == "setup" {
		return dispatchSetup(ctx, cfg, *path, sf, realSetupDeps(), os.Stdout)
	}
	// Who must own the state directory (runner-privilege.md 2.3). On a host without the runner user, or with a
	// root-owned directory, this is root and everything below is the Phase 1/2 behaviour.
	owner, reexec, err := resolveStateAccess(euid, args[0], cfg.StateDir, id)
	if err != nil {
		return err
	}
	if reexec {
		return reexecAsOwner(ctx, id, args[0], *path, token, tokenFile, wait, timeout, input)
	}
	if args[0] == "drain" {
		if owner == 0 {
			if err := trustedDirectories(cfg.StateDir); err != nil {
				return fmt.Errorf("check runner state directory: %w", err)
			}
		} else if err := trustedStateDir(cfg.StateDir, owner); err != nil {
			return fmt.Errorf("check runner state directory: %w (%s)", err, migrateStateHint)
		}
		return runDrain(ctx, cfg.StateDir, *wait, *timeout, os.Stdout, realDrainDeps())
	}
	state, err := openStateStoreAs(cfg.StateDir, owner)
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
	if err := requireNoNewPrivilegesFn(); err != nil {
		return err
	}
	// The catalog model is fixed for the life of the process (runner-privilege.md 3.1): runner.json, else the
	// capability set the unit gave the runner. Everything below reads the resolved value.
	if cfg, err = applyCatalogModel(cfg, processCapsFn); err != nil {
		return err
	}
	if err := checkInProcessUnderSystemd(cfg.Execution.CatalogExec, len(cfg.Tasks), inProcessReadFn, inProcessContainerFn); err != nil {
		return err
	}
	if euid != 0 && !cfg.Execution.catalogLauncher() {
		return fmt.Errorf("%w: non-root runner (the %s user) has no uid drop and runs catalog entries through the launcher only; set execution.catalog_exec to \"launcher\"",
			errCatalogInProcessWithoutSetuid, runnerUserName)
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
	creds, err := cfg.loadCredentialsAs(owner)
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
		server.groupAccess = groupAccessFor(os.Geteuid())
		if err := server.listen(); err != nil {
			return fmt.Errorf("open the exec socket %s: %w", execSocketPath, err)
		}
		go server.serve(ctx)
		service.managed = newManagedExec(socketLauncher{path: launcherSocket}, server)
		service.managed.fixedCap = cfg.Execution.fixedMemoryCap()
		wireManaged(service, service.managed, cfg.Execution.catalogLauncher(), hostProcHidden())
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
	// cfg.Execution.CatalogExec is the model runCLI resolved at start (resolveCatalogModel), not only runner.json's.
	if cfg.Execution.catalogLauncher() {
		log.Printf("catalog model: launcher; catalog entries run in cronhub-task units through launcher/2")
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

// reexecAsOwner continues enroll or drain as the runner user. The parent reads the enrollment token itself (the token
// file is root-owned) and hands it over on standard input.
func reexecAsOwner(ctx context.Context, id runnerIdentity, cmd, configPath string, token, tokenFile *string, wait *bool, timeout *time.Duration, input io.Reader) error {
	var stdin io.Reader
	haveToken := false
	if cmd == "enroll" {
		value, err := readEnrollmentToken(*token, *tokenFile, input)
		if err != nil {
			return err
		}
		stdin, haveToken = strings.NewReader(value), true
	}
	var timeoutArg string
	if cmd == "drain" && *timeout >= 0 {
		timeoutArg = timeout.String()
	}
	return execAsStateOwner(ctx, id, ownerArgs(cmd, configPath, cmd == "drain" && *wait, timeoutArg, haveToken), stdin, os.Stdout, os.Stderr)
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
