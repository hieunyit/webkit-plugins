package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Managed scripts and root (docs/architecture/managed-scripts.md 4.1): the parts of runner.json that only the machine
// can set. The center never changes them; the heartbeat only reports them. The task launcher reads and validates the
// same file with the same code on every request (4.4, "Validation in the launcher").

const (
	runAsRoot        = "root"
	runAsCatalog     = "catalog"
	maxAccounts      = 32
	maxRWPaths       = 16
	maxAllowRootJobs = 256

	defaultNonRootMemory = 1 << 30
	defaultNonRootTasks  = 256
	defaultRootMemory    = 4 << 30
	defaultRootTasks     = 1024
	maxTasksPerUnit      = 1 << 20

	defaultRootWorkingDir = "/root"
)

var accountNamePattern = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// scriptInterpreters is the closed set of interpreters a script version may name, and their fixed flags (6.6). The
// interpreter reads the script from descriptor 3.
var scriptInterpreters = map[string][]string{
	"bash":    {"--noprofile", "--norc"},
	"sh":      nil,
	"python3": {"-I", "-B"},
}

type account struct {
	Name           string   `json:"name"`
	UID            uint32   `json:"uid"`
	GID            uint32   `json:"gid"`
	WorkingDir     string   `json:"working_directory"`
	Home           string   `json:"home,omitempty"`
	ReadWritePaths []string `json:"read_write_paths,omitempty"`
}

type unitLimit struct {
	// MemoryMax is a size in bytes with an optional K, M, G or T suffix (powers of 1024), as systemd writes it.
	MemoryMax string `json:"memory_max,omitempty"`
	TasksMax  int    `json:"tasks_max,omitempty"`
}

type unitLimits struct {
	NonRoot unitLimit `json:"non_root"`
	Root    unitLimit `json:"root"`
}

type allowRoot struct {
	ScopeIDs     []string `json:"scope_ids"`
	Environments []string `json:"environments"`
	JobIDs       []string `json:"job_ids,omitempty"`
	WorkingDir   string   `json:"working_directory,omitempty"`
}

// rootDir is the working directory and home of a root task.
func (a *allowRoot) rootDir() string {
	if a.WorkingDir == "" {
		return defaultRootWorkingDir
	}
	return a.WorkingDir
}

// jobAllowed applies the optional per-machine allowlist: empty means any job of the scope.
func (a *allowRoot) jobAllowed(job string) bool {
	return len(a.JobIDs) == 0 || slices.Contains(a.JobIDs, job)
}

// optedIn reports whether the machine opted in to managed scripts or root, which is what installs the launcher.
func (e executionConfig) optedIn() bool { return e.ManagedScripts || e.AllowRoot != nil }

func (e executionConfig) account(name string) (account, bool) {
	for _, a := range e.Accounts {
		if a.Name == name {
			return a, true
		}
	}
	return account{}, false
}

func (a account) home() string {
	if a.Home == "" {
		return a.WorkingDir
	}
	return a.Home
}

// writablePaths are the ReadWritePaths= of a non-root task unit: the working directory and the extra paths (4.1).
func (a account) writablePaths() []string {
	return append([]string{a.WorkingDir}, a.ReadWritePaths...)
}

// limit returns MemoryMax= (bytes) and TasksMax= for a task unit of the given kind.
func (e executionConfig) limit(root bool) (uint64, uint64) {
	l, mem, tasks := e.Limits.NonRoot, uint64(defaultNonRootMemory), uint64(defaultNonRootTasks)
	if root {
		l, mem, tasks = e.Limits.Root, defaultRootMemory, defaultRootTasks
	}
	if l.MemoryMax != "" {
		mem, _ = parseByteSize(l.MemoryMax)
	}
	if l.TasksMax != 0 {
		tasks = uint64(l.TasksMax)
	}
	return mem, tasks
}

// parseByteSize reads "1073741824", "512M", "4G" (1024 based).
func parseByteSize(s string) (uint64, error) {
	if s == "" || len(s) > 24 {
		return 0, errors.New("invalid size")
	}
	mult := uint64(1)
	switch s[len(s)-1] {
	case 'K':
		mult = 1 << 10
	case 'M':
		mult = 1 << 20
	case 'G':
		mult = 1 << 30
	case 'T':
		mult = 1 << 40
	}
	digits := s
	if mult != 1 {
		digits = s[:len(s)-1]
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil || n == 0 || n > (1<<62)/mult {
		return 0, errors.New("invalid size")
	}
	return n * mult, nil
}

// cleanAbs: an absolute, clean path that is not the root directory.
func cleanAbs(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) == p && p != "/" && !strings.ContainsRune(p, 0)
}

func under(p string, dirs ...string) bool {
	for _, d := range dirs {
		if p == d || strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

// validateScripts checks the managed-script and root parts of the execution block. binding is the runner's own scope
// and environment: a copied allow_root that does not name them refuses the start (4.1).
func (e executionConfig) validateScripts(scope, env string) error {
	if len(e.Interpreters) > len(scriptInterpreters) {
		return errors.New("execution.interpreters lists an unknown interpreter")
	}
	for name, path := range e.Interpreters {
		if _, ok := scriptInterpreters[name]; !ok {
			return fmt.Errorf("execution.interpreters: %q is not one of bash, sh, python3", name)
		}
		if !cleanAbs(path) {
			return fmt.Errorf("execution.interpreters.%s must be an absolute clean path", name)
		}
	}
	if len(e.Accounts) > maxAccounts {
		return fmt.Errorf("at most %d execution.accounts are allowed", maxAccounts)
	}
	seen := map[string]bool{}
	for _, a := range e.Accounts {
		if err := a.validate(); err != nil {
			return fmt.Errorf("execution.accounts %q: %w", a.Name, err)
		}
		if seen[a.Name] {
			return fmt.Errorf("execution.accounts %q is listed twice", a.Name)
		}
		seen[a.Name] = true
	}
	for _, l := range []unitLimit{e.Limits.NonRoot, e.Limits.Root} {
		if l.MemoryMax != "" {
			if _, err := parseByteSize(l.MemoryMax); err != nil {
				return errors.New("execution.limits memory_max must be a size such as 1G or 512M")
			}
		}
		if l.TasksMax < 0 || l.TasksMax > maxTasksPerUnit {
			return errors.New("execution.limits tasks_max is out of range")
		}
	}
	if r := e.AllowRoot; r != nil {
		if !slices.Contains(r.ScopeIDs, scope) || !slices.Contains(r.Environments, env) {
			return errors.New("execution.allow_root does not name this runner's scope_id and environment; " +
				"a copied configuration never grants root: fix scope_ids and environments, or remove allow_root")
		}
		if len(r.JobIDs) > maxAllowRootJobs {
			return fmt.Errorf("at most %d execution.allow_root.job_ids are allowed", maxAllowRootJobs)
		}
		for _, id := range r.JobIDs {
			if !validUUID(id) {
				return errors.New("execution.allow_root.job_ids must be job UUIDs")
			}
		}
		if r.WorkingDir != "" && !cleanAbs(r.WorkingDir) {
			return errors.New("execution.allow_root.working_directory must be an absolute clean path")
		}
	}
	return nil
}

func (a account) validate() error {
	if !accountNamePattern.MatchString(a.Name) || a.Name == runAsRoot || a.Name == runAsCatalog {
		return errors.New("name must be a POSIX-style account name other than root and catalog")
	}
	if a.UID == 0 || a.UID > 1<<31-1 || a.GID == 0 || a.GID > 1<<31-1 {
		return errors.New("uid and gid must identify a non-root account (root is enabled only by allow_root)")
	}
	if !cleanAbs(a.WorkingDir) || (a.Home != "" && !cleanAbs(a.Home)) {
		return errors.New("working_directory and home must be absolute clean paths")
	}
	if len(a.ReadWritePaths) > maxRWPaths {
		return fmt.Errorf("at most %d read_write_paths are allowed", maxRWPaths)
	}
	for _, p := range a.writablePaths() {
		if !cleanAbs(p) {
			return errors.New("read_write_paths must be absolute clean paths other than /")
		}
		// Non-root task units have PrivateTmp=yes, where such a path does not exist (the unit fails to spawn with
		// status 226/NAMESPACE), and ProtectHome=yes, which hides home directories.
		if under(p, "/tmp", "/var/tmp") {
			return fmt.Errorf("%s is under /tmp or /var/tmp, which a task unit cannot write (PrivateTmp=yes)", p)
		}
		if under(p, "/home", "/root", "/run/user") {
			return fmt.Errorf("%s is under a home directory, which a task unit cannot see (ProtectHome=yes)", p)
		}
	}
	return nil
}
