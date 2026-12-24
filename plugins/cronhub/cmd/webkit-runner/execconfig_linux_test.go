package main

import (
	"strings"
	"testing"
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
	var e executionConfig
	if mem, tasks := e.limit(false); mem != 1<<30 || tasks != 256 {
		t.Fatalf("non-root defaults: %d %d", mem, tasks)
	}
	if mem, tasks := e.limit(true); mem != 4<<30 || tasks != 1024 {
		t.Fatalf("root defaults: %d %d", mem, tasks)
	}
	e = executionConfig{Limits: unitLimits{NonRoot: unitLimit{MemoryMax: "512M", TasksMax: 32}, Root: unitLimit{MemoryMax: "8G", TasksMax: 2048}}}
	if mem, tasks := e.limit(false); mem != 512<<20 || tasks != 32 {
		t.Fatalf("non-root override: %d %d", mem, tasks)
	}
	if mem, tasks := e.limit(true); mem != 8<<30 || tasks != 2048 {
		t.Fatalf("root override: %d %d", mem, tasks)
	}
	// One field overridden keeps the default of the other.
	e = executionConfig{Limits: unitLimits{NonRoot: unitLimit{TasksMax: 10}, Root: unitLimit{MemoryMax: "2G"}}}
	if mem, tasks := e.limit(false); mem != 1<<30 || tasks != 10 {
		t.Fatalf("partial non-root: %d %d", mem, tasks)
	}
	if mem, tasks := e.limit(true); mem != 2<<30 || tasks != 1024 {
		t.Fatalf("partial root: %d %d", mem, tasks)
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
