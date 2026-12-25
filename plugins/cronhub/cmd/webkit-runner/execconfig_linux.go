package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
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

	// The default MemoryMax= of a task unit is defaultMemoryPercent of the host's RAM (owner decision 2026-12-24, Q5),
	// computed by the launcher at every start; the administrator's fixed memory_max replaces it.
	defaultMemoryPercent = 80
	defaultNonRootTasks  = 256
	defaultRootTasks     = 1024
	maxTasksPerUnit      = 1 << 20
	minMachineMemory     = 64 << 20 // floor of a machine cap that follows the RAM; a lower fixed value only warns
	minJobMemory         = 64 << 20 // the bounds of a job's memory_max (backend minMemoryMax, maxMemoryMax)
	maxJobMemory         = 1 << 40

	defaultRootWorkingDir = "/root"

	// The values of execution.catalog_exec (runner-privilege.md 3.1).
	catalogExecInProcess = "in_process"
	catalogExecLauncher  = "launcher"

	// runnerUserName is the dedicated runner user of runner-privilege.md 2.3 (Phase 3). Its uid and gid are reserved:
	// no account or catalog entry may use them, because such a task would own the runner's state and could connect to
	// the launcher as the runner. Resolved from /etc/passwd and /etc/group; when the user does not exist the check is
	// skipped (runner-privilege.md 2.3, "The runner identity is reserved").
	runnerUserName = "webkit-runner"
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
	// MemoryMax is a size in bytes with an optional K, M, G or T suffix (powers of 1024), as systemd writes it, or a
	// percentage of the host's RAM such as "50%". It replaces the default of 80 % of the RAM.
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

// catalogLauncher reports whether catalog entries run through the task launcher (execution.catalog_exec "launcher").
//
// TODO(runner-privilege.md 3.1, Phase 2): when catalog_exec is not set, select "launcher" if the process does not hold
// CAP_SETUID, and refuse "in_process" without it. Phase 1 (this release) selects the model from catalog_exec only.
func (e executionConfig) catalogLauncher() bool { return e.CatalogExec == catalogExecLauncher }

// needsLauncher reports whether the runner needs the task launcher at all: managed scripts or root, or catalog entries
// through the launcher.
func (e executionConfig) needsLauncher() bool { return e.optedIn() || e.catalogLauncher() }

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

// limit returns MemoryMax= (bytes) and TasksMax= for a task unit of the given kind. memTotal is the host's RAM in bytes
// (0 when it could not be read). The memory cap is the administrator's fixed value when runner.json sets one,
// defaultMemoryPercent of memTotal otherwise. A job's own memory_max is applied on top by the launcher (jobMemory),
// never above this cap.
//
// There is no silent fixed fallback (the owner rejected the old 1 GiB): with an unknown RAM a fixed byte value still
// works, and anything that needs the RAM (the default, or a percentage) is an error, so the start is refused. A cap
// that comes out below minMachineMemory (a host of under 80 MiB, or a tiny percentage) is refused as well.
func (e executionConfig) limit(root bool, memTotal uint64) (uint64, uint64, error) {
	l, tasks := e.Limits.NonRoot, uint64(defaultNonRootTasks)
	if root {
		l, tasks = e.Limits.Root, defaultRootTasks
	}
	if l.TasksMax != 0 {
		tasks = uint64(l.TasksMax)
	}
	var mem uint64
	switch {
	case l.MemoryMax != "":
		v, err := parseMemoryLimit(l.MemoryMax, memTotal)
		if err != nil {
			return 0, 0, fmt.Errorf("execution.limits memory_max %q: %w", l.MemoryMax, err)
		}
		mem = v
		if !strings.HasSuffix(l.MemoryMax, "%") {
			return mem, tasks, nil // a fixed value is the administrator's, whatever the floor says (checkHost warns)
		}
	case memTotal == 0:
		return 0, 0, errors.New("the host memory is unknown and runner.json sets no fixed memory_max")
	default:
		mem = percentOf(memTotal, defaultMemoryPercent)
	}
	if mem < minMachineMemory {
		return 0, 0, fmt.Errorf("the memory cap %d bytes is below the floor of %d bytes", mem, uint64(minMachineMemory))
	}
	return mem, tasks, nil
}

// fixedMemoryCap: runner.json sets a fixed byte memory_max (not a percentage) for every class the launcher serves, so
// the launcher can always compute the cap, whatever the host RAM says.
func (e executionConfig) fixedMemoryCap() bool {
	fixed := func(l unitLimit) bool { return l.MemoryMax != "" && !strings.HasSuffix(l.MemoryMax, "%") }
	return fixed(e.Limits.NonRoot) && (e.AllowRoot == nil || fixed(e.Limits.Root))
}

// jobMemory is the memory cap of a task unit: the machine cap, lowered to the job's memory_max when it names one.
// The job can only lower it: the launcher decides, whatever the runner asks for.
func jobMemory(machine, job uint64) uint64 {
	if job == 0 {
		return machine
	}
	return min(machine, job)
}

// percentOf is n percent of total without overflow or the loss of the remainder.
func percentOf(total, n uint64) uint64 { return total/100*n + total%100*n/100 }

// parseMemoryLimit reads a memory_max of runner.json: a byte size (parseByteSize) or a percentage of memTotal ("50%",
// 1 to 100). A percentage needs the host's RAM: with memTotal 0 it is an error.
func parseMemoryLimit(s string, memTotal uint64) (uint64, error) {
	pct, ok := strings.CutSuffix(s, "%")
	if !ok {
		return parseByteSize(s)
	}
	n, err := strconv.ParseUint(pct, 10, 8)
	if err != nil || n == 0 || n > 100 || len(pct) > 3 {
		return 0, errors.New("invalid percentage")
	}
	if memTotal == 0 {
		return 0, errors.New("host memory unknown")
	}
	return percentOf(memTotal, n), nil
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

// protectedTrees are system paths that a task account must not be able to write at, under or above: a write there
// gives root (configuration, the runner's binary and units, libraries, cron, package maintainer scripts, kernel and
// runtime interfaces, the bus and the runner's own runtime paths). /run itself is refused as their parent; another
// /run/<app> path is a warning (checkAccountHost). The list is not exhaustive (managed-scripts.md 4.1, L2).
var protectedTrees = []string{
	"/etc", "/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32", "/boot", "/proc", "/sys", "/dev",
	"/run/systemd", "/run/dbus", "/run/webkit-runner", launcherSocket,
	"/var/lib/webkit-runner", "/var/lib/systemd", "/var/lib/dpkg", "/var/lib/rpm", "/var/spool/cron",
}

// overlaps reports whether p is d, lies under d or lies above d.
func overlaps(p, d string) bool { return under(p, d) || under(d, p) }

// protectedPaths are the paths no account may write at, under or above: protectedTrees, the runner's state directory,
// the configured interpreters, and the working directories and executables of root tasks. stateDir and rootPaths come
// from the rest of the configuration.
func (e executionConfig) protectedPaths(stateDir string, rootPaths []string) []string {
	out := append([]string{}, protectedTrees...)
	if stateDir != "" {
		out = append(out, stateDir)
	}
	for _, name := range slices.Sorted(maps.Keys(e.Interpreters)) {
		out = append(out, e.Interpreters[name])
	}
	if e.AllowRoot != nil {
		out = append(out, e.AllowRoot.rootDir())
	}
	return append(out, rootPaths...)
}

// validateScripts checks the managed-script and root parts of the execution block. binding is the runner's own scope
// and environment: a copied allow_root that does not name them refuses the start (4.1). stateDir and rootPaths (the
// working directories and executables of root catalog entries) are paths no account may write.
func (e executionConfig) validateScripts(scope, env, stateDir string, rootPaths []string) error {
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
	protected := e.protectedPaths(stateDir, rootPaths)
	for _, a := range e.Accounts {
		if err := a.validate(protected); err != nil {
			return fmt.Errorf("execution.accounts %q: %w", a.Name, err)
		}
		if seen[a.Name] {
			return fmt.Errorf("execution.accounts %q is listed twice", a.Name)
		}
		seen[a.Name] = true
	}
	for _, l := range []unitLimit{e.Limits.NonRoot, e.Limits.Root} {
		if l.MemoryMax != "" {
			// 1<<40 stands for the host's RAM here: only the form is checked, a percentage needs no real value.
			if _, err := parseMemoryLimit(l.MemoryMax, 1<<40); err != nil {
				return errors.New("execution.limits memory_max must be a size such as 1G or 512M, or a percentage of the RAM such as 50%")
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

// validate checks an account on its own. protected are the paths its writable paths must not overlap.
func (a account) validate(protected []string) error {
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
		if err := writablePathProblem(p, protected); err != nil {
			return err
		}
	}
	return nil
}

// writablePathProblem checks one ReadWritePaths= entry of a non-root task unit (an account's, or a catalog entry's
// read_write_paths) on its own. protected are the paths it must not overlap.
func writablePathProblem(p string, protected []string) error {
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
	for _, d := range protected {
		if cleanAbs(d) && overlaps(p, d) {
			return fmt.Errorf("%s covers or lies in %s, which only root may write: a task that writes there can gain root", p, d)
		}
	}
	return nil
}

// unitDirProblem reports why a non-root catalog entry's working directory cannot be used in a task unit: the unit has
// PrivateTmp=yes and ProtectHome=yes, so a directory there does not exist for the task (runner-privilege.md 3.3 step 3).
func (t task) unitDirProblem() error {
	d := filepath.Clean(t.WorkingDir)
	if t.root() || !under(d, "/tmp", "/var/tmp", "/home", "/root", "/run/user") {
		return nil
	}
	return fmt.Errorf("the working directory %s is under /tmp, /var/tmp or a home directory, which a task unit cannot see", d)
}

// hostView is the host state that the host checks read; tests replace it.
type hostView struct {
	readFile func(path string) ([]byte, error)
	lstat    func(path string) (fs.FileInfo, error)
	resolve  func(path string) (string, error)
	readlink func(path string) (string, error)
}

// systemHost is the real host. A variable so that tests can prove the runner and the launcher go through it.
var systemHost = hostView{readFile: os.ReadFile, lstat: os.Lstat, resolve: filepath.EvalSymlinks, readlink: os.Readlink}

// Groups an account must not hold (L2). A task gets only its primary group (setgroups to none, NoNewPrivileges), but
// every process of the same uid elsewhere on the host holds the uid's other groups, and a task can reach those
// processes (M1: signals, /proc, memory where Yama ptrace_scope is 0). So an account in one of these groups, primary or
// supplementary, is not a boundary: each gives root or the means to take it (raw disks and kernel memory, password
// hashes, a container or VM daemon, sudo).
var rootEquivalentGroups = []string{
	"root", "disk", "kmem", "shadow", "docker", "lxd", "incus-admin", "libvirt", "libvirtd", "microk8s", "sudo", "wheel",
}

// Groups that read every log (system logs, the whole journal): refused as the task's own (primary) group, which the
// task holds; a warning as a supplementary group, which discloses logs only through another process of the uid.
var logReaderGroups = []string{"adm", "systemd-journal"}

// Groups whose weight depends on the host, refused only where it gives root there and a warning elsewhere:
//   - staff: Debian's /usr/local was root:staff 2775, and root runs what is in /usr/local/bin (this runner included).
//     Refused when /usr/local or /usr/local/bin is group-writable by staff on this host.
//   - admin: the sudo group of Ubuntu before 12.04, still in Ubuntu's sudoers. Refused on Ubuntu.
const (
	staffGroup = "staff"
	adminGroup = "admin"
)

type groupEntry struct {
	name    string
	gid     uint32
	members []string
}

// parseGroups reads /etc/group text. Malformed lines are skipped (a name service other than files is not seen).
func parseGroups(data []byte) []groupEntry {
	var out []groupEntry
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) != 4 || f[0] == "" {
			continue
		}
		gid, err := strconv.ParseUint(f[2], 10, 32)
		if err != nil {
			continue
		}
		g := groupEntry{name: f[0], gid: uint32(gid)}
		for _, m := range strings.Split(f[3], ",") {
			if m = strings.TrimSpace(m); m != "" {
				g.members = append(g.members, m)
			}
		}
		out = append(out, g)
	}
	return out
}

// passwdEntries returns the names and primary gids of the /etc/passwd entries with the given uid.
func passwdEntries(data []byte, uid uint32) (names []string, gids []uint32) {
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) < 4 || f[0] == "" {
			continue
		}
		u, err1 := strconv.ParseUint(f[2], 10, 32)
		g, err2 := strconv.ParseUint(f[3], 10, 32)
		if err1 != nil || err2 != nil || uint32(u) != uid {
			continue
		}
		names, gids = append(names, f[0]), append(gids, uint32(g))
	}
	return names, gids
}

// hostFacts are what the group check needs from the host, read once per check.
type hostFacts struct {
	groups []groupEntry
	passwd []byte
	ubuntu bool
	// staffWrites: /usr/local or /usr/local/bin is group-writable and owned by the staff group.
	staffWrites bool
	// runnerUIDs and runnerGIDs are the reserved identity of the runner user (runnerUserName): the uid and primary gid
	// of its /etc/passwd entries and the gid of its /etc/group entry. Empty when the user does not exist.
	runnerUIDs, runnerGIDs []uint32
}

func readHostFacts(h hostView) (hostFacts, error) {
	group, err := h.readFile("/etc/group")
	if err != nil {
		return hostFacts{}, fmt.Errorf("read /etc/group to check the account's groups: %w", err)
	}
	passwd, err := h.readFile("/etc/passwd")
	if err != nil {
		return hostFacts{}, fmt.Errorf("read /etc/passwd to check the account's groups: %w", err)
	}
	f := hostFacts{groups: parseGroups(group), passwd: passwd}
	f.runnerUIDs, f.runnerGIDs = passwdByName(passwd, runnerUserName)
	for _, g := range f.groups {
		if g.name == runnerUserName {
			f.runnerGIDs = append(f.runnerGIDs, g.gid)
		}
	}
	if osRelease, err := h.readFile("/etc/os-release"); err == nil {
		for _, line := range strings.Split(string(osRelease), "\n") {
			key, value, _ := strings.Cut(line, "=")
			value = strings.Trim(value, `"'`)
			if (key == "ID" && value == "ubuntu") || (key == "ID_LIKE" && slices.Contains(strings.Fields(value), "ubuntu")) {
				f.ubuntu = true
			}
		}
	}
	for _, g := range f.groups {
		if g.name != staffGroup {
			continue
		}
		for _, dir := range []string{"/usr/local", "/usr/local/bin"} {
			if info, err := h.lstat(dir); err == nil {
				if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Gid == g.gid && info.Mode().Perm()&0o020 != 0 {
					f.staffWrites = true
				}
			}
		}
	}
	return f, nil
}

// passwdByName returns the uids and primary gids of the /etc/passwd entries with the given name.
func passwdByName(data []byte, name string) (uids, gids []uint32) {
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) < 4 || f[0] != name {
			continue
		}
		u, err1 := strconv.ParseUint(f[2], 10, 32)
		g, err2 := strconv.ParseUint(f[3], 10, 32)
		if err1 != nil || err2 != nil {
			continue
		}
		uids, gids = append(uids, uint32(u)), append(gids, uint32(g))
	}
	return uids, gids
}

// reservedProblem refuses the runner user's uid or gid as a task identity (runner-privilege.md 2.3).
func (f hostFacts) reservedProblem(uid, gid uint32) error {
	if slices.Contains(f.runnerUIDs, uid) || slices.Contains(f.runnerGIDs, gid) {
		return fmt.Errorf("uid %d gid %d is the identity of the %s user, which is reserved for the runner", uid, gid, runnerUserName)
	}
	return nil
}

// runnerGroupMember refuses an identity that holds the runner user's group (any /etc/group line with the runner's gid or
// primary gid) as a supplementary group (runner-privilege.md
// 2.3, 3B): by its name in the member list of that group, or through another passwd entry of the same uid whose primary
// group it is. reservedProblem covers the uid and the primary gid only. Such an account would reach the launcher socket
// of a host that uses the runner-group variant (the peer check still refuses it) and files the runner makes group
// readable.
func (f hostFacts) runnerGroupMember(uid uint32, names []string, otherGIDs []uint32) error {
	for _, g := range f.groups {
		// By gid, not by name: the kernel grants a group by its gid, so an /etc/group line with another name and the
		// runner's gid (an alias, or the runner's primary gid under another name) is the runner's group as well.
		if !slices.Contains(f.runnerGIDs, g.gid) {
			continue
		}
		for _, n := range names {
			if slices.Contains(g.members, n) {
				return fmt.Errorf("uid %d (%s) is a member of the group %s (gid %d), which is reserved for the runner", uid, n, g.name, g.gid)
			}
		}
	}
	for _, gid := range otherGIDs {
		if slices.Contains(f.runnerGIDs, gid) {
			return fmt.Errorf("uid %d has gid %d (the group %s) as a supplementary group, which is reserved for the runner", uid, gid, runnerUserName)
		}
	}
	return nil
}

// checkGroups refuses an identity (a configured name, may be empty, a uid and the task's gid) that is the reserved
// runner identity or holds a root-equivalent group, and warns about a group that discloses logs or gives root only on
// other hosts.
func (f hostFacts) checkGroups(name string, uid, gid uint32) (warnings []string, err error) {
	if err := f.reservedProblem(uid, gid); err != nil {
		return nil, err
	}
	names, others := passwdEntries(f.passwd, uid)
	if name != "" {
		names = append(names, name)
	}
	if err := f.runnerGroupMember(uid, names, others); err != nil {
		return nil, err
	}
	for _, g := range f.groups {
		refused := slices.Contains(rootEquivalentGroups, g.name) || (g.name == staffGroup && f.staffWrites) || (g.name == adminGroup && f.ubuntu)
		logs := slices.Contains(logReaderGroups, g.name)
		lesser := g.name == staffGroup || g.name == adminGroup
		if !refused && !logs && !lesser {
			continue
		}
		primary := g.gid == gid
		supplementary := slices.Contains(others, g.gid)
		for _, n := range names {
			supplementary = supplementary || slices.Contains(g.members, n)
		}
		switch {
		case !primary && !supplementary:
		case refused:
			return nil, fmt.Errorf("uid %d gid %d holds the group %s, which gives root on this host; use an account without it", uid, gid, g.name)
		case logs && primary:
			return nil, fmt.Errorf("gid %d is the group %s, which reads every log; use a dedicated group", gid, g.name)
		case logs:
			warnings = append(warnings, fmt.Sprintf("uid %d is a member of the group %s, which reads every log; "+
				"the task itself does not get it, other processes of the uid do", uid, g.name))
		default:
			warnings = append(warnings, fmt.Sprintf("uid %d holds the group %s, which gives root on some hosts (not on this one as "+
				"configured now); remove it if the host changes", uid, g.name))
		}
	}
	return warnings, nil
}

// maxPathLinks bounds the links followed by pathProblem (the kernel's own limit is 40).
const maxPathLinks = 40

// pathProblem reports why a directory, or a directory above it, can be written by a non-root user, who could then plant
// files there or replace it. The path is resolved one component at a time, as the kernel does: every directory that is
// entered, whether through the configured path or through the target of a link, must be owned by root and closed to
// group and others. A link lives in a directory that was entered before it was read, so every directory that holds a
// link is checked too, however many links are chained (a link whose target contains another link, and so on).
func pathProblem(h hostView, dir string) error {
	if !filepath.IsAbs(dir) || h.readlink == nil {
		return fmt.Errorf("cannot be checked: %q is not an absolute path", dir)
	}
	cur := "/"
	if err := enteredDirProblem(h, cur); err != nil {
		return err
	}
	rest := pathParts(dir)
	for links := 0; len(rest) > 0; {
		part := rest[0]
		rest = rest[1:]
		if part == ".." {
			cur = filepath.Dir(cur) // cur is physical and was checked when it was entered
			continue
		}
		next := filepath.Join(cur, part)
		info, err := h.lstat(next)
		if err != nil {
			return fmt.Errorf("cannot be checked: %w", err)
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			if err := dirInfoProblem(next, info); err != nil {
				return err
			}
			cur = next
			continue
		}
		// cur holds this link and has been checked: only root can repoint it.
		if links++; links > maxPathLinks {
			return fmt.Errorf("cannot be checked: too many links in the path to %s", dir)
		}
		target, err := h.readlink(next)
		if err != nil {
			return fmt.Errorf("cannot be checked: %w", err)
		}
		if filepath.IsAbs(target) {
			cur = "/"
		}
		rest = append(pathParts(target), rest...)
	}
	return nil
}

// pathParts splits a path into its components, without empty and "." ones.
func pathParts(p string) []string {
	var out []string
	for _, part := range strings.Split(p, "/") {
		if part != "" && part != "." {
			out = append(out, part)
		}
	}
	return out
}

func enteredDirProblem(h hostView, p string) error {
	info, err := h.lstat(p)
	if err != nil {
		return fmt.Errorf("cannot be checked: %w", err)
	}
	return dirInfoProblem(p, info)
}

func dirInfoProblem(p string, info fs.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case !ok:
		return fmt.Errorf("cannot be checked: no owner for %s", p)
	case !info.IsDir():
		return fmt.Errorf("cannot be checked: %s is not a directory", p)
	case st.Uid != 0 || info.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("is writable by a non-root user through %s (owner uid %d, mode %04o)", p, st.Uid, info.Mode().Perm())
	}
	return nil
}

// rootDirProblem reports why a root task's working directory is unsafe (L2): a non-root user could plant files that a
// root script reads or runs from there.
func rootDirProblem(h hostView, dir string) error {
	switch {
	case under(dir, "/root"):
		// Root's home: hidden from the runner and the launcher by ProtectHome=yes, so it cannot be checked here.
		return nil
	case under(dir, "/home", "/run/user"):
		return errors.New("is in a user's home directory")
	}
	return pathProblem(h, dir)
}

// protectedPaths of the whole configuration (validate passes the same list to every account).
func (c config) protectedPaths() []string {
	return c.Execution.protectedPaths(c.StateDir, c.rootPaths())
}

// rootPaths are the working directories and executables of root catalog entries.
func (c config) rootPaths() []string {
	var out []string
	for _, t := range c.Tasks {
		if t.root() && filepath.IsAbs(t.WorkingDir) && filepath.IsAbs(t.Executable) {
			out = append(out, filepath.Clean(t.WorkingDir), filepath.Clean(t.Executable))
		}
	}
	return out
}

// checkAccountHost checks one account against the host: its groups, and its writable paths after resolving links
// (systemd follows them for ReadWritePaths=). A path that does not exist is left to the unit, which then fails to
// start. facts may be read once for several accounts.
func checkAccountHost(h hostView, facts hostFacts, a account, protected []string) (warnings []string, err error) {
	warnings, err = facts.checkGroups(a.Name, a.UID, a.GID)
	if err != nil {
		return nil, err
	}
	more, err := checkWritableHost(h, a.writablePaths(), protected)
	if err != nil {
		return nil, err
	}
	return append(warnings, more...), nil
}

// checkCatalogHost checks a non-root catalog entry that runs in a task unit against the host: the reserved identity
// and its groups, its working directory, and its read_write_paths after resolving links. The runner (checkHost, in
// the launcher model) and the launcher (launcher/2 start) apply it alike.
func checkCatalogHost(h hostView, facts hostFacts, t task, protected []string) (warnings []string, err error) {
	warnings, err = facts.checkGroups("", t.UID, t.GID)
	if err != nil {
		return nil, err
	}
	if err := t.unitDirProblem(); err != nil {
		return nil, err
	}
	more, err := checkWritableHost(h, t.ReadWritePaths, protected)
	if err != nil {
		return nil, err
	}
	return append(warnings, more...), nil
}

// checkWritableHost checks the ReadWritePaths= of a non-root task unit after resolving links (systemd follows them).
func checkWritableHost(h hostView, paths, protected []string) (warnings []string, err error) {
	for _, p := range paths {
		real, err := h.resolve(p)
		if err != nil {
			continue
		}
		for _, d := range protected {
			if cleanAbs(d) && overlaps(real, d) {
				return nil, fmt.Errorf("%s resolves to %s, which covers or lies in %s, which only root may write", p, real, d)
			}
		}
		if under(real, "/home", "/root", "/run/user", "/tmp", "/var/tmp") {
			return nil, fmt.Errorf("%s resolves to %s, which a task unit cannot see or write", p, real)
		}
		if under(real, "/run") {
			warnings = append(warnings, fmt.Sprintf("%s is under /run: make sure no root service trusts files there", real))
		}
	}
	return warnings, nil
}

// hostRefusals are the parts of the configuration that the host checks disabled at runner start (L2). Everything
// else keeps running: one refused account or catalog entry never stops the runner, scripts, root or other entries.
type hostRefusals struct {
	accounts map[string]string  // account name -> why
	catalog  map[taskKey]string // catalog entry -> why
	rootDir  string             // why allow_root's working directory is refused; "" when it is fine
}

func (h hostRefusals) account(name string) (string, bool) {
	why, ok := h.accounts[name]
	return why, ok
}

func (h hostRefusals) entry(k taskKey) (string, bool) {
	why, ok := h.catalog[k]
	return why, ok
}

// checkHost applies the host checks to the whole configuration for the runner: the groups and resolved paths of every
// account, the group of every non-root catalog entry, and the ownership of every root working directory. A failure
// disables only the part it concerns. warnings are for the operator.
func (c config) checkHost(h hostView) (refused hostRefusals, warnings []string) {
	refused = hostRefusals{accounts: map[string]string{}, catalog: map[taskKey]string{}}
	facts, factsErr := readHostFacts(h)
	protected := c.protectedPaths()
	// A fixed machine cap under 64 MiB is kept (refusing it would stop a runner that works today) but is worth a word:
	// a job's memory_max cannot go below 64 MiB, and such a cap leaves a task almost nothing.
	for kind, l := range map[string]unitLimit{"non_root": c.Execution.Limits.NonRoot, "root": c.Execution.Limits.Root} {
		if v, err := parseByteSize(l.MemoryMax); l.MemoryMax != "" && err == nil && v < minMachineMemory {
			warnings = append(warnings, fmt.Sprintf("execution.limits.%s.memory_max %s is below 64 MiB, the smallest limit a job may ask for", kind, l.MemoryMax))
		}
	}
	for _, a := range c.Execution.Accounts {
		err := factsErr
		if err == nil {
			var ws []string
			ws, err = checkAccountHost(h, facts, a, protected)
			for _, line := range ws {
				warnings = append(warnings, fmt.Sprintf("execution.accounts %q: %s", a.Name, line))
			}
		}
		if err != nil {
			refused.accounts[a.Name] = err.Error()
		}
	}
	if r := c.Execution.AllowRoot; r != nil {
		if err := rootDirProblem(h, r.rootDir()); err != nil {
			refused.rootDir = fmt.Sprintf("the root working directory %s %v", r.rootDir(), err)
		}
	}
	for _, t := range c.Tasks {
		var err error
		switch {
		case t.root():
			if p := rootDirProblem(h, filepath.Clean(t.WorkingDir)); p != nil {
				err = fmt.Errorf("the root working directory %s %w", filepath.Clean(t.WorkingDir), p)
			}
		case factsErr != nil:
			err = factsErr
		case c.Execution.catalogLauncher():
			// The entry runs in its own task unit: the launcher applies the same checks at every start.
			var ws []string
			ws, err = checkCatalogHost(h, facts, t, protected)
			for _, line := range ws {
				warnings = append(warnings, fmt.Sprintf("catalog entry %q: %s", t.ID, line))
			}
		default:
			var ws []string
			ws, err = facts.checkGroups("", t.UID, t.GID)
			for _, line := range ws {
				warnings = append(warnings, fmt.Sprintf("catalog entry %q: %s", t.ID, line))
			}
			if len(t.ReadWritePaths) > 0 {
				warnings = append(warnings, fmt.Sprintf("catalog entry %q: read_write_paths takes effect only with execution.catalog_exec \"launcher\"", t.ID))
			}
		}
		if err != nil {
			refused.catalog[t.key()] = err.Error()
		}
	}
	return refused, warnings
}

// prepareRunConfig applies the host checks for `webkit-runner run` and logs what they found. drain, enroll and setup
// never call it, so a host change can never block an upgrade, a rollback or an enrollment.
func prepareRunConfig(cfg config) config {
	refused, warnings := cfg.checkHost(systemHost)
	for _, w := range warnings {
		log.Printf("runner configuration: warning: %s", w)
	}
	for _, name := range slices.Sorted(maps.Keys(refused.accounts)) {
		log.Printf("runner configuration: account %q is disabled on this machine: %s", name, refused.accounts[name])
	}
	if refused.rootDir != "" {
		log.Printf("runner configuration: root scripts are disabled on this machine: %s", refused.rootDir)
	}
	for _, t := range cfg.Tasks {
		if why, ok := refused.entry(t.key()); ok {
			log.Printf("runner configuration: catalog entry %q is disabled on this machine: %s", t.ID, why)
		}
	}
	cfg.refused = refused
	return cfg
}
