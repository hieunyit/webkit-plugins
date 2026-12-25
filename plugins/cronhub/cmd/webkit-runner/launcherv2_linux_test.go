package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Catalog entries through the task launcher (runner-privilege.md 2.1, Phase 1 sub-PR 1): launcher/2, helper pinning,
// the catalog_exec model, the advertisement, and the Central and Local routing.

const pinnedAttempt = "10000000-0000-4000-8000-0000000000d1"

// catalogEntryReport is a non-root entry with its own writable path.
func catalogEntryReport() task {
	return task{ID: "report", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/true", Args: []string{"-x"},
		WorkingDir: "/srv/report", UID: 2001, GID: 2001, TimeoutSeconds: 600, ReadWritePaths: []string{"/var/lib/report"}}
}

func catalogEntryRoot() task {
	return task{ID: "rootfix", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/true", WorkingDir: "/srv/rootfix",
		TimeoutSeconds: 600}
}

// newCatalogLauncherFixture is a launcher over a catalog-only machine (no managed_scripts, no allow_root) with the
// report entry, unless edit changes the configuration. Executables are trusted unless a test says otherwise.
func newCatalogLauncherFixture(t *testing.T, edit func(c *config)) *launcherFixture {
	t.Helper()
	f := newLauncherFixture(t, executionConfig{CatalogExec: catalogExecLauncher})
	f.setConfig(func(c *config) {
		c.Tasks = []task{catalogEntryReport()}
		if edit != nil {
			edit(c)
		}
	})
	f.l.trust = func(p string) (string, error) { return p, nil }
	if err := f.cfg.validate(); err != nil {
		t.Fatalf("fixture configuration: %v", err)
	}
	return f
}

func withRootEntry(c *config) {
	c.Execution.AllowRoot = &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}
	c.Tasks = append(c.Tasks, catalogEntryRoot())
}

// lcatalog is a launcher/2 catalog start; job may be empty (the member is then left out).
func lcatalog(attempt string, k taskKey, job string, deadline int) string {
	key, _ := json.Marshal(k)
	jobMember := ""
	if job != "" {
		jobMember = fmt.Sprintf(`,"job_id":%q`, job)
	}
	return fmt.Sprintf(`{"v":2,"op":"start","attempt_id":%q,"kind":"catalog","task":%s%s,"deadline_seconds":%d}`, attempt, key, jobMember, deadline)
}

func TestLauncherV2NonRootCatalogUnitComesFromTheConfiguration(t *testing.T) {
	f := newCatalogLauncherFixture(t, nil)
	reply := f.do(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600))
	if !reply.OK || reply.V != launcherSchemaV2 {
		t.Fatalf("reply %+v", reply)
	}
	props := f.units.properties(t, launcherAttempt)
	wantArgs := []string{launcherHelper, "task-exec", "--attempt", launcherAttempt, "--uid", "2001", "--gid", "2001",
		"--config", f.l.configPath, "--task-id", "report", "--task-version", "1", "--policy-id", "p", "--policy-version", "1"}
	if got := execArgs(t, props); !reflect.DeepEqual(got, wantArgs) {
		t.Fatalf("ExecStart %q, want %q", got, wantArgs)
	}
	// The unit itself starts as root (the helper drops to the entry's uid from its arguments): no User= or Group=.
	for _, name := range []string{"User", "Group", "MemorySwapMax", "WorkingDirectory", "Environment"} {
		if _, ok := props[name]; ok {
			t.Fatalf("%s must not be set: %v", name, props[name])
		}
	}
	if got := props["MemoryMax"].Value; got != defaultMemoryOf16GiB {
		t.Fatalf("MemoryMax %v, want 80%% of the RAM %d", got, defaultMemoryOf16GiB)
	}
	if got := props["TasksMax"].Value; got != uint64(defaultNonRootTasks) {
		t.Fatalf("TasksMax %v", got)
	}
	if got := props["ReadWritePaths"].Value; !reflect.DeepEqual(got, stringList([]string{"/var/lib/report"})) {
		t.Fatalf("ReadWritePaths %v", got)
	}
	if got := props["CapabilityBoundingSet"].Value; got != uint64(1)<<capSetuid|uint64(1)<<capSetgid|uint64(1)<<capWakeAlarm {
		t.Fatalf("CapabilityBoundingSet %v", got)
	}
	for _, hiding := range busHidingProperties() {
		if got, ok := props[hiding.Name]; !ok || !reflect.DeepEqual(got, hiding.Value) {
			t.Fatalf("bus hiding %s: %v", hiding.Name, got)
		}
	}
	if got := props["RuntimeMaxUSec"].Value; got != uint64(660*time.Second/time.Microsecond) {
		t.Fatalf("RuntimeMaxUSec %v", got)
	}
	// An entry without read_write_paths gets no ReadWritePaths= at all (no write access beyond the profile).
	g := newCatalogLauncherFixture(t, func(c *config) { c.Tasks[0].ReadWritePaths = nil })
	g.wantStarted(lcatalog(launcherAttempt, catalogEntryReport().key(), execJob, 600))
	if _, ok := g.units.properties(t, launcherAttempt)["ReadWritePaths"]; ok {
		t.Fatal("ReadWritePaths without read_write_paths")
	}
}

func TestLauncherV2RootCatalogUnitComesFromTheConfiguration(t *testing.T) {
	f := newCatalogLauncherFixture(t, withRootEntry)
	f.wantStarted(lcatalog(launcherAttempt, catalogEntryRoot().key(), execJob, 600))
	props := f.units.properties(t, launcherAttempt)
	wantArgs := []string{launcherHelper, "task-exec", "--attempt", launcherAttempt, "--uid", "0", "--gid", "0",
		"--config", f.l.configPath, "--task-id", "rootfix", "--task-version", "1", "--policy-id", "p", "--policy-version", "1"}
	if got := execArgs(t, props); !reflect.DeepEqual(got, wantArgs) {
		t.Fatalf("ExecStart %q", got)
	}
	for _, name := range []string{"User", "Group", "MemorySwapMax", "CapabilityBoundingSet", "ReadWritePaths", "InaccessiblePaths", "TemporaryFileSystem", "BindReadOnlyPaths", "ProtectSystem"} {
		if _, ok := props[name]; ok {
			t.Fatalf("a root unit must not have %s", name)
		}
	}
	if got := props["MemoryMax"].Value; got != defaultMemoryOf16GiB {
		t.Fatalf("MemoryMax %v", got)
	}
	if got := props["TasksMax"].Value; got != uint64(defaultRootTasks) {
		t.Fatalf("TasksMax %v", got)
	}
	// The machine's fixed cap applies to catalog units too.
	g := newCatalogLauncherFixture(t, func(c *config) {
		withRootEntry(c)
		c.Execution.Limits = unitLimits{NonRoot: unitLimit{MemoryMax: "2G"}, Root: unitLimit{MemoryMax: "3G", TasksMax: 77}}
	})
	g.wantStarted(lcatalog(launcherAttempt, catalogEntryRoot().key(), execJob, 600))
	if got := g.units.properties(t, launcherAttempt); got["MemoryMax"].Value != uint64(3<<30) || got["TasksMax"].Value != uint64(77) {
		t.Fatalf("root limits %v %v", got["MemoryMax"], got["TasksMax"])
	}
	g.wantStarted(lcatalog("10000000-0000-4000-8000-0000000000b2", catalogEntryReport().key(), "", 600))
	if got := g.units.properties(t, "10000000-0000-4000-8000-0000000000b2"); got["MemoryMax"].Value != uint64(2<<30) {
		t.Fatalf("non-root limit %v", got["MemoryMax"])
	}
}

func TestLauncherV2RequestSchemaIsStrict(t *testing.T) {
	key := catalogEntryReport().key()
	good := lcatalog(launcherAttempt, key, "", 600)
	with := func(extra string) string { return strings.TrimSuffix(good, "}") + extra + "}" }
	taskWith := func(raw string) string {
		return fmt.Sprintf(`{"v":2,"op":"start","attempt_id":%q,"kind":"catalog","task":%s,"deadline_seconds":600}`, launcherAttempt, raw)
	}
	cases := []struct{ name, raw, code string }{
		{"executable member", with(`,"executable":"/bin/sh"`), launcherErrMalformed},
		{"args member", with(`,"args":["-c","id"]`), launcherErrMalformed},
		{"uid member", with(`,"uid":0`), launcherErrMalformed},
		{"working directory member", with(`,"working_directory":"/"`), launcherErrMalformed},
		{"read_write_paths member", with(`,"read_write_paths":["/etc"]`), launcherErrMalformed},
		{"env member", with(`,"env":["LD_PRELOAD=/x.so"]`), launcherErrMalformed},
		{"unknown member in the task", taskWith(`{"task_id":"report","task_version":"1","policy_id":"p","policy_version":"1","executable":"/bin/sh"}`), launcherErrMalformed},
		{"task member in another case", taskWith(`{"Task_id":"report","task_version":"1","policy_id":"p","policy_version":"1"}`), launcherErrMalformed},
		{"duplicate task member", taskWith(`{"task_id":"other","task_id":"report","task_version":"1","policy_id":"p","policy_version":"1"}`), launcherErrMalformed},
		{"task null", taskWith(`null`), launcherErrMalformed},
		{"task a string", taskWith(`"report"`), launcherErrMalformed},
		{"task with a missing part", taskWith(`{"task_id":"report","task_version":"1","policy_id":"p"}`), launcherErrBadRequest},
		{"task id that reads as a flag", taskWith(`{"task_id":"-x","task_version":"1","policy_id":"p","policy_version":"1"}`), launcherErrBadRequest},
		{"task id with a space", taskWith(`{"task_id":"a b","task_version":"1","policy_id":"p","policy_version":"1"}`), launcherErrBadRequest},
		{"catalog without a task", fmt.Sprintf(`{"v":2,"op":"start","attempt_id":%q,"kind":"catalog","job_id":%q,"account":"root","deadline_seconds":600}`, launcherAttempt, execJob), launcherErrBadRequest},
		{"catalog with an account", with(`,"account":"root"`), launcherErrBadRequest},
		{"catalog with a memory limit", with(`,"memory_max":1073741824`), launcherErrBadRequest},
		{"catalog with a bad job", lcatalog(launcherAttempt, key, "x", 600), launcherErrBadRequest},
		{"catalog with a bad attempt", lcatalog("x.service", key, "", 600), launcherErrBadRequest},
		{"script with a task", fmt.Sprintf(`{"v":2,"op":"start","attempt_id":%q,"kind":"script","job_id":%q,"account":"root","deadline_seconds":600,"task":{"task_id":"report","task_version":"1","policy_id":"p","policy_version":"1"}}`, launcherAttempt, execJob), launcherErrBadRequest},
		{"launcher/1 with a task", strings.Replace(good, `"v":2`, `"v":1`, 1), launcherErrMalformed},
		{"stop with a task", fmt.Sprintf(`{"v":2,"op":"stop","attempt_id":%q,"task":{"task_id":"report","task_version":"1","policy_id":"p","policy_version":"1"}}`, launcherAttempt), launcherErrBadRequest},
		{"list with a task", `{"v":2,"op":"list","task":{"task_id":"report","task_version":"1","policy_id":"p","policy_version":"1"}}`, launcherErrBadRequest},
		{"features with a task", `{"v":2,"op":"features","task":{"task_id":"report","task_version":"1","policy_id":"p","policy_version":"1"}}`, launcherErrBadRequest},
		{"version 3", strings.Replace(good, `"v":2`, `"v":3`, 1), launcherErrVersion},
		{"deadline too short", lcatalog(launcherAttempt, key, "", 59), launcherErrDeadline},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCatalogLauncherFixture(t, nil)
			f.wantRefused(tc.raw, tc.code)
		})
	}
	// The other operations take launcher/2 as they are, and answer in it.
	f := newCatalogLauncherFixture(t, nil)
	if reply := f.do(`{"v":2,"op":"features"}`); !reply.OK || reply.V != launcherSchemaV2 || !slices.Contains(reply.Features, launcherFeatureMemoryMax) {
		t.Fatalf("features %+v", reply)
	}
	if reply := f.do(fmt.Sprintf(`{"v":2,"op":"stop","attempt_id":%q}`, launcherAttempt)); !reply.OK || reply.V != launcherSchemaV2 {
		t.Fatalf("stop %+v", reply)
	}
	// launcher/1 is unchanged: answered in v 1.
	if reply := f.do(`{"v":1,"op":"features"}`); !reply.OK || reply.V != launcherSchema {
		t.Fatalf("v1 features %+v", reply)
	}
}

func TestLauncherV2LooksTheEntryUpInItsOwnConfiguration(t *testing.T) {
	f := newCatalogLauncherFixture(t, nil)
	for name, k := range map[string]taskKey{
		"another task version":   {ID: "report", Version: "2", PolicyID: "p", PolicyVersion: "1"},
		"another policy version": {ID: "report", Version: "1", PolicyID: "p", PolicyVersion: "2"},
		"another task":           {ID: "absent", Version: "1", PolicyID: "p", PolicyVersion: "1"},
	} {
		t.Run(name, func(t *testing.T) { f.wantRefused(lcatalog(launcherAttempt, k, "", 600), launcherErrUnknownTask) })
	}
	// The configuration is read at every request: an entry removed after the runner started is unknown at once.
	f.wantStarted(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600))
	f.setConfig(func(c *config) { c.Tasks = nil })
	f.wantRefused(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600), launcherErrUnknownTask)
	// A configuration the launcher refuses starts nothing.
	f.mu.Lock()
	f.loadErr = errors.New("not root-owned")
	f.mu.Unlock()
	f.wantRefused(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600), launcherErrConfig)
}

// reservedHost is the fake host with a webkit-runner user (uid 2001, primary gid 990) and group (gid 2002).
func reservedHost() hostView {
	h := fakeHost(nil, nil)
	read := h.readFile
	h.readFile = func(path string) ([]byte, error) {
		data, err := read(path)
		switch path {
		case "/etc/passwd":
			data = append(data, []byte("webkit-runner:x:2001:990::/nonexistent:/usr/sbin/nologin\n")...)
		case "/etc/group":
			data = append(data, []byte("webkit-runner:x:2002:\n")...)
		}
		return data, err
	}
	return h
}

func TestLauncherV2RefusesTheReservedRunnerIdentity(t *testing.T) {
	for _, tc := range []struct {
		name     string
		uid, gid uint32
	}{
		{"the runner uid", 2001, 2001},
		{"the runner's primary gid", 2003, 990},
		{"the runner group", 2003, 2002},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCatalogLauncherFixture(t, func(c *config) { c.Tasks[0].UID, c.Tasks[0].GID = tc.uid, tc.gid })
			f.l.host = reservedHost()
			f.wantRefused(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600), launcherErrConfigRefused)
		})
	}
	// Another identity on the same host starts; so does the same identity on a host without the runner user.
	f := newCatalogLauncherFixture(t, func(c *config) { c.Tasks[0].UID, c.Tasks[0].GID = 2003, 2003 })
	f.l.host = reservedHost()
	f.wantStarted(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600))
	g := newCatalogLauncherFixture(t, nil)
	g.wantStarted(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600))
	// Accounts get the same rule, in the launcher and in the runner's host checks.
	h := newLauncherFixture(t, rootExecution())
	h.setConfig(func(c *config) { c.Execution.Accounts[0].UID = 2001 })
	h.l.host = reservedHost()
	h.wantRefused(lstart("script", "backup", 600), launcherErrConfigRefused)
	if why, _ := accountRefusal(t, reservedHost(), account{Name: "backup", UID: 2001, GID: 1901}); !strings.Contains(why, "reserved") {
		t.Fatalf("runner host check of an account with the runner uid: %q", why)
	}
}

func TestLauncherV2NonRootCatalogHostChecks(t *testing.T) {
	cases := []struct {
		name string
		edit func(c *config)
		host hostView
	}{
		{"a root-equivalent primary group", func(c *config) { c.Tasks[0].GID = 998 }, fakeHost(nil, nil)},
		{"a member of sudo", func(c *config) { c.Tasks[0].UID, c.Tasks[0].GID = 1960, 1960 }, hostWithMember("sudo", "dev")},
		{"a writable path that resolves into /etc", nil, fakeHost(nil, map[string]string{"/var/lib/report": "/etc/cron.d"})},
		{"a writable path that resolves into a home", nil, fakeHost(nil, map[string]string{"/var/lib/report": "/home/x"})},
		{"a working directory in /tmp", func(c *config) { c.Tasks[0].WorkingDir = "/tmp/work" }, fakeHost(nil, nil)},
		{"a working directory in a home", func(c *config) { c.Tasks[0].WorkingDir = "/home/report" }, fakeHost(nil, nil)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCatalogLauncherFixture(t, tc.edit)
			f.l.host = tc.host
			f.wantRefused(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600), launcherErrConfigRefused)
			// The runner's own host checks disable the same entry in the launcher model.
			f.mu.Lock()
			cfg := f.cfg
			f.mu.Unlock()
			if refused, _ := cfg.checkHost(tc.host); refused.catalog[cfg.Tasks[0].key()] == "" {
				t.Fatal("the runner's host check did not disable the entry")
			}
		})
	}
	// An executable the launcher does not trust starts nothing.
	f := newCatalogLauncherFixture(t, nil)
	f.l.trust = func(string) (string, error) { return "", errors.New("group-writable") }
	f.wantRefused(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600), launcherErrConfigRefused)
}

// hostWithMember is the fake host with name added to group.
func hostWithMember(group, name string) hostView {
	h := fakeHost(nil, nil)
	read := h.readFile
	h.readFile = func(path string) ([]byte, error) {
		data, err := read(path)
		if path == "/etc/group" {
			data = regexp.MustCompile(`(?m)^(`+group+`:x:\d+:)(.*)$`).ReplaceAll(data, []byte("${1}"+name+",${2}"))
		}
		return data, err
	}
	return h
}

func TestLauncherV2RootCatalogNeedsTheRootOptIn(t *testing.T) {
	key := catalogEntryRoot().key()
	t.Run("deny-root", func(t *testing.T) {
		f := newCatalogLauncherFixture(t, withRootEntry)
		write(t, f.dir, denyRootFile)
		f.wantRefused(lcatalog(launcherAttempt, key, execJob, 600), launcherErrDenyRoot)
		// deny-root does not touch a non-root entry, and deny-scripts touches neither.
		write(t, f.dir, denyScriptsFile)
		f.wantStarted(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600))
	})
	t.Run("job_ids that do not name the job", func(t *testing.T) {
		f := newCatalogLauncherFixture(t, func(c *config) { withRootEntry(c); c.Execution.AllowRoot.JobIDs = []string{otherJob} })
		f.wantRefused(lcatalog(launcherAttempt, key, execJob, 600), launcherErrJob)
		f.wantStarted(lcatalog(launcherAttempt, key, otherJob, 600))
	})
	t.Run("a root entry without a job", func(t *testing.T) {
		f := newCatalogLauncherFixture(t, withRootEntry)
		f.wantRefused(lcatalog(launcherAttempt, key, "", 600), launcherErrJob)
	})
	t.Run("allow_root removed", func(t *testing.T) {
		f := newCatalogLauncherFixture(t, withRootEntry)
		f.setConfig(func(c *config) { c.Execution.AllowRoot = nil })
		// Configuration validation refuses a uid 0 entry without allow_root: the whole file is refused.
		f.wantRefused(lcatalog(launcherAttempt, key, execJob, 600), launcherErrConfig)
	})
	t.Run("a root working directory a user can write", func(t *testing.T) {
		f := newCatalogLauncherFixture(t, withRootEntry)
		f.l.host = fakeHost(map[string]fakeDir{"/srv/rootfix": dir(1000, 0o755)}, nil)
		f.wantRefused(lcatalog(launcherAttempt, key, execJob, 600), launcherErrConfigRefused)
	})
	t.Run("a non-root entry needs neither managed_scripts nor allow_root", func(t *testing.T) {
		f := newCatalogLauncherFixture(t, nil)
		if f.cfg.Execution.optedIn() {
			t.Fatal("the fixture must not opt in")
		}
		f.wantStarted(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600))
	})
}

func TestCatalogReadWritePathsValidation(t *testing.T) {
	base := func(edit func(t *task)) *config {
		c := execBase(executionConfig{CatalogExec: catalogExecLauncher})
		e := catalogEntryReport()
		if edit != nil {
			edit(&e)
		}
		c.Tasks = []task{e}
		return c
	}
	if err := base(nil).validate(); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(t *task){
		"relative":           func(t *task) { t.ReadWritePaths = []string{"var/x"} },
		"not clean":          func(t *task) { t.ReadWritePaths = []string{"/var/x/../y"} },
		"the root directory": func(t *task) { t.ReadWritePaths = []string{"/"} },
		"under /tmp":         func(t *task) { t.ReadWritePaths = []string{"/tmp/x"} },
		"in a home":          func(t *task) { t.ReadWritePaths = []string{"/home/x"} },
		"/etc":               func(t *task) { t.ReadWritePaths = []string{"/etc/cron.d"} },
		"the state directory": func(t *task) {
			t.ReadWritePaths = []string{"/var/lib/webkit-runner/x"}
		},
		"above the state directory": func(t *task) { t.ReadWritePaths = []string{"/var/lib"} },
		"a root entry":              func(t *task) { t.UID, t.GID = 0, 0 },
		"too many": func(t *task) {
			t.ReadWritePaths = nil
			for i := range maxRWPaths + 1 {
				t.ReadWritePaths = append(t.ReadWritePaths, "/srv/w"+strconv.Itoa(i))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := base(edit)
			if name == "a root entry" {
				c.Execution.AllowRoot = &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}
			}
			if err := c.validate(); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	// catalog_exec takes two values.
	for _, v := range []string{"", catalogExecInProcess, catalogExecLauncher} {
		if err := execBase(executionConfig{CatalogExec: v}).validate(); err != nil {
			t.Fatalf("%q: %v", v, err)
		}
	}
	for _, v := range []string{"Launcher", "in-process", "systemd"} {
		if err := execBase(executionConfig{CatalogExec: v}).validate(); err == nil {
			t.Fatalf("%q accepted", v)
		}
	}
}

// The rollback rule (runner-privilege.md 2.1, 3.3): the new members are unknown to the previous release's decoder,
// which refuses the whole file. The decoder of that release is the same decodeJSON over the structures without them.
func TestNewRunnerJSONMembersAreRefusedByTheOldDecoder(t *testing.T) {
	type oldTask struct {
		ID, Version, PolicyID, PolicyVersion, Executable, WorkingDir string
	}
	type oldExecution struct {
		ManagedScripts bool `json:"managed_scripts,omitempty"`
	}
	type oldConfig struct {
		Tasks     []map[string]any `json:"tasks"`
		Execution oldExecution     `json:"execution"`
	}
	if err := decodeJSON(strings.NewReader(`{"tasks":[],"execution":{"catalog_exec":"launcher"}}`), &oldConfig{}); err == nil {
		t.Fatal("an old decoder accepted execution.catalog_exec")
	}
	if err := decodeJSON(strings.NewReader(`{"id":"x","read_write_paths":["/srv"]}`), &oldTask{}); err == nil {
		t.Fatal("an old decoder accepted read_write_paths")
	}
	// And the current decoder knows both.
	var cfg config
	raw := `{"tasks":[{"id":"x","read_write_paths":["/srv"]}],"execution":{"catalog_exec":"launcher"}}`
	if err := decodeJSON(strings.NewReader(raw), &cfg); err != nil || cfg.Execution.CatalogExec != catalogExecLauncher || cfg.Tasks[0].ReadWritePaths[0] != "/srv" {
		t.Fatalf("%v %+v", err, cfg)
	}
}

// --- the helper: pinned to the catalog entry ------------------------------------------------------------------------

type pinnedHelper struct {
	*helperRun
	dir string
}

// startPinnedHelper runs a helper of a launcher/2 catalog unit (uid 4242, gid 4243, the report key) that reads cfg.
func startPinnedHelper(t *testing.T, load func() (config, error), trusted func(string) (string, error)) *pinnedHelper {
	t.Helper()
	rc, hc := seqPair(t)
	h := &helperRun{t: t, runner: rc, done: make(chan error, 1), drops: make(chan [2]int, 4)}
	var err error
	if h.pr, h.pw, err = os.Pipe(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.pr.Close(); h.pw.Close() })
	key := catalogEntryReport().key()
	go func() {
		h.done <- taskHelper{conn: hc, uid: 4242, gid: 4243, drop: func(uid, gid int) error { h.drops <- [2]int{uid, gid}; return nil },
			catalog: &key, load: load, trusted: trusted}.run()
		hc.Close()
	}()
	return &pinnedHelper{helperRun: h}
}

// pinnedConfig is a configuration whose report entry runs execShell with args in dir as 4242:4243.
func pinnedConfig(dir string, args ...string) config {
	e := catalogEntryReport()
	e.Executable, e.Args, e.WorkingDir, e.UID, e.GID, e.ReadWritePaths = execShell, args, dir, 4242, 4243, nil
	return config{Tasks: []task{e}}
}

func catalogRequest(path string, args []string, dir string, env []string) []byte {
	data, _ := json.Marshal(execRequest{V: execSchema, Kind: "catalog", Path: path, Args: args, Dir: dir, Env: env})
	return data
}

func trustAll(p string) (string, error) { return p, nil }

func TestPinnedHelperRunsTheConfiguredEntry(t *testing.T) {
	dir := t.TempDir()
	args := []string{"-c", `echo "pinned:$*:$LANG"; pwd`, "x"}
	cfg := pinnedConfig(dir, args...)
	h := startPinnedHelper(t, func() (config, error) { return cfg, nil }, trustAll)
	h.send(catalogRequest(execShell, args, dir, catalogEnvironment), "")
	if st := h.status(); st.ExitCode == nil || *st.ExitCode != 0 || st.Error != "" {
		t.Fatalf("status %+v", st)
	}
	out, _ := io.ReadAll(h.pr)
	if got := strings.TrimSpace(string(out)); got != "pinned::C.UTF-8\n"+dir {
		t.Fatalf("output %q", got)
	}
	if err := h.result(); err != nil {
		t.Fatal(err)
	}
	if got := <-h.drops; got != [2]int{4242, 4243} {
		t.Fatalf("dropped to %v", got)
	}
}

func TestPinnedHelperRefusesARequestThatDiffersFromTheEntry(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	args := []string{"-c", "true"}
	evil := []string{"-c", "touch " + marker}
	for name, tc := range map[string]struct {
		payload []byte
		load    func() (config, error)
		trusted func(string) (string, error)
		want    string
	}{
		"another executable":   {catalogRequest("/usr/bin/env", args, dir, catalogEnvironment), nil, nil, "does not match"},
		"other arguments":      {catalogRequest(execShell, evil, dir, catalogEnvironment), nil, nil, "does not match"},
		"extra arguments":      {catalogRequest(execShell, append(slices.Clone(args), "more"), dir, catalogEnvironment), nil, nil, "does not match"},
		"another directory":    {catalogRequest(execShell, args, "/", catalogEnvironment), nil, nil, "does not match"},
		"an injected variable": {catalogRequest(execShell, args, dir, append(slices.Clone(catalogEnvironment), "LD_PRELOAD="+marker)), nil, nil, "does not match"},
		"another PATH":         {catalogRequest(execShell, args, dir, []string{"PATH=" + dir, "LANG=C.UTF-8"}), nil, nil, "does not match"},
		"a script request":     {scriptRequest(dir, ""), nil, nil, "catalog entry only"},
		"an unknown entry":     {catalogRequest(execShell, args, dir, catalogEnvironment), func() (config, error) { return config{}, nil }, nil, "not in the runner configuration"},
		"an unreadable config": {catalogRequest(execShell, args, dir, catalogEnvironment), func() (config, error) { return config{}, errors.New("not root-owned") }, nil, "read the runner configuration"},
		"an untrusted program": {catalogRequest(execShell, args, dir, catalogEnvironment), nil, func(string) (string, error) { return "", errors.New("group-writable") }, "not trusted"},
		"another uid in config": {catalogRequest(execShell, args, dir, catalogEnvironment), func() (config, error) {
			c := pinnedConfig(dir, args...)
			c.Tasks[0].UID = 0
			c.Tasks[0].GID = 0
			return c, nil
		}, nil, "uid and gid"},
		"another gid in config": {catalogRequest(execShell, args, dir, catalogEnvironment), func() (config, error) { c := pinnedConfig(dir, args...); c.Tasks[0].GID = 1; return c, nil }, nil, "uid and gid"},
	} {
		t.Run(name, func(t *testing.T) {
			load, trusted := tc.load, tc.trusted
			if load == nil {
				load = func() (config, error) { return pinnedConfig(dir, args...), nil }
			}
			if trusted == nil {
				trusted = trustAll
			}
			h := startPinnedHelper(t, load, trusted)
			script := ""
			if strings.Contains(string(tc.payload), `"kind":"script"`) {
				script = "touch " + marker
			}
			h.send(tc.payload, script)
			st := h.status()
			if !strings.Contains(st.Error, tc.want) || st.ExitCode != nil {
				t.Fatalf("status %+v, want an error containing %q", st, tc.want)
			}
			if err := h.result(); err == nil {
				t.Fatal("a refused request is an error of the helper")
			}
			if len(h.drops) != 0 {
				t.Fatal("the helper dropped its identity before refusing: the configuration must be checked first")
			}
			if _, err := os.Stat(marker); err == nil {
				t.Fatal("the request's program ran")
			}
		})
	}
}

// The configuration is read before the drop (as uid 0): the drop happens only after the entry was found and checked.
func TestPinnedHelperReadsTheConfigurationBeforeTheDrop(t *testing.T) {
	dir := t.TempDir()
	var order []string
	dropped := false
	cfg := pinnedConfig(dir, "-c", "true")
	rc, hc := seqPair(t)
	key := catalogEntryReport().key()
	done := make(chan error, 1)
	go func() {
		done <- taskHelper{conn: hc, uid: 4242, gid: 4243, catalog: &key,
			drop: func(int, int) error { order = append(order, "drop"); dropped = true; return nil },
			load: func() (config, error) {
				order = append(order, fmt.Sprintf("load dropped=%t", dropped))
				return cfg, nil
			},
			trusted: func(p string) (string, error) {
				order = append(order, fmt.Sprintf("trust dropped=%t", dropped))
				return p, nil
			}}.run()
	}()
	pr, pw, _ := os.Pipe()
	defer pr.Close()
	if _, _, err := rc.WriteMsgUnix(catalogRequest(execShell, []string{"-c", "true"}, dir, catalogEnvironment), syscall.UnixRights(int(pw.Fd())), nil); err != nil {
		t.Fatal(err)
	}
	pw.Close()
	_ = rc.SetReadDeadline(time.Now().Add(testWait))
	buf := make([]byte, 512)
	if _, err := rc.Read(buf); err != nil {
		t.Fatal(err)
	}
	rc.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if want := []string{"load dropped=false", "trust dropped=false", "drop"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("order %v, want %v", order, want)
	}
}

// --- the runner: model, routing, advertisement ----------------------------------------------------------------------

// newCatalogRunner is a runner of a catalog-only machine in the launcher model, with a launcher that answers.
func newCatalogRunner(t *testing.T, edit func(e *executionConfig)) *scriptRunner {
	t.Helper()
	s := newScriptRunner(t, func(e *executionConfig) {
		*e = executionConfig{CatalogExec: catalogExecLauncher}
		if edit != nil {
			edit(e)
		}
	})
	s.managed.needV2 = s.config.Execution.catalogLauncher()
	s.config.Tasks = []task{
		{ID: "plain", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: s.sh, WorkingDir: "/", UID: 65534, GID: 65534, TimeoutSeconds: 60, CaptureOutput: true},
		{ID: "rooted", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: s.sh, WorkingDir: "/", TimeoutSeconds: 60},
	}
	return s
}

func TestModelSelection(t *testing.T) {
	if (executionConfig{}).catalogLauncher() || (executionConfig{CatalogExec: catalogExecInProcess}).catalogLauncher() ||
		!(executionConfig{CatalogExec: catalogExecLauncher}).catalogLauncher() {
		t.Fatal("the model is launcher exactly when catalog_exec says so")
	}
	if (executionConfig{}).needsLauncher() || !(executionConfig{CatalogExec: catalogExecLauncher}).needsLauncher() || !(executionConfig{ManagedScripts: true}).needsLauncher() {
		t.Fatal("needsLauncher")
	}
	// The shipped-limits rule concerns catalog tasks in the runner's cgroup, which the launcher model has none of.
	long := execBase(executionConfig{CentralSlots: 4})
	if !long.needsUnitLimits() {
		t.Fatal("in process, four slots need the drop-in")
	}
	long.Execution.CatalogExec = catalogExecLauncher
	if long.needsUnitLimits() {
		t.Fatal("the launcher model never needs the drop-in")
	}
	// In the launcher model the in-process path refuses: nothing is executed in the runner's process tree.
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	entry := task{ID: "x", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/touch", Args: []string{marker}, WorkingDir: dir, UID: uint32(os.Getuid()), GID: uint32(os.Getgid()), TimeoutSeconds: 60}
	for _, model := range []string{"", catalogExecInProcess, catalogExecLauncher} {
		cfg := *execBase(executionConfig{CatalogExec: model})
		cfg.StateDir = dir
		r := newServiceRunner(cfg, nil, nil, nil, filepath.Join(dir, "runner.json"))
		isRefusal := reflect.ValueOf(r.runTask).Pointer() == reflect.ValueOf(refuseInProcess).Pointer()
		if isRefusal != (model == catalogExecLauncher) {
			t.Fatalf("model %q: in-process path refused=%t", model, isRefusal)
		}
	}
	if got := refuseInProcess(t.Context(), entry, 4096, nil); got.status != "failed" {
		t.Fatalf("refusal %+v", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the in-process refusal executed the entry")
	}
}

func TestPrepareManagedPinnedCatalogEntries(t *testing.T) {
	s := newCatalogRunner(t, nil)
	plain := s.config.Tasks[0]
	// A non-root entry: no job id needed, no account, the key for launcher/2.
	q, refused := s.prepareManaged(t.Context(), managedPlan{id: managedAttempt, runAs: catalogRunAs(plain), catalog: &plain, limit: time.Minute})
	if refused != nil {
		t.Fatalf("refused %+v", refused)
	}
	key := plain.key()
	want := managedRequest{id: managedAttempt, path: s.sh, dir: "/", env: catalogEnvironment, limit: time.Minute, capture: true, logLimit: 4096,
		patterns: defaultRedaction, task: &key}
	if !reflect.DeepEqual(q, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", q, want)
	}
	// deny-scripts and deny-root do not touch it.
	write(t, s.dir, denyScriptsFile)
	write(t, s.dir, denyRootFile)
	if _, refused := s.prepareManaged(t.Context(), managedPlan{id: managedAttempt, catalog: &plain, limit: time.Minute}); refused != nil {
		t.Fatalf("refused under the kill switches: %+v", refused)
	}
	remove(t, s.dir, denyRootFile)
	remove(t, s.dir, denyScriptsFile)
	// The launcher must be up.
	s.managed.setAvailable(false, "down")
	_, refused = s.prepareManaged(t.Context(), managedPlan{id: managedAttempt, catalog: &plain, limit: time.Minute})
	wantDenied(t, refused, reasonLauncherUnavailable)
	s.managed.setAvailable(true, "")

	// A root entry in the launcher model goes through launcher/2 too, with the root opt-in and a job id.
	r := newCatalogRunner(t, func(e *executionConfig) {
		e.AllowRoot = &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}
	})
	rooted := r.config.Tasks[1]
	q, refused = r.prepareManaged(t.Context(), managedPlan{id: managedAttempt, jobID: execJob, runAs: catalogRunAs(rooted), catalog: &rooted, limit: time.Minute})
	if refused != nil || q.task == nil || *q.task != rooted.key() || q.account != runAsRoot || q.jobID != execJob {
		t.Fatalf("root entry: %+v %+v", q, refused)
	}
	_, refused = r.prepareManaged(t.Context(), managedPlan{id: managedAttempt, runAs: runAsRoot, catalog: &rooted, limit: time.Minute})
	wantDenied(t, refused, "")
	write(t, r.dir, denyRootFile)
	_, refused = r.prepareManaged(t.Context(), managedPlan{id: managedAttempt, jobID: execJob, runAs: runAsRoot, catalog: &rooted, limit: time.Minute})
	wantDenied(t, refused, reasonKillSwitch)

	// In process, a non-root entry never goes to the launcher, and a root entry keeps launcher/1 (no key).
	in := newScriptRunner(t, nil)
	_, refused = in.prepareManaged(t.Context(), managedPlan{id: managedAttempt, jobID: execJob, catalog: &plain, limit: time.Minute})
	wantDenied(t, refused, "")
	rootEntry := rootCatalogEntry(0, 0)
	q, refused = in.prepareManaged(t.Context(), managedPlan{id: managedAttempt, jobID: execJob, runAs: runAsRoot, catalog: &rootEntry, limit: time.Minute})
	if refused != nil || q.task != nil || q.account != runAsRoot {
		t.Fatalf("in-process root entry: %+v %+v", q, refused)
	}
	if ops := in.launcher.ops(); len(ops) != 0 {
		t.Fatalf("preparing must not reach the launcher: %v", ops)
	}
}

func TestManagedCatalogStartSpeaksLauncherV2(t *testing.T) {
	fx := newManagedFixture(t)
	key := catalogEntryReport().key()
	q := managedRequest{id: managedAttempt, path: execShell, args: []string{"-c", "echo out"}, dir: fx.workdir, env: catalogEnvironment,
		limit: time.Hour, capture: true, logLimit: 1024, task: &key}
	got := fx.m.run(t.Context(), q)
	if got.status != "succeeded" || got.log != "out\n" {
		t.Fatalf("outcome %+v", got)
	}
	start, ok := fx.launcher.request("start")
	if !ok {
		t.Fatal("no start")
	}
	want := launcherRequest{V: launcherSchemaV2, Op: "start", AttemptID: managedAttempt, Kind: "catalog", DeadlineSeconds: 3600, Task: &key}
	if !reflect.DeepEqual(start, want) {
		t.Fatalf("start %+v, want %+v", start, want)
	}
	fx.wantStopLast()
	// A root entry carries its job id and no account either.
	fy := newManagedFixture(t)
	q.account, q.jobID = runAsRoot, execJob
	_ = fy.m.run(t.Context(), q)
	if start, _ := fy.launcher.request("start"); start.Account != "" || start.JobID != execJob || start.V != launcherSchemaV2 {
		t.Fatalf("root start %+v", start)
	}
	// Scripts keep launcher/1.
	fz := newManagedFixture(t)
	_ = fz.m.run(t.Context(), fz.request("exit 0"))
	if start, _ := fz.launcher.request("start"); start.V != 0 || start.Task != nil || start.Account != "backup" {
		t.Fatalf("script start %+v", start)
	}
}

func TestManagedCatalogStartRefusedByAnOldLauncher(t *testing.T) {
	fx := newManagedFixture(t)
	fx.launcher.handle("start", func(req launcherRequest) (launcherReply, error) {
		return launcherReply{V: launcherSchema, Error: launcherErrVersion}, nil
	})
	key := catalogEntryReport().key()
	got := fx.m.run(t.Context(), managedRequest{id: managedAttempt, path: execShell, dir: fx.workdir, env: catalogEnvironment, limit: time.Hour, task: &key})
	if got.status != "policy_denied" || got.reason != reasonLauncherUnavailable {
		t.Fatalf("outcome %+v", got)
	}
	if fx.m.available.Load() {
		t.Fatal("an old launcher must make the launcher unavailable")
	}
	select {
	case <-fx.m.recheck:
	default:
		t.Fatal("the probe must look again at once")
	}
	// unknown_task: the launcher's runner.json has no such entry; nothing started.
	fy := newManagedFixture(t)
	fy.launcher.handle("start", func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: launcherSchemaV2, Error: launcherErrUnknownTask}, nil
	})
	if got := fy.m.run(t.Context(), managedRequest{id: managedAttempt, path: execShell, dir: fy.workdir, env: catalogEnvironment, limit: time.Hour, task: &key}); got.status != "policy_denied" || !fy.m.available.Load() {
		t.Fatalf("unknown task: %+v", got)
	}
}

// launcherDouble answers like a launcher of the given generation: "old" speaks launcher/1 only (it refuses v 2 with
// unsupported_version, in a v 1 reply, as the previous release does), "new" both, "down" nothing.
func launcherDouble(generation string) *fakeLauncher {
	l := &fakeLauncher{}
	for _, op := range []string{"list", "features", "start", "stop"} {
		l.handle(op, func(req launcherRequest) (launcherReply, error) {
			v := req.V
			if v == 0 {
				v = launcherSchema
			}
			switch {
			case generation == "down":
				return launcherReply{}, &net.OpError{Op: "dial", Err: syscall.ENOENT}
			case generation == "old" && v != launcherSchema:
				return launcherReply{V: launcherSchema, Error: launcherErrVersion}, nil
			case op == "features":
				return launcherReply{V: v, OK: true, Features: []string{launcherFeatureMemoryMax}}, nil
			}
			return launcherReply{V: v, OK: true}, nil
		})
	}
	return l
}

func TestAdvertisementMatrix(t *testing.T) {
	base := []string{slotsCapability, longRunCapability, cancelSignalCapability}
	keys := func(s *scriptRunner) []string {
		var out []string
		for _, k := range s.catalogKeys() {
			out = append(out, k.ID)
		}
		return out
	}
	for _, tc := range []struct {
		name     string
		model    string
		optIn    bool
		launcher string
		caps     []string
		keys     []string
	}{
		{"in process, catalog only", catalogExecInProcess, false, "new", base, []string{"plain", "rooted"}},
		{"in process, opted in, launcher up", catalogExecInProcess, true, "new", append(slices.Clone(base), taskLauncherCapability, managedScriptCapability, memoryMaxCapability), []string{"plain", "rooted"}},
		{"in process, opted in, old launcher", catalogExecInProcess, true, "old", append(slices.Clone(base), taskLauncherCapability, managedScriptCapability, memoryMaxCapability), []string{"plain", "rooted"}},
		{"in process, opted in, launcher down", catalogExecInProcess, true, "down", base, []string{"plain"}},
		{"launcher, catalog only, up", catalogExecLauncher, false, "new", append(slices.Clone(base), catalogLauncherCapability, taskLauncherCapability), []string{"plain"}},
		{"launcher, catalog only, down", catalogExecLauncher, false, "down", append(slices.Clone(base), catalogLauncherCapability), nil},
		{"launcher, catalog only, old launcher", catalogExecLauncher, false, "old", append(slices.Clone(base), catalogLauncherCapability), nil},
		{"launcher, opted in, up", catalogExecLauncher, true, "new", append(slices.Clone(base), catalogLauncherCapability, taskLauncherCapability, managedScriptCapability, memoryMaxCapability), []string{"plain", "rooted"}},
		{"launcher, opted in, old launcher", catalogExecLauncher, true, "old", append(slices.Clone(base), catalogLauncherCapability), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newCatalogRunner(t, func(e *executionConfig) {
				e.CatalogExec = tc.model
				if tc.optIn {
					e.ManagedScripts = true
					e.Interpreters = map[string]string{"sh": trustedShell(t)}
					e.AllowRoot = &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}
				}
			})
			if !tc.optIn {
				s.config.Tasks = s.config.Tasks[:1] // a uid 0 entry needs allow_root
				s.config.Tasks = append(s.config.Tasks, task{ID: "rooted", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: s.sh, WorkingDir: "/", UID: 65533, GID: 65533, TimeoutSeconds: 60})
				if tc.model == catalogExecLauncher && tc.launcher == "new" {
					tc.keys = []string{"plain", "rooted"}
				}
			}
			l := launcherDouble(tc.launcher)
			s.managed = newManagedExec(l, nil)
			s.managed.needV2 = s.config.Execution.catalogLauncher()
			s.managed.probe(t.Context())
			caps, profile := s.advertisement()
			if !reflect.DeepEqual(caps, tc.caps) {
				t.Fatalf("caps %v, want %v", caps, tc.caps)
			}
			if got := keys(s); !reflect.DeepEqual(got, tc.keys) {
				t.Fatalf("catalog keys %v, want %v", got, tc.keys)
			}
			if !tc.optIn {
				// No profile member beyond slots and max_run_seconds on a machine that did not opt in (2.5).
				want := &heartbeatProfile{Slots: 1, MaxRunSeconds: defaultMaxRunSeconds}
				if !reflect.DeepEqual(profile, want) {
					t.Fatalf("profile %+v", profile)
				}
			}
			// The model probes in launcher/2, the in-process model in launcher/1.
			features, _ := l.request("features")
			if wantV := map[bool]int{true: launcherSchemaV2, false: launcherSchema}[tc.model == catalogExecLauncher]; tc.launcher != "down" && features.V != wantV {
				t.Fatalf("features probe in v %d", features.V)
			}
		})
	}
}

// The old-launcher answer over the real socket client: unsupported_version in a v 1 reply to a v 2 request is a reply
// (the launcher answered), not a transport error; any other v 1 reply to a v 2 request is.
func TestSocketLauncherV2AndTheOldLauncherAnswer(t *testing.T) {
	var seen []byte
	path := serveOnce(t, func(conn net.Conn, request []byte) {
		seen = request
		_, _ = conn.Write([]byte(`{"v":1,"ok":false,"error":"unsupported_version"}` + "\n"))
	})
	reply, err := (socketLauncher{path: path}).call(t.Context(), launcherRequest{V: launcherSchemaV2, Op: "features"})
	if err != nil || reply.Error != launcherErrVersion {
		t.Fatalf("%+v %v", reply, err)
	}
	if string(seen) != `{"v":2,"op":"features"}` {
		t.Fatalf("request %s", seen)
	}
	for name, answer := range map[string]string{
		"v 1 ok to a v 2 request":   `{"v":1,"ok":true}`,
		"v 1 other error to v 2":    `{"v":1,"ok":false,"error":"malformed"}`,
		"v 3 to a v 2 request":      `{"v":3,"ok":true}`,
		"v 2 to a v 1 request (v1)": `{"v":2,"ok":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := serveOnce(t, func(conn net.Conn, _ []byte) { _, _ = conn.Write([]byte(answer + "\n")) })
			v := launcherSchemaV2
			if strings.HasSuffix(name, "(v1)") {
				v = 0
			}
			if _, err := (socketLauncher{path: path}).call(t.Context(), launcherRequest{V: v, Op: "features"}); !errors.Is(err, errLauncherVersion) {
				t.Fatalf("got %v", err)
			}
		})
	}
	path = serveOnce(t, func(conn net.Conn, _ []byte) { _, _ = conn.Write([]byte(`{"v":2,"ok":true}` + "\n")) })
	if reply, err := (socketLauncher{path: path}).call(t.Context(), launcherRequest{V: launcherSchemaV2, Op: "list"}); err != nil || !reply.OK {
		t.Fatalf("%+v %v", reply, err)
	}
}

// --- Central and Local catalog runs through the launcher ------------------------------------------------------------

func TestCentralCatalogClaimRunsThroughLauncherV2(t *testing.T) {
	offer := offerN(1)
	offer.JobID = "" // a server before R3 sends no job id: a non-root entry does not need it
	c := newCentralScriptRun(t, offer, func(e *executionConfig) { *e = executionConfig{CatalogExec: catalogExecLauncher} })
	c.config.Tasks = []task{{ID: "demo", Version: "1", PolicyID: "policy", PolicyVersion: "1", Executable: c.sh, Args: []string{"-c", "true"},
		WorkingDir: "/", UID: 65534, GID: 65534, TimeoutSeconds: 60, CaptureOutput: true}}
	ran := false
	c.runTask = func(context.Context, task, int, []*regexp.Regexp) outcome {
		ran = true
		return outcome{status: "succeeded"}
	}
	got := c.drive(t)
	if got.Status != "succeeded" || got.Log != "done\n" {
		t.Fatalf("reported %+v", got)
	}
	if ran {
		t.Fatal("the in-process path ran a catalog entry in the launcher model")
	}
	reqs := c.hook.requests()
	if len(reqs) != 1 {
		t.Fatalf("runManaged calls: %d", len(reqs))
	}
	key := c.config.Tasks[0].key()
	q := reqs[0]
	if q.task == nil || *q.task != key || q.account != "" || q.jobID != "" || q.script || q.path != c.sh || !q.capture || q.limit != 60*time.Second {
		t.Fatalf("request %+v", q)
	}
	// The same claim on an in-process machine runs in process and never reaches the launcher path.
	d := newCentralScriptRun(t, offerN(1), func(e *executionConfig) { *e = executionConfig{} })
	d.config.Tasks = c.config.Tasks
	inProcess := false
	d.runTask = func(context.Context, task, int, []*regexp.Regexp) outcome {
		inProcess = true
		return outcome{status: "succeeded", exitCode: ptrInt(0)}
	}
	if got := d.drive(t); got.Status != "succeeded" || !inProcess || len(d.hook.requests()) != 0 {
		t.Fatalf("in process: %+v ran=%t managed=%d", got, inProcess, len(d.hook.requests()))
	}
}

func newLocalCatalogFixture(t *testing.T) *localFixture {
	t.Helper()
	f := newLocalFixture(t)
	f.r.config.Execution = executionConfig{CatalogExec: catalogExecLauncher}
	f.r.config.Tasks[0].UID, f.r.config.Tasks[0].GID = 65534, 65534
	f.r.switches = &killSwitches{dir: t.TempDir()}
	f.r.managed = newManagedExec(&fakeLauncher{}, nil)
	f.r.managed.needV2 = true
	f.r.managed.available.Store(true)
	return f
}

func TestLocalCatalogTickRunsThroughLauncherV2(t *testing.T) {
	f := newLocalCatalogFixture(t)
	hook := &managedHook{out: outcome{status: "succeeded", exitCode: ptrInt(0), log: "unit\n"}}
	f.r.runManaged = hook.run
	f.own()
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	reqs := hook.requests()
	if len(reqs) != 1 {
		t.Fatalf("runManaged calls: %d (statuses %v)", len(reqs), f.statuses())
	}
	key := f.r.config.Tasks[0].key()
	if q := reqs[0]; q.task == nil || *q.task != key || q.account != "" || q.script || q.jobID != testJob {
		t.Fatalf("request %+v", q)
	}
	if len(f.ran) != 0 {
		t.Fatal("the in-process path ran")
	}
	if got := f.reportsOf("succeeded"); len(got) != 1 || got[0].Log != "unit\n" {
		t.Fatalf("reports %v", f.statuses())
	}
}

func TestLocalCatalogTickWithTheLauncherDownIsPolicyDenied(t *testing.T) {
	f := newLocalCatalogFixture(t)
	hook := &managedHook{}
	f.r.runManaged = hook.run
	f.own()
	f.r.managed.setAvailable(false, "no socket")
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	if len(hook.requests()) != 0 || len(f.ran) != 0 {
		t.Fatal("a tick ran without the launcher")
	}
	if got := f.reportsOf("policy_denied"); len(got) != 1 || got[0].Reason != reasonLauncherUnavailable {
		t.Fatalf("reports %v", f.statuses())
	}
}

// T21: on a machine in the launcher model a launcher/1 catalog start (the runner names the executable) is refused,
// root or account alike; scripts and every other launcher/1 operation are unchanged.
func TestLauncherV1CatalogStartIsRefusedInTheLauncherModel(t *testing.T) {
	f := newLauncherFixture(t, rootExecution())
	f.setConfig(func(c *config) { c.Execution.CatalogExec = catalogExecLauncher })
	f.wantRefused(lstart("catalog", "root", 600), launcherErrConfigRefused)
	f.wantRefused(lstart("catalog", "backup", 600), launcherErrConfigRefused)
	f.wantStarted(lstart("script", "backup", 600))
	if reply := f.do(lop("stop")); !reply.OK {
		t.Fatalf("stop %+v", reply)
	}
	// In process the launcher/1 catalog start keeps working (root catalog entries of opted-in machines).
	g := newLauncherFixture(t, rootExecution())
	g.wantStarted(lstart("catalog", "root", 600))
	g.setConfig(func(c *config) { c.Execution.CatalogExec = catalogExecInProcess })
	g.wantStarted(lstart("catalog", "root", 600))
}

// The deadline of a launcher/2 catalog start is bounded by the entry's own timeout (at least the launcher minimum),
// as the runner computes it, not by the machine cap.
func TestLauncherV2DeadlineIsBoundedByTheEntryTimeout(t *testing.T) {
	key := catalogEntryReport().key()
	f := newCatalogLauncherFixture(t, nil) // timeout_seconds 600, max_run_seconds 21600
	f.wantRefused(lcatalog(launcherAttempt, key, "", 601), launcherErrDeadline)
	f.wantRefused(lcatalog(launcherAttempt, key, "", 21600), launcherErrDeadline)
	f.wantStarted(lcatalog(launcherAttempt, key, "", 600))
	g := newCatalogLauncherFixture(t, func(c *config) { c.Tasks[0].TimeoutSeconds = 30 })
	g.wantRefused(lcatalog(launcherAttempt, key, "", 61), launcherErrDeadline)
	g.wantRefused(lcatalog(launcherAttempt, key, "", 59), launcherErrDeadline)
	g.wantStarted(lcatalog(launcherAttempt, key, "", 60))
	if got := g.units.properties(t, launcherAttempt)["RuntimeMaxUSec"].Value; got != uint64(120*time.Second/time.Microsecond) {
		t.Fatalf("RuntimeMaxUSec %v", got)
	}
}

// A helper given only part of the pinning arguments never runs unpinned: it is a usage error.
func TestTaskExecArgumentsPinAllOrNothing(t *testing.T) {
	base := []string{"--attempt", pinnedAttempt, "--uid", "4242", "--gid", "4243"}
	full := append(slices.Clone(base), "--config", "/etc/webkit-runner/runner.json", "--task-id", "report", "--task-version", "1",
		"--policy-id", "p", "--policy-version", "1")
	a, err := parseTaskExecArgs(full)
	if err != nil || a.catalog == nil || *a.catalog != catalogEntryReport().key() || a.config != "/etc/webkit-runner/runner.json" || a.uid != 4242 || a.gid != 4243 {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err := parseTaskExecArgs(base); err != nil || a.catalog != nil || a.config != "" {
		t.Fatalf("unpinned: %+v %v", a, err)
	}
	// Drop each of the five pinning flags in turn, and try each alone.
	for i := len(base); i < len(full); i += 2 {
		without := append(slices.Clone(full[:i]), full[i+2:]...)
		if _, err := parseTaskExecArgs(without); !errors.Is(err, errTaskExecUsage) {
			t.Fatalf("without %s: %v", full[i], err)
		}
		alone := append(slices.Clone(base), full[i], full[i+1])
		if _, err := parseTaskExecArgs(alone); !errors.Is(err, errTaskExecUsage) {
			t.Fatalf("only %s: %v", full[i], err)
		}
	}
	for name, edit := range map[string]func(a []string){
		"relative config": func(a []string) { a[len(base)+1] = "runner.json" },
		"flag-like key":   func(a []string) { a[len(base)+3] = "-x" },
		"empty key part":  func(a []string) { a[len(base)+9] = "" },
		"uid without gid": func(a []string) { a[5] = "0" },
		"not a UUID":      func(a []string) { a[1] = "x" },
	} {
		args := slices.Clone(full)
		edit(args)
		if _, err := parseTaskExecArgs(args); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

// T21 after the Phase 2 switch: runner.json has no catalog_exec, yet the runner runs the launcher model. The launcher
// refuses a launcher/1 catalog start on any signal of that model: the sender lacks CAP_SETUID, its capabilities cannot
// be read, or the drop-in is installed (or cannot be checked). Scripts and launcher/2 catalog starts are unaffected.
func TestLauncherV1CatalogStartIsRefusedForARunnerSwitchedByTheDropIn(t *testing.T) {
	installDropIn := func(f *launcherFixture) {
		if err := os.MkdirAll(filepath.Dir(f.l.dropIn), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.l.dropIn, []byte(catalogLauncherDropInText), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, signal := range map[string]func(f *launcherFixture){
		"peer lacks CAP_SETUID":        func(f *launcherFixture) { f.peerNoSetuid = true },
		"peer capabilities unreadable": func(f *launcherFixture) { f.peerCapsErr = errors.New("no status") },
		"drop-in installed":            installDropIn,
		"drop-in cannot be checked": func(f *launcherFixture) {
			if os.Geteuid() == 0 {
				t.Skip("root searches any directory")
			}
			dir := filepath.Dir(filepath.Dir(f.l.dropIn))
			if err := os.Chmod(dir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLauncherFixture(t, rootExecution())
			f.wantStarted(lstart("catalog", "root", 600)) // the in-process runner: accepted
			if reply := f.do(lop("stop")); !reply.OK {
				t.Fatalf("stop %+v", reply)
			}
			signal(f)
			f.wantRefused(lstart("catalog", "root", 600), launcherErrConfigRefused)
			f.wantRefused(lstart("catalog", "backup", 600), launcherErrConfigRefused)
			f.wantStarted(lstart("script", "backup", 600))
		})
	}
	// The launcher/2 catalog start of the same runner is what it uses instead, and is not refused by these signals.
	g := newCatalogLauncherFixture(t, func(c *config) { c.Execution.CatalogExec = "" })
	g.peerNoSetuid = true
	installDropIn(g)
	g.wantStarted(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600))
}

func TestLauncherModelSignals(t *testing.T) {
	l := &launcher{dropIn: filepath.Join(t.TempDir(), "absent.conf")}
	inProcess := peerInfo{cgroup: runnerCgroup, setuid: true}
	if why := l.launcherModel(config{}, inProcess); why != "" {
		t.Fatalf("an in-process runner: %q", why)
	}
	// The drop-in alone is a signal, named as such.
	if err := os.WriteFile(l.dropIn, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if why := l.launcherModel(config{}, inProcess); why != l.dropIn+" is installed" {
		t.Fatalf("drop-in: %q", why)
	}
	os.Remove(l.dropIn)
	for why, tc := range map[string]struct {
		cfg  config
		peer peerInfo
	}{
		"catalog_exec is launcher": {config{Execution: executionConfig{CatalogExec: catalogExecLauncher}}, inProcess},
		"does not hold CAP_SETUID": {config{}, peerInfo{cgroup: runnerCgroup}},
		"cannot be read":           {config{}, peerInfo{cgroup: runnerCgroup, setuid: true, capsErr: errors.New("x")}},
	} {
		if got := l.launcherModel(tc.cfg, tc.peer); !strings.Contains(got, why) {
			t.Errorf("%q, want %q", got, why)
		}
	}
}

// The production launcher reads the capabilities of its peer (inspectPeer) and the drop-in at the path setup writes.
func TestProductionLauncherWiresTheT21Signals(t *testing.T) {
	l := newProductionLauncher("/etc/webkit-runner/runner.json", "/usr/local/bin/webkit-runner")
	if l.dropIn != "/etc/systemd/system/webkit-runner.service.d/10-catalog-launcher.conf" || l.dropIn != catalogLauncherDropInPath(defaultUnitDir) {
		t.Fatalf("dropIn %q", l.dropIn)
	}
	if l.peer == nil || reflect.ValueOf(l.peer).Pointer() != reflect.ValueOf(inspectLauncherPeer).Pointer() {
		t.Fatal("the production launcher must authenticate peers with inspectLauncherPeer")
	}
	if l.configPath != "/etc/webkit-runner/runner.json" || l.load == nil || cap(l.conns) != maxLauncherConns {
		t.Fatalf("%+v", l)
	}
}
