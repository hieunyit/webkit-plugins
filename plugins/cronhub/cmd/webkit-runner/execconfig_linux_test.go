package main

import (
	"io/fs"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	execScope = "10000000-0000-4000-8000-000000000002"
	execJob   = "10000000-0000-4000-8000-0000000000a1"
)

// execBase is a valid configuration with the given execution block.
func execBase(e executionConfig) *config {
	return &config{Server: "https://central.example", RunnerID: "10000000-0000-4000-8000-000000000001", ScopeID: execScope,
		Environment: "prod", StateDir: "/var/lib/webkit-runner", Execution: e}
}

func backupAccount() account {
	return account{Name: "backup", UID: 1901, GID: 1901, WorkingDir: "/var/lib/backup", Home: "/var/lib/backup", ReadWritePaths: []string{"/var/backups/db"}}
}

func fullExecution() executionConfig {
	return executionConfig{
		CentralSlots: 2, LocalSlots: 8, MaxRunSeconds: 21600, ManagedScripts: true,
		Interpreters: map[string]string{"bash": "/usr/bin/bash", "python3": "/usr/bin/python3"},
		Accounts:     []account{backupAccount()},
		Limits:       unitLimits{NonRoot: unitLimit{MemoryMax: "1G", TasksMax: 256}, Root: unitLimit{MemoryMax: "4G", TasksMax: 1024}},
		AllowRoot:    &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}, WorkingDir: "/root"},
	}
}

func rootCatalogEntry(uid, gid uint32) task {
	return task{ID: "restart", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/true", WorkingDir: "/", UID: uid, GID: gid, TimeoutSeconds: 60}
}

func TestExecutionBlockOfTheADIsAccepted(t *testing.T) {
	cfg := execBase(fullExecution())
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	if !cfg.Execution.optedIn() {
		t.Fatal("managed_scripts and allow_root opt in")
	}
	if (executionConfig{}).optedIn() || !(executionConfig{ManagedScripts: true}).optedIn() || !(executionConfig{AllowRoot: &allowRoot{}}).optedIn() {
		t.Fatal("optedIn is managed_scripts or a present allow_root")
	}
	if a, ok := cfg.Execution.account("backup"); !ok || a.UID != 1901 || a.home() != "/var/lib/backup" {
		t.Fatalf("account lookup: %+v %v", a, ok)
	}
	if _, ok := cfg.Execution.account("root"); ok {
		t.Fatal("root is never an account")
	}
	if got := backupAccount().writablePaths(); len(got) != 2 || got[0] != "/var/lib/backup" || got[1] != "/var/backups/db" {
		t.Fatalf("writable paths: %v", got)
	}
	if h := (account{WorkingDir: "/srv/x"}).home(); h != "/srv/x" {
		t.Fatalf("home defaults to the working directory: %s", h)
	}
	if d := (&allowRoot{}).rootDir(); d != "/root" {
		t.Fatalf("root dir default: %s", d)
	}
	if d := (&allowRoot{WorkingDir: "/srv/root"}).rootDir(); d != "/srv/root" {
		t.Fatalf("root dir: %s", d)
	}
}

func TestAccountPathsAreRefused(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(a *account)
		match string
	}{
		{"working dir under /tmp", func(a *account) { a.WorkingDir = "/tmp/work" }, "/tmp"},
		{"working dir under /var/tmp", func(a *account) { a.WorkingDir = "/var/tmp/work" }, "/tmp"},
		{"working dir is /tmp itself", func(a *account) { a.WorkingDir = "/tmp" }, "/tmp"},
		{"working dir is /var/tmp itself", func(a *account) { a.WorkingDir = "/var/tmp" }, "/tmp"},
		{"working dir under /home", func(a *account) { a.WorkingDir = "/home/x" }, "home"},
		{"working dir under /root", func(a *account) { a.WorkingDir = "/root/x" }, "home"},
		{"working dir under /run/user", func(a *account) { a.WorkingDir = "/run/user/1000/x" }, "home"},
		{"rw path under /tmp", func(a *account) { a.ReadWritePaths = []string{"/tmp/out"} }, "/tmp"},
		{"rw path under /var/tmp", func(a *account) { a.ReadWritePaths = []string{"/var/tmp/out"} }, "/tmp"},
		{"rw path under /home", func(a *account) { a.ReadWritePaths = []string{"/home/x/out"} }, "home"},
		{"rw path is /", func(a *account) { a.ReadWritePaths = []string{"/"} }, "absolute clean"},
		{"rw path relative", func(a *account) { a.ReadWritePaths = []string{"out"} }, "absolute clean"},
		{"rw path not clean", func(a *account) { a.ReadWritePaths = []string{"/var/a/../b"} }, "absolute clean"},
		{"rw path trailing slash", func(a *account) { a.ReadWritePaths = []string{"/var/b/"} }, "absolute clean"},
		{"working dir /", func(a *account) { a.WorkingDir = "/" }, "absolute clean"},
		{"home relative", func(a *account) { a.Home = "backup" }, "absolute clean"},
		{"uid 0", func(a *account) { a.UID = 0 }, "non-root"},
		{"gid 0", func(a *account) { a.GID = 0 }, "non-root"},
		{"uid above int32", func(a *account) { a.UID = 1 << 31 }, "non-root"},
		{"name root", func(a *account) { a.Name = "root" }, "other than root"},
		{"name catalog", func(a *account) { a.Name = "catalog" }, "other than root"},
		{"name with upper case", func(a *account) { a.Name = "Backup" }, "POSIX"},
		{"empty name", func(a *account) { a.Name = "" }, "POSIX"},
		{"name too long", func(a *account) { a.Name = "a" + strings.Repeat("b", 32) }, "POSIX"},
		{"name with a slash", func(a *account) { a.Name = "a/b" }, "POSIX"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := backupAccount()
			tc.edit(&a)
			cfg := execBase(executionConfig{ManagedScripts: true, Accounts: []account{a}})
			err := cfg.validate()
			if err == nil || !strings.Contains(err.Error(), tc.match) {
				t.Fatalf("got %v, want an error mentioning %q", err, tc.match)
			}
		})
	}
	// A path that merely starts like a forbidden one is fine.
	a := backupAccount()
	a.WorkingDir, a.ReadWritePaths = "/tmpfiles/x", []string{"/homes/data", "/var/tmpdata"}
	if err := execBase(executionConfig{ManagedScripts: true, Accounts: []account{a}}).validate(); err != nil {
		t.Fatalf("/tmpfiles is not /tmp: %v", err)
	}
}

func TestAccountListLimits(t *testing.T) {
	a := backupAccount()
	for n := 0; n <= maxRWPaths; n++ {
		a.ReadWritePaths = a.ReadWritePaths[:0]
		for i := range n {
			a.ReadWritePaths = append(a.ReadWritePaths, "/var/data/"+string(rune('a'+i)))
		}
		err := execBase(executionConfig{ManagedScripts: true, Accounts: []account{a}}).validate()
		if (n <= maxRWPaths) != (err == nil) {
			t.Fatalf("%d paths: %v", n, err)
		}
	}
	a.ReadWritePaths = nil
	for i := range maxRWPaths + 1 {
		a.ReadWritePaths = append(a.ReadWritePaths, "/var/data/"+string(rune('a'+i)))
	}
	if err := execBase(executionConfig{ManagedScripts: true, Accounts: []account{a}}).validate(); err == nil || !strings.Contains(err.Error(), "at most 16") {
		t.Fatalf("17 read_write_paths: %v", err)
	}
	dup := execBase(executionConfig{ManagedScripts: true, Accounts: []account{backupAccount(), backupAccount()}})
	if err := dup.validate(); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("duplicate account: %v", err)
	}
	var many []account
	for i := range maxAccounts + 1 {
		many = append(many, account{Name: "a" + string(rune('a'+i%26)) + string(rune('a'+i/26)), UID: uint32(2000 + i), GID: uint32(2000 + i), WorkingDir: "/srv/a"})
	}
	if err := execBase(executionConfig{ManagedScripts: true, Accounts: many}).validate(); err == nil || !strings.Contains(err.Error(), "at most 32") {
		t.Fatalf("33 accounts: %v", err)
	}
	if err := execBase(executionConfig{ManagedScripts: true, Accounts: many[:maxAccounts]}).validate(); err != nil {
		t.Fatalf("32 accounts: %v", err)
	}
}

func TestInterpreterConfiguration(t *testing.T) {
	for name, interpreters := range map[string]map[string]string{
		"unknown interpreter":    {"perl": "/usr/bin/perl"},
		"relative path":          {"bash": "bin/bash"},
		"path with dot dot":      {"bash": "/usr/bin/../bin/bash"},
		"empty path":             {"bash": ""},
		"bare name":              {"python3": "python3"},
		"directory-like":         {"sh": "/"},
		"too many (unknown 4th)": {"bash": "/usr/bin/bash", "sh": "/bin/sh", "python3": "/usr/bin/python3", "zsh": "/usr/bin/zsh"},
	} {
		if err := execBase(executionConfig{ManagedScripts: true, Interpreters: interpreters}).validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := map[string]string{"bash": "/usr/bin/bash", "sh": "/usr/bin/dash", "python3": "/usr/bin/python3"}
	if err := execBase(executionConfig{ManagedScripts: true, Interpreters: ok}).validate(); err != nil {
		t.Fatal(err)
	}
	if got := scriptInterpreters["bash"]; len(got) != 2 || got[0] != "--noprofile" || got[1] != "--norc" {
		t.Fatalf("bash flags: %v", got)
	}
	if got := scriptInterpreters["python3"]; len(got) != 2 || got[0] != "-I" || got[1] != "-B" {
		t.Fatalf("python3 flags: %v", got)
	}
	if got, ok := scriptInterpreters["sh"]; !ok || len(got) != 0 {
		t.Fatalf("sh takes no flags: %v", got)
	}
}

func TestMemoryAndTaskLimitValues(t *testing.T) {
	for in, want := range map[string]uint64{"1G": 1 << 30, "512M": 512 << 20, "1073741824": 1 << 30, "64K": 64 << 10, "2T": 2 << 40, "1": 1} {
		got, err := parseByteSize(in)
		if err != nil || got != want {
			t.Errorf("%q: got %d, %v", in, got, err)
		}
		if err := execBase(executionConfig{ManagedScripts: true, Limits: unitLimits{NonRoot: unitLimit{MemoryMax: in}}}).validate(); err != nil {
			t.Errorf("%q refused by the configuration: %v", in, err)
		}
	}
	for _, in := range []string{"1X", "0", "-1", "", "G", "1g", "1.5G", "1 G", "0G", "+1", " 1", "1GB", "99999999999999999999", "5000000000T"} {
		if _, err := parseByteSize(in); err == nil {
			t.Errorf("%q accepted by parseByteSize", in)
		}
		if in == "" {
			continue // an empty value is "not set"
		}
		for _, root := range []bool{false, true} {
			l := unitLimits{}
			if root {
				l.Root.MemoryMax = in
			} else {
				l.NonRoot.MemoryMax = in
			}
			if err := execBase(executionConfig{ManagedScripts: true, Limits: l}).validate(); err == nil || !strings.Contains(err.Error(), "memory_max") {
				t.Errorf("%q (root=%t): %v", in, root, err)
			}
		}
	}
	for tasks, ok := range map[int]bool{0: true, 1: true, 256: true, maxTasksPerUnit: true, -1: false, maxTasksPerUnit + 1: false} {
		for _, root := range []bool{false, true} {
			l := unitLimits{}
			if root {
				l.Root.TasksMax = tasks
			} else {
				l.NonRoot.TasksMax = tasks
			}
			err := execBase(executionConfig{ManagedScripts: true, Limits: l}).validate()
			if ok != (err == nil) {
				t.Errorf("tasks_max %d (root=%t): %v", tasks, root, err)
			}
		}
	}
}

func TestLimitDefaultsAndOverrides(t *testing.T) {
	const ram = 16 << 30
	lim := func(e executionConfig, root bool, total uint64) (uint64, uint64) {
		t.Helper()
		mem, tasks, err := e.limit(root, total)
		if err != nil {
			t.Fatal(err)
		}
		return mem, tasks
	}
	var e executionConfig
	// The default memory cap is 80 % of the RAM for both kinds (owner decision, Q5); tasks keep their defaults.
	want := percentOf(ram, 80)
	if mem, tasks := lim(e, false, ram); mem != want || tasks != 256 {
		t.Fatalf("non-root defaults: %d %d", mem, tasks)
	}
	if mem, tasks := lim(e, true, ram); mem != want || tasks != 1024 {
		t.Fatalf("root defaults: %d %d", mem, tasks)
	}
	e = executionConfig{Limits: unitLimits{NonRoot: unitLimit{MemoryMax: "512M", TasksMax: 32}, Root: unitLimit{MemoryMax: "8G", TasksMax: 2048}}}
	if mem, tasks := lim(e, false, ram); mem != 512<<20 || tasks != 32 {
		t.Fatalf("non-root override: %d %d", mem, tasks)
	}
	if mem, tasks := lim(e, true, ram); mem != 8<<30 || tasks != 2048 {
		t.Fatalf("root override: %d %d", mem, tasks)
	}
	// One field overridden keeps the default of the other.
	e = executionConfig{Limits: unitLimits{NonRoot: unitLimit{TasksMax: 10}, Root: unitLimit{MemoryMax: "2G"}}}
	if mem, tasks := lim(e, false, ram); mem != want || tasks != 10 {
		t.Fatalf("partial non-root: %d %d", mem, tasks)
	}
	if mem, tasks := lim(e, true, ram); mem != 2<<30 || tasks != 1024 {
		t.Fatalf("partial root: %d %d", mem, tasks)
	}
}

// With an unknown RAM there is no silent 1 GiB: a fixed byte value still works, everything that needs the RAM is refused.
func TestLimitWithUnknownHostMemory(t *testing.T) {
	fixed := executionConfig{Limits: unitLimits{NonRoot: unitLimit{MemoryMax: "2G"}}}
	if mem, _, err := fixed.limit(false, 0); err != nil || mem != 2<<30 {
		t.Fatalf("fixed value: %d %v", mem, err)
	}
	for name, e := range map[string]executionConfig{
		"the default":       {},
		"a percentage":      {Limits: unitLimits{NonRoot: unitLimit{MemoryMax: "50%"}}},
		"root has no value": {Limits: unitLimits{NonRoot: unitLimit{MemoryMax: "2G"}}},
	} {
		if _, _, err := e.limit(name == "root has no value", 0); err == nil {
			t.Errorf("%s: accepted with an unknown host memory", name)
		}
	}
}

func TestMachineMemoryFloor(t *testing.T) {
	// A percentage or the default that comes out under 64 MiB is refused; a fixed value is the administrator's.
	tiny := executionConfig{Limits: unitLimits{NonRoot: unitLimit{MemoryMax: "10%"}}}
	if _, _, err := tiny.limit(false, 500<<20); err == nil {
		t.Error("10% of 500 MiB (50 MiB) accepted")
	}
	if mem, _, err := tiny.limit(false, 700<<20); err != nil || mem != percentOf(700<<20, 10) {
		t.Errorf("10%% of 700 MiB: %d %v", mem, err)
	}
	if _, _, err := (executionConfig{}).limit(false, 64<<20); err == nil {
		t.Error("80% of 64 MiB accepted")
	}
	small := executionConfig{Limits: unitLimits{NonRoot: unitLimit{MemoryMax: "32M"}}}
	if mem, _, err := small.limit(false, 16<<30); err != nil || mem != 32<<20 {
		t.Errorf("a fixed 32M must keep working: %d %v", mem, err)
	}
	cfg := execBase(small)
	_, warnings := cfg.checkHost(fakeHost(nil, nil))
	found := false
	for _, w := range warnings {
		found = found || strings.Contains(w, "memory_max") && strings.Contains(w, "64 MiB")
	}
	if !found {
		t.Errorf("no warning for a cap below 64 MiB: %v", warnings)
	}
}

func TestMemoryLimitPercentage(t *testing.T) {
	for in, want := range map[string]uint64{"50%": 8 << 30, "100%": 16 << 30, "1%": uint64(16<<30) / 100, "80%": percentOf(16<<30, 80), "2G": 2 << 30} {
		got, err := parseMemoryLimit(in, 16<<30)
		if err != nil || got != want {
			t.Errorf("%q: got %d, %v, want %d", in, got, err, want)
		}
		if err := execBase(executionConfig{ManagedScripts: true, Limits: unitLimits{Root: unitLimit{MemoryMax: in}}}).validate(); err != nil {
			t.Errorf("%q refused by the configuration: %v", in, err)
		}
	}
	for _, in := range []string{"%", "0%", "101%", "1000%", "-5%", "5.5%", "5 %", "5%%", "+5%", "050%x"} {
		if _, err := parseMemoryLimit(in, 16<<30); err == nil {
			t.Errorf("%q accepted", in)
		}
		if err := execBase(executionConfig{ManagedScripts: true, Limits: unitLimits{Root: unitLimit{MemoryMax: in}}}).validate(); err == nil {
			t.Errorf("%q accepted by the configuration", in)
		}
	}
	if _, err := parseMemoryLimit("50%", 0); err == nil {
		t.Error("a percentage needs the host memory")
	}
	// An existing runner.json keeps parsing: the member name is unchanged and the byte forms are as before.
	if mem, _, _ := (executionConfig{Limits: unitLimits{NonRoot: unitLimit{MemoryMax: "50%"}}}).limit(false, 8<<30); mem != 4<<30 {
		t.Fatalf("limit with a percentage: %d", mem)
	}
}

func TestJobMemoryLowersTheCapOnly(t *testing.T) {
	for _, tc := range []struct{ machine, job, want uint64 }{
		{4 << 30, 0, 4 << 30}, {4 << 30, 1 << 30, 1 << 30}, {4 << 30, 4 << 30, 4 << 30}, {4 << 30, 8 << 30, 4 << 30},
	} {
		if got := jobMemory(tc.machine, tc.job); got != tc.want {
			t.Errorf("jobMemory(%d, %d) = %d, want %d", tc.machine, tc.job, got, tc.want)
		}
	}
}

func TestAllowRootIsBoundToThisRunner(t *testing.T) {
	for name, a := range map[string]*allowRoot{
		"another scope":        {ScopeIDs: []string{"10000000-0000-4000-8000-000000000009"}, Environments: []string{"prod"}},
		"another environment":  {ScopeIDs: []string{execScope}, Environments: []string{"staging"}},
		"no scope":             {Environments: []string{"prod"}},
		"no environment":       {ScopeIDs: []string{execScope}},
		"empty object":         {},
		"scope in environment": {ScopeIDs: []string{"prod"}, Environments: []string{execScope}},
	} {
		err := execBase(executionConfig{AllowRoot: a}).validate()
		if err == nil || !strings.Contains(err.Error(), "copied configuration") {
			t.Errorf("%s: got %v, want the copied-configuration refusal", name, err)
		}
	}
	both := &allowRoot{ScopeIDs: []string{"10000000-0000-4000-8000-000000000009", execScope}, Environments: []string{"dev", "prod"}}
	if err := execBase(executionConfig{AllowRoot: both}).validate(); err != nil {
		t.Fatalf("several entries including this runner's: %v", err)
	}
}

func TestAllowRootJobsAndWorkingDirectory(t *testing.T) {
	valid := func() *allowRoot {
		return &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}
	}
	for name, edit := range map[string]func(a *allowRoot){
		"job id not a UUID":    func(a *allowRoot) { a.JobIDs = []string{"not-a-uuid"} },
		"nil UUID":             func(a *allowRoot) { a.JobIDs = []string{"00000000-0000-0000-0000-000000000000"} },
		"upper case UUID":      func(a *allowRoot) { a.JobIDs = []string{strings.ToUpper(execJob)} },
		"second one bad":       func(a *allowRoot) { a.JobIDs = []string{execJob, "x"} },
		"relative working dir": func(a *allowRoot) { a.WorkingDir = "root" },
		"working dir /":        func(a *allowRoot) { a.WorkingDir = "/" },
		"unclean working dir":  func(a *allowRoot) { a.WorkingDir = "/root/../etc" },
		"too many job ids":     func(a *allowRoot) { a.JobIDs = make([]string, maxAllowRootJobs+1); fill(a.JobIDs) },
	} {
		a := valid()
		edit(a)
		if err := execBase(executionConfig{AllowRoot: a}).validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	a := valid()
	a.JobIDs, a.WorkingDir = []string{execJob}, "/srv/root"
	if err := execBase(executionConfig{AllowRoot: a}).validate(); err != nil {
		t.Fatal(err)
	}
	if !a.jobAllowed(execJob) || a.jobAllowed("10000000-0000-4000-8000-0000000000a9") {
		t.Fatal("a set job_ids narrows the opt-in")
	}
	if !valid().jobAllowed(execJob) {
		t.Fatal("empty job_ids means any job of the scope")
	}
	a = valid()
	a.JobIDs = make([]string, maxAllowRootJobs)
	fill(a.JobIDs)
	if err := execBase(executionConfig{AllowRoot: a}).validate(); err != nil {
		t.Fatalf("exactly %d job ids: %v", maxAllowRootJobs, err)
	}
}

func fill(ids []string) {
	for i := range ids {
		ids[i] = "10000000-0000-4000-8000-" + strings.Repeat("0", 12-len(itoa(i+1))) + itoa(i+1)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestRootCatalogEntriesNeedAllowRoot(t *testing.T) {
	without := execBase(executionConfig{})
	without.Tasks = []task{rootCatalogEntry(0, 0)}
	if err := without.validate(); err == nil || !strings.Contains(err.Error(), "allow_root") {
		t.Fatalf("uid 0 without allow_root: %v", err)
	}
	with := execBase(executionConfig{AllowRoot: &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}})
	with.Tasks = []task{rootCatalogEntry(0, 0)}
	if err := with.validate(); err != nil {
		t.Fatalf("uid 0 with allow_root: %v", err)
	}
	if !with.Tasks[0].root() || with.Tasks[0].UID != 0 {
		t.Fatal("a uid 0 entry is a root entry")
	}
	for _, ids := range [][2]uint32{{0, 5}, {5, 0}} {
		bad := execBase(fullExecution())
		bad.Tasks = []task{rootCatalogEntry(ids[0], ids[1])}
		if err := bad.validate(); err == nil {
			t.Errorf("uid %d gid %d accepted: root needs both 0", ids[0], ids[1])
		}
	}
	plain := execBase(executionConfig{})
	plain.Tasks = []task{rootCatalogEntry(65534, 65534)}
	if err := plain.validate(); err != nil {
		t.Fatalf("a non-root entry needs no opt-in: %v", err)
	}
	// An entry's timeout is bounded by the machine's own maximum run.
	long := execBase(executionConfig{MaxRunSeconds: 600})
	long.Tasks = []task{rootCatalogEntry(65534, 65534)}
	long.Tasks[0].TimeoutSeconds = 601
	if err := long.validate(); err == nil || !strings.Contains(err.Error(), "max_run_seconds") {
		t.Fatalf("timeout above max_run_seconds: %v", err)
	}
}

func TestExecutionConfigIsStrictJSON(t *testing.T) {
	var cfg config
	err := decodeJSON(strings.NewReader(`{"execution":{"managed_scripts":true,"interpreters":{"bash":"/usr/bin/bash"},"extra":1}}`), &cfg)
	if err == nil {
		t.Fatal("an unknown execution member must be refused")
	}
	if err := decodeJSON(strings.NewReader(`{"execution":{"accounts":[{"name":"a","uid":1,"gid":1,"working_directory":"/srv","uid0":true}]}}`), &cfg); err == nil {
		t.Fatal("an unknown account member must be refused")
	}
	if err := decodeJSON(strings.NewReader(`{"execution":{"managed_scripts":true,"capture_script_output":true,"allow_root":{"scope_ids":["a"],"environments":["b"],"job_ids":[]}}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.Execution.CaptureScriptOutput || cfg.Execution.AllowRoot == nil {
		t.Fatalf("decoded %+v", cfg.Execution)
	}
}

// L2: an account must not be able to write where a write gives root: system trees, the runner's configuration and
// state, the interpreters, and the working directories and executables of root tasks; not at, under or above them.
func TestAccountPathsCoveringRootOwnedTreesAreRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(c *config, a *account)
	}{
		{"/etc", func(_ *config, a *account) { a.ReadWritePaths = []string{"/etc"} }},
		{"runner configuration directory", func(_ *config, a *account) { a.ReadWritePaths = []string{"/etc/webkit-runner"} }},
		{"a file of /etc", func(_ *config, a *account) { a.ReadWritePaths = []string{"/etc/cron.d"} }},
		{"/usr/local/bin", func(_ *config, a *account) { a.ReadWritePaths = []string{"/usr/local/bin"} }},
		{"/usr", func(_ *config, a *account) { a.ReadWritePaths = []string{"/usr"} }},
		{"/boot", func(_ *config, a *account) { a.WorkingDir = "/boot/x" }},
		{"/run/webkit-runner", func(_ *config, a *account) { a.ReadWritePaths = []string{"/run/webkit-runner"} }},
		{"/run itself", func(_ *config, a *account) { a.ReadWritePaths = []string{"/run"} }},
		{"/run/systemd", func(_ *config, a *account) { a.ReadWritePaths = []string{"/run/systemd/journal"} }},
		{"/run/dbus", func(_ *config, a *account) { a.ReadWritePaths = []string{"/run/dbus"} }},
		{"the launcher socket", func(_ *config, a *account) { a.ReadWritePaths = []string{"/run/cronhub-task-launcher.sock"} }},
		{"/var/lib/dpkg", func(_ *config, a *account) { a.ReadWritePaths = []string{"/var/lib/dpkg/info"} }},
		{"/var/spool/cron", func(_ *config, a *account) { a.ReadWritePaths = []string{"/var/spool/cron"} }},
		{"default state directory", func(_ *config, a *account) { a.ReadWritePaths = []string{"/var/lib/webkit-runner"} }},
		{"above the state directory", func(_ *config, a *account) { a.ReadWritePaths = []string{"/var/lib"} }},
		{"/var", func(_ *config, a *account) { a.ReadWritePaths = []string{"/var"} }},
		{"a custom state directory", func(c *config, a *account) { c.StateDir = "/srv/runner"; a.ReadWritePaths = []string{"/srv"} }},
		{"under a custom state directory", func(c *config, a *account) {
			c.StateDir = "/srv/runner"
			a.ReadWritePaths = []string{"/srv/runner/scripts"}
		}},
		{"an interpreter", func(c *config, a *account) {
			c.Execution.Interpreters = map[string]string{"python3": "/opt/py/bin/python3"}
			a.ReadWritePaths = []string{"/opt/py"}
		}},
		{"the root working directory", func(c *config, a *account) {
			c.Execution.AllowRoot.WorkingDir = "/srv/rootwork"
			a.ReadWritePaths = []string{"/srv/rootwork/in"}
		}},
		{"above the root working directory", func(c *config, a *account) {
			c.Execution.AllowRoot.WorkingDir = "/srv/rootwork"
			a.WorkingDir = "/srv"
		}},
		{"a root catalog working directory", func(c *config, a *account) {
			e := rootCatalogEntry(0, 0)
			e.WorkingDir = "/opt/restart"
			c.Tasks = []task{e}
			a.ReadWritePaths = []string{"/opt/restart"}
		}},
		{"a root catalog executable", func(c *config, a *account) {
			e := rootCatalogEntry(0, 0)
			e.Executable = "/opt/tools/restart"
			c.Tasks = []task{e}
			a.ReadWritePaths = []string{"/opt/tools"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := execBase(fullExecution())
			a := &cfg.Execution.Accounts[0]
			tc.edit(cfg, a)
			err := cfg.validate()
			if err == nil || !strings.Contains(err.Error(), "only root may write") {
				t.Fatalf("got %v, want the root-owned-path refusal", err)
			}
		})
	}
	// Neighbours of protected paths, and a non-root catalog entry's paths, are fine.
	cfg := execBase(fullExecution())
	cfg.Execution.Accounts[0].ReadWritePaths = []string{"/var/lib/backup2", "/srv/data", "/opt/app", "/etcetera", "/usrdata", "/var/spool/backup", "/run/myapp"}
	plain := rootCatalogEntry(65534, 65534)
	plain.WorkingDir, plain.Executable = "/srv/data", "/srv/data/tool"
	cfg.Tasks = []task{plain}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	// A root catalog entry in "/" does not make every path a root path.
	cfg.Tasks = []task{rootCatalogEntry(0, 0)}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
}

type fakeDir struct {
	uid, gid uint32
	mode     fs.FileMode
}

func (d fakeDir) Name() string       { return "d" }
func (d fakeDir) Size() int64        { return 0 }
func (d fakeDir) Mode() fs.FileMode  { return d.mode }
func (d fakeDir) ModTime() time.Time { return time.Time{} }
func (d fakeDir) IsDir() bool        { return d.mode.IsDir() }
func (d fakeDir) Sys() any           { return &syscall.Stat_t{Uid: d.uid, Gid: d.gid} }

func dir(uid uint32, perm fs.FileMode) fakeDir { return fakeDir{uid: uid, mode: fs.ModeDir | perm} }

var missing = fakeDir{} // lstat answers ErrNotExist

const (
	fakeGroups = "root:x:0:\nadm:x:4:syslog,logs\nshadow:x:42:\nsudo:x:27:admin1\ndocker:x:998:dev\n" +
		"systemd-journal:x:101:\nstaff:x:50:staffer\nadmin:x:116:olduser\nbackup:x:1901:\netl:x:1951:\nmalformed line\n"
	fakePasswd = "root:x:0:0::/root:/bin/bash\nbackup:x:1901:1901::/var/lib/backup:/usr/sbin/nologin\n" +
		"dev:x:1960:1960::/home/dev:/bin/bash\nsecure:x:1970:42::/nonexistent:/usr/sbin/nologin\n" +
		"logs:x:1980:1980::/nonexistent:/usr/sbin/nologin\nstaffer:x:1985:1985::/nonexistent:/usr/sbin/nologin\n" +
		"olduser:x:1986:1986::/nonexistent:/usr/sbin/nologin\n"
)

// fakeHostOS is a host with the account databases above, the given /etc/os-release, and a tree in which every
// directory is root-owned 0755 unless dirs says otherwise; links maps a path to what it resolves to.
func fakeHostOS(osRelease string, dirs map[string]fakeDir, links map[string]string) hostView {
	return hostView{
		readFile: func(path string) ([]byte, error) {
			switch path {
			case "/etc/group":
				return []byte(fakeGroups), nil
			case "/etc/passwd":
				return []byte(fakePasswd), nil
			case "/etc/os-release":
				return []byte(osRelease), nil
			}
			return nil, fs.ErrNotExist
		},
		lstat: func(path string) (fs.FileInfo, error) {
			if d, ok := dirs[path]; ok {
				if d == missing {
					return nil, fs.ErrNotExist
				}
				return d, nil
			}
			return dir(0, 0o755), nil
		},
		readlink: func(path string) (string, error) {
			if to, ok := links[path]; ok {
				return to, nil
			}
			return "", fs.ErrInvalid
		},
		// Like filepath.EvalSymlinks: links are followed until the path no longer changes.
		resolve: func(path string) (string, error) {
			for range 40 {
				if d, ok := dirs[path]; ok && d == missing {
					return "", fs.ErrNotExist
				}
				next := path
				for from, to := range links {
					if path == from {
						next = to
					} else if rest, ok := strings.CutPrefix(path, from+"/"); ok {
						next = to + "/" + rest
					}
				}
				if next == path {
					return path, nil
				}
				path = next
			}
			return "", fs.ErrInvalid
		},
	}
}

func fakeHost(dirs map[string]fakeDir, links map[string]string) hostView {
	return fakeHostOS("ID=debian\n", dirs, links)
}

// accountRefusal runs the runner's host check on one account and returns why it was disabled ("" when it was not).
func accountRefusal(t *testing.T, h hostView, a account) (string, []string) {
	t.Helper()
	if a.WorkingDir == "" {
		a.WorkingDir = "/srv/x"
	}
	cfg := execBase(executionConfig{ManagedScripts: true, Accounts: []account{a}})
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	refused, warnings := cfg.checkHost(h)
	return refused.accounts[a.Name], warnings
}

func TestAccountGroupsAreChecked(t *testing.T) {
	for _, tc := range []struct {
		name    string
		account account
		refuse  string
	}{
		{"primary group docker", account{Name: "backup", UID: 1901, GID: 998}, "group docker"},
		{"primary group adm", account{Name: "backup", UID: 1901, GID: 4}, "group adm"},
		{"primary group systemd-journal", account{Name: "backup", UID: 1901, GID: 101}, "group systemd-journal"},
		{"primary group shadow", account{Name: "backup", UID: 1901, GID: 42}, "group shadow"},
		{"member of docker by the passwd name of its uid", account{Name: "devtasks", UID: 1960, GID: 1960}, "group docker"},
		{"member of sudo by its configured name", account{Name: "admin1", UID: 1990, GID: 1990}, "group sudo"},
		{"passwd primary group shadow", account{Name: "secure", UID: 1970, GID: 1970}, "group shadow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			why, _ := accountRefusal(t, fakeHost(nil, nil), tc.account)
			if !strings.Contains(why, tc.refuse) {
				t.Fatalf("refusal %q, want one naming %q", why, tc.refuse)
			}
		})
	}
	// A log-reading supplementary group is a warning only; a plain account passes silently; one refused account does
	// not disable another.
	cfg := execBase(executionConfig{ManagedScripts: true, Accounts: []account{
		{Name: "logs", UID: 1980, GID: 1980, WorkingDir: "/srv/logs"}, backupAccount(), {Name: "devtasks", UID: 1960, GID: 1960, WorkingDir: "/srv/dev"},
	}})
	refused, warnings := cfg.checkHost(fakeHost(nil, nil))
	if len(refused.accounts) != 1 || refused.accounts["devtasks"] == "" {
		t.Fatalf("refused %v", refused.accounts)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "group adm") || !strings.Contains(warnings[0], `"logs"`) {
		t.Fatalf("warnings %v", warnings)
	}
	// A non-root catalog entry's gid is checked too and disables that entry only; a root one is not an account.
	cat := execBase(executionConfig{AllowRoot: &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}})
	bad, good := rootCatalogEntry(1901, 998), rootCatalogEntry(1901, 1901)
	bad.ID, good.ID = "bad", "good"
	cat.Tasks = []task{rootCatalogEntry(0, 0), bad, good}
	refused, _ = cat.checkHost(fakeHost(nil, nil))
	if _, ok := refused.entry(bad.key()); !ok || len(refused.catalog) != 1 || refused.rootDir != "" {
		t.Fatalf("catalog refusals %v root %q", refused.catalog, refused.rootDir)
	}
	// The databases cannot be read: the accounts and non-root entries are disabled, never assumed clean; root stays.
	h := fakeHost(nil, nil)
	h.readFile = func(string) ([]byte, error) { return nil, fs.ErrPermission }
	cat.Execution.Accounts = []account{backupAccount()}
	refused, _ = cat.checkHost(h)
	if !strings.Contains(refused.accounts["backup"], "/etc/group") || len(refused.catalog) != 2 || refused.rootDir != "" {
		t.Fatalf("unreadable /etc/group: %v %v %q", refused.accounts, refused.catalog, refused.rootDir)
	}
}

// staff and admin give root on some hosts only: refused there, a warning elsewhere.
func TestHostDependentGroups(t *testing.T) {
	staffer := account{Name: "staffer", UID: 1985, GID: 1985}
	olduser := account{Name: "olduser", UID: 1986, GID: 1986}
	// staff, /usr/local not group-writable (modern Debian, every other distribution): warning.
	why, w := accountRefusal(t, fakeHost(nil, nil), staffer)
	if why != "" || len(w) != 1 || !strings.Contains(w[0], "group staff") {
		t.Fatalf("staff, safe /usr/local: refused %q warnings %v", why, w)
	}
	// staff, /usr/local/bin root:staff 2775 (old Debian): refused.
	staffDirs := map[string]fakeDir{"/usr/local/bin": {uid: 0, gid: 50, mode: fs.ModeDir | fs.ModeSetgid | 0o775}}
	if why, _ := accountRefusal(t, fakeHost(staffDirs, nil), staffer); !strings.Contains(why, "group staff") {
		t.Fatalf("staff, group-writable /usr/local/bin: %q", why)
	}
	// Group-writable by another group: staff stays a warning.
	otherDirs := map[string]fakeDir{"/usr/local": {uid: 0, gid: 7, mode: fs.ModeDir | 0o775}}
	if why, _ := accountRefusal(t, fakeHost(otherDirs, nil), staffer); why != "" {
		t.Fatalf("staff, /usr/local writable by another group: %q", why)
	}
	// admin: refused on Ubuntu (and derivatives), a warning elsewhere.
	for _, osr := range []string{"ID=ubuntu\n", "ID=linuxmint\nID_LIKE=\"ubuntu debian\"\n"} {
		if why, _ := accountRefusal(t, fakeHostOS(osr, nil, nil), olduser); !strings.Contains(why, "group admin") {
			t.Fatalf("admin on %q: %q", osr, why)
		}
	}
	for _, osr := range []string{"ID=debian\n", "ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n", ""} {
		if why, w := accountRefusal(t, fakeHostOS(osr, nil, nil), olduser); why != "" || len(w) != 1 || !strings.Contains(w[0], "group admin") {
			t.Fatalf("admin on %q: refused %q warnings %v", osr, why, w)
		}
	}
}

// systemd follows links in ReadWritePaths=, so the checks apply to where a path resolves; /run/<app> is a warning.
func TestAccountPathsAreCheckedWhereTheyResolve(t *testing.T) {
	a := backupAccount()
	a.ReadWritePaths = []string{"/srv/out"}
	for target, want := range map[string]string{"/etc/cron.d": "/etc", "/var/lib/webkit-runner/scripts": "/var/lib/webkit-runner",
		"/home/alice": "cannot see", "/run/webkit-runner": "/run/webkit-runner"} {
		why, _ := accountRefusal(t, fakeHost(nil, map[string]string{"/srv/out": target}), a)
		if !strings.Contains(why, want) || !strings.Contains(why, "/srv/out resolves to") {
			t.Errorf("link to %s: %q, want %q", target, why, want)
		}
	}
	// A missing path is left to the unit.
	if why, _ := accountRefusal(t, fakeHost(map[string]fakeDir{"/srv/out": missing}, nil), a); why != "" {
		t.Fatalf("missing path: %q", why)
	}
	a.ReadWritePaths = []string{"/run/myapp"}
	why, w := accountRefusal(t, fakeHost(nil, nil), a)
	if why != "" || len(w) != 1 || !strings.Contains(w[0], "/run/myapp") {
		t.Fatalf("/run/myapp: refused %q warnings %v", why, w)
	}
}

func TestRootWorkingDirectoryWritableByNonRootIsRefused(t *testing.T) {
	withRoot := func(d string) *config {
		return execBase(executionConfig{AllowRoot: &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}, WorkingDir: d}})
	}
	link := fakeDir{mode: fs.ModeSymlink | 0o777}
	for _, tc := range []struct {
		name  string
		dir   string
		dirs  map[string]fakeDir
		links map[string]string
		match string
	}{
		{"world-writable", "/srv/rootwork", map[string]fakeDir{"/srv/rootwork": dir(0, 0o777)}, nil, "writable by a non-root user"},
		{"sticky and world-writable", "/srv/rootwork", map[string]fakeDir{"/srv/rootwork": dir(0, 0o777|fs.ModeSticky)}, nil, "writable"},
		{"group-writable", "/srv/rootwork", map[string]fakeDir{"/srv/rootwork": dir(0, 0o775)}, nil, "writable"},
		{"owned by a user", "/srv/rootwork", map[string]fakeDir{"/srv/rootwork": dir(1000, 0o755)}, nil, "owner uid 1000"},
		{"a parent owned by a user", "/srv/a/rootwork", map[string]fakeDir{"/srv/a": dir(1000, 0o755)}, nil, "through /srv/a"},
		{"a writable parent", "/srv/a/rootwork", map[string]fakeDir{"/srv": dir(0, 0o1777)}, nil, "through /srv "},
		{"a link to a writable directory", "/srv/rootwork", map[string]fakeDir{"/srv/rootwork": link, "/var/tmp/w": dir(0, 0o1777)},
			map[string]string{"/srv/rootwork": "/var/tmp/w"}, "through /var/tmp/w"},
		// The review's case: a safe target, but the link lives in a user-owned directory, so the user can repoint it.
		{"a link in a user-owned directory", "/opt/app/work", map[string]fakeDir{"/opt/app": dir(1001, 0o755), "/opt/app/work": link},
			map[string]string{"/opt/app/work": "/var/lib/rootwork"}, "through /opt/app "},
		{"missing", "/srv/missing", map[string]fakeDir{"/srv/missing": missing}, nil, "cannot be checked"},
		{"under /home", "/home/alice/jobs", nil, nil, "home directory"},
		{"under /run/user", "/run/user/1000", nil, nil, "home directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := withRoot(tc.dir)
			if err := cfg.validate(); err != nil {
				t.Fatal(err)
			}
			refused, _ := cfg.checkHost(fakeHost(tc.dirs, tc.links))
			if !strings.Contains(refused.rootDir, tc.match) || !strings.Contains(refused.rootDir, "root working directory") {
				t.Fatalf("got %q, want a refusal mentioning %q", refused.rootDir, tc.match)
			}
		})
	}
	// A link in root-owned directories to a root-owned directory is fine.
	if refused, _ := withRoot("/opt/app/work").checkHost(fakeHost(map[string]fakeDir{"/opt/app/work": link},
		map[string]string{"/opt/app/work": "/var/lib/rootwork"})); refused.rootDir != "" {
		t.Fatalf("safe link: %q", refused.rootDir)
	}
	// The same check covers root catalog entries, and disables that entry only.
	cat := withRoot("")
	e := rootCatalogEntry(0, 0)
	e.WorkingDir = "/opt/restart"
	cat.Tasks = []task{e}
	refused, _ := cat.checkHost(fakeHost(map[string]fakeDir{"/opt/restart": dir(0, 0o777)}, nil))
	if why, ok := refused.entry(e.key()); !ok || !strings.Contains(why, "/opt/restart") || refused.rootDir != "" {
		t.Fatalf("root catalog working directory: %v %q", refused.catalog, refused.rootDir)
	}
	// Root-owned and not writable by others: accepted. /root itself is not checked (ProtectHome hides it).
	for _, d := range []string{"/srv/rootwork", "", "/root/jobs"} {
		if refused, _ := withRoot(d).checkHost(fakeHost(map[string]fakeDir{"/root": dir(1000, 0o777)}, nil)); refused.rootDir != "" {
			t.Fatalf("%q: %q", d, refused.rootDir)
		}
	}
}

// The runner's `run` path goes through systemHost (prepareRunConfig): swapping it must change what is disabled.
func TestRunConfigUsesTheHostChecks(t *testing.T) {
	saved := systemHost
	t.Cleanup(func() { systemHost = saved })
	systemHost = fakeHost(map[string]fakeDir{"/srv/rootwork": dir(0, 0o777)}, nil)
	cfg := execBase(fullExecution())
	cfg.Execution.AllowRoot.WorkingDir = "/srv/rootwork"
	cfg.Execution.Accounts = append(cfg.Execution.Accounts, account{Name: "devtasks", UID: 1960, GID: 1960, WorkingDir: "/srv/dev"})
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	got := prepareRunConfig(*cfg)
	if _, ok := got.refused.account("devtasks"); !ok || got.refused.rootDir == "" {
		t.Fatalf("prepareRunConfig did not apply the host checks: %+v", got.refused)
	}
	if _, ok := got.refused.account("backup"); ok {
		t.Fatal("a clean account was disabled")
	}
	// validate alone (drain, enroll, setup) never consults the host.
	systemHost = hostView{}
	if err := execBase(fullExecution()).validate(); err != nil {
		t.Fatal(err)
	}
}
