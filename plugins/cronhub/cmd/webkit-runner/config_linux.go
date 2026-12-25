package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	maxConfigBytes  = 1 << 20
	defaultLogBytes = 16 << 10
	maxLogBytes     = 64 << 10
)

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

type config struct {
	Server        string   `json:"server"`
	RunnerID      string   `json:"runner_id"`
	ScopeID       string   `json:"scope_id"`
	Environment   string   `json:"environment"`
	CA            string   `json:"ca_file,omitempty"`
	StateDir      string   `json:"state_dir"`
	PollSeconds   int      `json:"poll_seconds"`
	LogLimitBytes int      `json:"log_limit_bytes"`
	Redact        []string `json:"redact,omitempty"`
	Tasks         []task   `json:"tasks"`
	// LocalSchedule lets the center grant this machine the schedule of Local jobs (offline mode). Off by default:
	// enable it only after the server runs a release that knows the local routes.
	LocalSchedule bool `json:"local_schedule,omitempty"`
	// Execution sizes the task pools and the run cap of this machine (docs/architecture/managed-scripts.md 3.4).
	// Every field is optional; the defaults keep the behaviour of earlier releases (one Central attempt, eight Local
	// runs) and give a run the platform cap of 6 hours.
	Execution executionConfig `json:"execution,omitempty"`
	// refused is set by prepareRunConfig for `run` only: the accounts, catalog entries and root directory that the
	// host checks disabled (L2). Never read from the file.
	refused hostRefusals
}

const (
	defaultCentralSlots = 1
	defaultLocalSlots   = localMaxRun
	maxCentralSlots     = 16 // the server's held_attempt_ids and batched check limit
	maxLocalSlots       = 64
	maxTasksLimit       = 128
	// defaultMaxRunSeconds is the platform cap (ledger.MaxAttemptCeiling, 6 h); a machine may lower it.
	defaultMaxRunSeconds = 6 * 60 * 60
	minMaxRunSeconds     = 60
	// legacyMaxRunSeconds is what a server without the long-run protocol allows: the lease ceiling of such a server is
	// the claim plus one hour, and it tells the runner nothing about it.
	legacyMaxRunSeconds = 60 * 60
)

type executionConfig struct {
	// CentralSlots is how many Central and Manual attempts are held at once (default 1). It is advertised to the center.
	CentralSlots int `json:"central_slots,omitempty"`
	// LocalSlots is how many Local runs may run at once (default 8). Local runs hold no lease at the center.
	LocalSlots int `json:"local_slots,omitempty"`
	// MaxTasks is one machine-wide limit on running tasks, shared by both pools (default central + local slots).
	MaxTasks int `json:"max_tasks,omitempty"`
	// MaxRunSeconds is the longest a run may last on this machine (default 21600, at most 21600). It is advertised in
	// the heartbeat profile, and the center refuses a revision above it.
	MaxRunSeconds int `json:"max_run_seconds,omitempty"`

	// Managed scripts and root (managed-scripts.md 4.1). Only the machine sets these; see execconfig_linux.go.
	ManagedScripts bool              `json:"managed_scripts,omitempty"`
	Interpreters   map[string]string `json:"interpreters,omitempty"`
	Accounts       []account         `json:"accounts,omitempty"`
	Limits         unitLimits        `json:"limits,omitempty"`
	AllowRoot      *allowRoot        `json:"allow_root,omitempty"`
	// CaptureScriptOutput keeps the output of managed scripts in the attempt log (same limit and redaction as catalog
	// tasks). Off by default: the revision field capture_output of the ADR is not on the wire yet, and output can be
	// sensitive, so the machine decides.
	CaptureScriptOutput bool `json:"capture_script_output,omitempty"`
	// CatalogExec is how catalog entries run (runner-privilege.md 3.1): "in_process" (the default, the runner drops to
	// the entry's uid itself) or "launcher" (every entry runs in a cronhub-task unit that the task launcher starts
	// through launcher/2, pinned to the entry by the launcher and the helper). An older runner or launcher refuses a
	// runner.json with this member (decodeJSON): a rollback reverts runner.json first.
	CatalogExec string `json:"catalog_exec,omitempty"`
}

func (e executionConfig) central() int { return orDefault(e.CentralSlots, defaultCentralSlots) }
func (e executionConfig) local() int   { return orDefault(e.LocalSlots, defaultLocalSlots) }
func (e executionConfig) maxRun() int  { return orDefault(e.MaxRunSeconds, defaultMaxRunSeconds) }
func (e executionConfig) maxTasks() int {
	return orDefault(e.MaxTasks, e.central()+e.local())
}

func orDefault(value, fallback int) int {
	if value == 0 {
		return fallback
	}
	return value
}

func (e executionConfig) validate() error {
	switch e.CatalogExec {
	case "", catalogExecInProcess, catalogExecLauncher:
	default:
		return fmt.Errorf("execution.catalog_exec must be %q or %q", catalogExecInProcess, catalogExecLauncher)
	}
	for _, f := range []struct {
		name          string
		value, lo, hi int
	}{
		{"central_slots", e.CentralSlots, 1, maxCentralSlots},
		{"local_slots", e.LocalSlots, 1, maxLocalSlots},
		{"max_tasks", e.MaxTasks, 1, maxTasksLimit},
		{"max_run_seconds", e.MaxRunSeconds, minMaxRunSeconds, defaultMaxRunSeconds},
	} {
		if f.value != 0 && (f.value < f.lo || f.value > f.hi) {
			return fmt.Errorf("execution.%s must be between %d and %d", f.name, f.lo, f.hi)
		}
	}
	return nil
}

// needsUnitLimits reports whether this configuration runs catalog tasks in parallel or for long, which the
// shipped unit limits (MemoryMax=256M, TasksMax=64) were not sized for (managed-scripts.md 3.4, Resources). With
// catalog_exec "launcher" no catalog task runs in the runner's cgroup: each has its own unit and limits.
func (c config) needsUnitLimits() bool {
	if c.Execution.catalogLauncher() {
		return false
	}
	if c.Execution.central() > 1 {
		return true
	}
	for _, t := range c.Tasks {
		if t.TimeoutSeconds > legacyMaxRunSeconds {
			return true
		}
	}
	return false
}

type task struct {
	ID             string   `json:"id"`
	Version        string   `json:"version"`
	PolicyID       string   `json:"policy_id"`
	PolicyVersion  string   `json:"policy_version"`
	Executable     string   `json:"executable"`
	Args           []string `json:"args,omitempty"`
	WorkingDir     string   `json:"working_directory"`
	UID            uint32   `json:"uid"`
	GID            uint32   `json:"gid"`
	TimeoutSeconds int      `json:"timeout_seconds"`
	CaptureOutput  bool     `json:"capture_output,omitempty"`
	// ReadWritePaths are the ReadWritePaths= of the entry's task unit when catalog_exec is "launcher" (non-root entries
	// only; validated like an account's). In process they have no effect: the runner unit's own overrides apply.
	ReadWritePaths []string `json:"read_write_paths,omitempty"`
}

type taskKey struct {
	ID            string `json:"task_id"`
	Version       string `json:"task_version"`
	PolicyID      string `json:"policy_id"`
	PolicyVersion string `json:"policy_version"`
}

// root: the entry runs as root, through the task launcher like a managed script (managed-scripts.md 4.4).
func (t task) root() bool { return t.UID == 0 }

func (t task) key() taskKey {
	return taskKey{t.ID, t.Version, t.PolicyID, t.PolicyVersion}
}

// loadConfig reads and validates the configuration. It never looks at the host's accounts or directories: drain,
// enroll and setup use it as is, and `run` and the launcher add their own host checks (prepareRunConfig,
// launcher.start).
func loadConfig(path string) (config, error) {
	var cfg config
	data, err := readTrustedFile(path, maxConfigBytes, false)
	if err != nil {
		return cfg, fmt.Errorf("read runner configuration: %w", err)
	}
	if err := decodeJSON(strings.NewReader(string(data)), &cfg); err != nil {
		return cfg, errors.New("invalid runner JSON configuration")
	}
	return cfg, cfg.validate()
}

func (c *config) validate() error {
	origin, err := url.Parse(c.Server)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		(origin.Path != "" && origin.Path != "/") || origin.RawPath != "" || origin.RawQuery != "" ||
		origin.ForceQuery || origin.Fragment != "" {
		return errors.New("server must be an HTTPS origin")
	}
	if !validUUID(c.RunnerID) || !validUUID(c.ScopeID) || !namePattern.MatchString(c.Environment) {
		return errors.New("runner_id, scope_id and environment are required")
	}
	if !filepath.IsAbs(c.StateDir) || filepath.Clean(c.StateDir) != c.StateDir || c.StateDir == "/" {
		return errors.New("state_dir must be an absolute clean directory path")
	}
	if c.CA != "" && (!filepath.IsAbs(c.CA) || filepath.Clean(c.CA) != c.CA) {
		return errors.New("ca_file must be an absolute clean path")
	}
	if c.PollSeconds == 0 {
		c.PollSeconds = 2
	}
	if c.PollSeconds < 1 || c.PollSeconds > 30 {
		return errors.New("poll_seconds must be between 1 and 30")
	}
	if c.LogLimitBytes == 0 {
		c.LogLimitBytes = defaultLogBytes
	}
	if c.LogLimitBytes < 1 || c.LogLimitBytes > maxLogBytes {
		return errors.New("log_limit_bytes exceeds the supported range")
	}
	if err := c.Execution.validate(); err != nil {
		return err
	}
	if err := c.Execution.validateScripts(c.ScopeID, c.Environment, c.StateDir, c.rootPaths()); err != nil {
		return err
	}
	if len(c.Redact) > 32 {
		return errors.New("at most 32 redaction patterns are allowed")
	}
	if len(c.Tasks) > 128 {
		return errors.New("at most 128 catalog entries are allowed")
	}
	seen := make(map[taskKey]bool, len(c.Tasks))
	protected := c.protectedPaths()
	for _, task := range c.Tasks {
		if err := task.validate(); err != nil {
			return fmt.Errorf("invalid catalog entry %q: %w", task.ID, err)
		}
		if len(task.ReadWritePaths) > 0 && task.root() {
			return fmt.Errorf("invalid catalog entry %q: read_write_paths is for non-root entries (a root unit writes everywhere)", task.ID)
		}
		if len(task.ReadWritePaths) > maxRWPaths {
			return fmt.Errorf("invalid catalog entry %q: at most %d read_write_paths are allowed", task.ID, maxRWPaths)
		}
		for _, p := range task.ReadWritePaths {
			if err := writablePathProblem(p, protected); err != nil {
				return fmt.Errorf("invalid catalog entry %q: %w", task.ID, err)
			}
		}
		if task.root() && c.Execution.AllowRoot == nil {
			// The same opt-in covers pre-placed tasks (managed-scripts.md 4.1).
			return fmt.Errorf("invalid catalog entry %q: uid 0 needs execution.allow_root", task.ID)
		}
		if task.TimeoutSeconds > c.Execution.maxRun() {
			return fmt.Errorf("invalid catalog entry %q: timeout_seconds exceeds execution.max_run_seconds (%d)", task.ID, c.Execution.maxRun())
		}
		if seen[task.key()] {
			return fmt.Errorf("duplicate catalog entry %q", task.ID)
		}
		seen[task.key()] = true
	}
	return nil
}

func (t task) validate() error {
	if !namePattern.MatchString(t.ID) || !namePattern.MatchString(t.PolicyID) || !namePattern.MatchString(t.Version) || !namePattern.MatchString(t.PolicyVersion) {
		return errors.New("task and policy IDs and versions are required")
	}
	if !filepath.IsAbs(t.Executable) || !filepath.IsAbs(t.WorkingDir) {
		return errors.New("executable and working_directory must be absolute")
	}
	if t.UID > 1<<31-1 || t.GID > 1<<31-1 || (t.UID == 0) != (t.GID == 0) {
		return errors.New("UID and GID must identify a task account (0 and 0 for root, which needs execution.allow_root)")
	}
	if t.TimeoutSeconds < 1 || t.TimeoutSeconds > int(maxTaskTimeout/time.Second) {
		return errors.New("timeout_seconds must be between 1 and 21600")
	}
	for _, arg := range t.Args {
		if strings.ContainsRune(arg, 0) {
			return errors.New("catalog arguments cannot contain NUL")
		}
	}
	return nil
}

func validUUID(value string) bool {
	return uuidPattern.MatchString(value) && value != "00000000-0000-0000-0000-000000000000"
}

func decodeJSON(r io.Reader, dst any) error {
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}

func readTrustedFile(path string, maxBytes int64, private bool) ([]byte, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("expected an absolute clean file path")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	forbidden := os.FileMode(0022)
	if private {
		forbidden = 0077
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&forbidden != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
		return nil, errors.New("expected a root-owned regular file with protected permissions")
	}
	if err := trustedDirectories(filepath.Dir(path)); err != nil {
		return nil, err
	}
	return readBounded(file, maxBytes)
}

func trustedDirectories(path string) error {
	for {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 {
			return errors.New("expected root-owned directories with protected permissions")
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}

func trustedExecutable(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if resolved != path {
		return "", errors.New("executable must use its canonical path")
	}
	if err := trustedDirectories(filepath.Dir(resolved)); err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 ||
		info.Mode().Perm()&0111 == 0 || info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		return "", errors.New("expected a protected, root-owned executable")
	}
	return resolved, nil
}

func readBounded(r io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("input exceeds the allowed size")
	}
	return data, nil
}
