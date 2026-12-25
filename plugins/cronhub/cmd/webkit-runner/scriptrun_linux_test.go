package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const scriptVersion = "10000000-0000-4000-8000-0000000000e1"

// scriptRunner is a runner of a machine that opted in, over a temporary state directory. Every field a test changes is
// a field of the runner; the launcher is the fake of managed_linux_test.go.
type scriptRunner struct {
	*runner
	dir      string
	launcher *fakeLauncher
	sh       string // a path the runner trusts
}

func trustedShell(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		t.Skipf("no /bin/sh: %v", err)
	}
	if got, err := trustedExecutable(path); err != nil {
		t.Skipf("%s is not a trusted executable here: %v", path, err)
	} else {
		path = got
	}
	return path
}

func newScriptRunner(t *testing.T, edit func(e *executionConfig)) *scriptRunner {
	t.Helper()
	sh := trustedShell(t)
	dir := t.TempDir()
	e := executionConfig{ManagedScripts: true,
		Interpreters: map[string]string{"sh": sh, "bash": sh, "python3": sh},
		Accounts:     []account{{Name: "backup", UID: 1901, GID: 1901, WorkingDir: "/var/lib/backup", Home: "/home-of-backup"}, {Name: "etl", UID: 1950, GID: 1951, WorkingDir: "/srv/etl"}},
		AllowRoot:    &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}},
	}
	if edit != nil {
		edit(&e)
	}
	l := &fakeLauncher{}
	m := newManagedExec(l, nil)
	m.available.Store(true)
	r := &runner{config: config{LogLimitBytes: 4096, StateDir: dir, Execution: e}, managed: m, switches: &killSwitches{dir: dir},
		cache: newScriptCache(dir, time.Now), patterns: defaultRedaction,
		host: fakeHost(nil, nil)} // every directory root-owned 0755: the per-start root directory check passes
	return &scriptRunner{runner: r, dir: dir, launcher: l, sh: sh}
}

func (s *scriptRunner) plan(content string) (managedPlan, scriptRef) {
	ref := scriptRef{VersionID: scriptVersion, SHA256: digestHex([]byte(content)), Interpreter: "sh", Size: len(content)}
	return managedPlan{id: managedAttempt, jobID: execJob, script: &ref, runAs: "backup", args: map[string]any{"x": "1"},
		ids: map[string]string{"CRONHUB_JOB_ID": execJob}, limit: time.Hour}, ref
}

func (s *scriptRunner) cached(t *testing.T, content string) {
	t.Helper()
	if err := s.cache.put(digestHex([]byte(content)), []byte(content)); err != nil {
		t.Fatal(err)
	}
}

func wantDenied(t *testing.T, got *outcome, reason string) {
	t.Helper()
	if got == nil || got.status != "policy_denied" || got.reason != reason {
		t.Fatalf("got %+v, want policy_denied with reason %q", got, reason)
	}
}

func TestPrepareManagedRefusals(t *testing.T) {
	const content = "echo hi\n"
	for _, tc := range []struct {
		name   string
		setup  func(s *scriptRunner)
		plan   func(p *managedPlan)
		reason string
	}{
		{"deny-scripts file", func(s *scriptRunner) { write(t, s.dir, denyScriptsFile) }, nil, reasonKillSwitch},
		{"deny-root file for a root script", func(s *scriptRunner) { write(t, s.dir, denyRootFile) }, func(p *managedPlan) { p.runAs = runAsRoot }, reasonKillSwitch},
		{"deny-root file for a root catalog task", func(s *scriptRunner) { write(t, s.dir, denyRootFile) },
			func(p *managedPlan) {
				p.script, p.catalog, p.runAs = nil, &task{Executable: "/usr/bin/id", WorkingDir: "/"}, runAsRoot
			}, reasonKillSwitch},
		{"launcher unavailable", func(s *scriptRunner) { s.managed.setAvailable(false, "no socket") }, nil, reasonLauncherUnavailable},
		{"root without allow_root", func(s *scriptRunner) { s.config.Execution.AllowRoot = nil }, func(p *managedPlan) { p.runAs = runAsRoot }, ""},
		{"root with job_ids that do not name the job", func(s *scriptRunner) { s.config.Execution.AllowRoot.JobIDs = []string{otherJob} },
			func(p *managedPlan) { p.runAs = runAsRoot }, ""},
		{"empty job id", nil, func(p *managedPlan) { p.jobID = "" }, ""},
		{"unknown account", nil, func(p *managedPlan) { p.runAs = "nobody" }, ""},
		{"the account catalog", nil, func(p *managedPlan) { p.runAs = runAsCatalog }, ""},
		{"interpreter not configured", func(s *scriptRunner) { delete(s.config.Execution.Interpreters, "sh") }, nil, ""},
		{"interpreter path not trusted", func(s *scriptRunner) {
			s.config.Execution.Interpreters["sh"] = filepath.Join(s.dir, "sh")
			if err := os.WriteFile(filepath.Join(s.dir, "sh"), []byte("#!/bin/true\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, nil, ""},
		{"interpreter path missing", func(s *scriptRunner) { s.config.Execution.Interpreters["sh"] = "/nonexistent/sh" }, nil, ""},
		{"managed_scripts false", func(s *scriptRunner) { s.config.Execution.ManagedScripts = false }, nil, ""},
		{"not opted in at all", func(s *scriptRunner) { s.config.Execution = executionConfig{} }, nil, ""},
		{"no managed executor", func(s *scriptRunner) { s.managed = nil }, nil, ""},
		{"cache entry of the wrong size", nil, func(p *managedPlan) { p.script.Size++ }, ""},
		{"cache miss, cache only", func(s *scriptRunner) { s.cache = newScriptCache(t.TempDir(), time.Now) }, func(p *managedPlan) { p.cacheOnly = true }, ""},
		{"cache miss with a size that differs, cache only", nil, func(p *managedPlan) { p.cacheOnly = true; p.script.Size = 1 }, ""},
		{"digest of nothing cached", nil, func(p *managedPlan) { p.script.SHA256 = digestHex([]byte("something else")); p.cacheOnly = true }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScriptRunner(t, nil)
			s.cached(t, content)
			p, _ := s.plan(content)
			if tc.setup != nil {
				tc.setup(s)
			}
			if tc.plan != nil {
				tc.plan(&p)
			}
			q, refused := s.prepareManaged(t.Context(), p)
			wantDenied(t, refused, tc.reason)
			if q.id != "" || len(q.content) != 0 {
				t.Fatalf("a refusal must not return a request: %+v", q)
			}
			if ops := s.launcher.ops(); len(ops) != 0 {
				t.Fatalf("a refusal must not reach the launcher: %v", ops)
			}
		})
	}
}

func TestPrepareManagedKillSwitchIsReadFreshAndWinsOverTheLauncherState(t *testing.T) {
	s := newScriptRunner(t, nil)
	s.cached(t, "echo hi\n")
	p, _ := s.plan("echo hi\n")
	s.managed.setAvailable(false, "x")
	s.switches.read() // the remembered state says no switch
	write(t, s.dir, denyScriptsFile)
	_, refused := s.prepareManaged(t.Context(), p)
	wantDenied(t, refused, reasonKillSwitch) // the file is read at the start, whatever the ticker saw last
}

func TestPrepareManagedBuildsTheRequest(t *testing.T) {
	const content = "echo hi\n"
	for _, tc := range []struct {
		name        string
		interpreter string
		runAs       string
		edit        func(e *executionConfig)
		wantArgs    []string
		wantDir     string
		wantHome    string
		capture     bool
	}{
		{"sh as an account", "sh", "backup", nil, nil, "/var/lib/backup", "/home-of-backup", false},
		{"bash flags", "bash", "etl", nil, []string{"--noprofile", "--norc"}, "/srv/etl", "/srv/etl", false},
		{"python3 flags", "python3", "backup", nil, []string{"-I", "-B"}, "/var/lib/backup", "/home-of-backup", false},
		{"root", "sh", runAsRoot, nil, nil, "/root", "/root", false},
		{"root with its own directory", "sh", runAsRoot, func(e *executionConfig) { e.AllowRoot.WorkingDir = "/srv/rootwork" }, nil, "/srv/rootwork", "/srv/rootwork", false},
		{"output captured when the machine says so", "sh", "backup", func(e *executionConfig) { e.CaptureScriptOutput = true }, nil, "/var/lib/backup", "/home-of-backup", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScriptRunner(t, tc.edit)
			s.cached(t, content)
			p, _ := s.plan(content)
			p.script.Interpreter, p.runAs = tc.interpreter, tc.runAs
			p.args = map[string]any{"count": int64(3), "name": "a b"}
			p.ids = map[string]string{"CRONHUB_JOB_ID": execJob, "CRONHUB_ATTEMPT_ID": managedAttempt, "CRONHUB_SCHEDULED_FOR": "2026-12-24T10:00:00Z"}
			q, refused := s.prepareManaged(t.Context(), p)
			if refused != nil {
				t.Fatalf("refused: %+v", refused)
			}
			wantEnv := scriptEnvironment(tc.wantHome, p.ids, p.args)
			want := managedRequest{id: managedAttempt, jobID: execJob, script: true, account: tc.runAs, content: []byte(content), path: s.sh,
				args: tc.wantArgs, dir: tc.wantDir, env: wantEnv, limit: time.Hour, capture: tc.capture, logLimit: 4096, patterns: defaultRedaction}
			if !reflect.DeepEqual(q, want) {
				t.Fatalf("got\n%+v\nwant\n%+v", q, want)
			}
			if q.env[2] != "HOME="+tc.wantHome {
				t.Fatalf("HOME %q", q.env[2])
			}
			if ops := s.launcher.ops(); len(ops) != 0 {
				t.Fatalf("preparing must not start anything: %v", ops)
			}
		})
	}
}

func TestPrepareManagedRootCatalogEntry(t *testing.T) {
	s := newScriptRunner(t, nil)
	entry := task{ID: "restart", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/dash", Args: []string{"-c", "true"},
		WorkingDir: "/srv/tasks", TimeoutSeconds: 60, CaptureOutput: true}
	q, refused := s.prepareManaged(t.Context(), managedPlan{id: managedAttempt, jobID: execJob, runAs: runAsRoot, catalog: &entry, limit: time.Minute})
	if refused != nil {
		t.Fatalf("refused %+v", refused)
	}
	want := managedRequest{id: managedAttempt, jobID: execJob, account: runAsRoot, path: "/usr/bin/dash", args: []string{"-c", "true"}, dir: "/srv/tasks",
		env: []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}, limit: time.Minute, capture: true, logLimit: 4096, patterns: defaultRedaction}
	if !reflect.DeepEqual(q, want) || q.script {
		t.Fatalf("got\n%+v\nwant\n%+v", q, want)
	}
	// deny-scripts does not touch root catalog tasks (4.5), and neither does a machine without managed scripts.
	write(t, s.dir, denyScriptsFile)
	s.config.Execution.ManagedScripts = false
	if _, refused = s.prepareManaged(t.Context(), managedPlan{id: managedAttempt, jobID: execJob, runAs: runAsRoot, catalog: &entry, limit: time.Minute}); refused != nil {
		t.Fatalf("root catalog refused under deny-scripts without managed scripts: %+v", refused)
	}
	// deny-root does.
	write(t, s.dir, denyRootFile)
	_, refused = s.prepareManaged(t.Context(), managedPlan{id: managedAttempt, jobID: execJob, runAs: runAsRoot, catalog: &entry, limit: time.Minute})
	wantDenied(t, refused, reasonKillSwitch)
	remove(t, s.dir, denyRootFile)
	remove(t, s.dir, denyScriptsFile)
	// The same entry without allow_root is refused, and so is a missing job id.
	s.config.Execution.AllowRoot = nil
	_, refused = s.prepareManaged(t.Context(), managedPlan{id: managedAttempt, jobID: execJob, runAs: runAsRoot, catalog: &entry})
	wantDenied(t, refused, "")
}

// --- script content: cache, fetch, verification ---------------------------------------------------------------------

type fetchServer struct {
	mu    sync.Mutex
	calls int
	// reply decides the answer for a fetch.
	reply func(version string) (int, any)
}

func (f *fetchServer) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if !strings.Contains(req.URL.Path, "/scripts/") {
			t.Errorf("unexpected path %s", req.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		b := testBinding()
		if len(body) != 4 || body["protocol_version"] != float64(1) || body["runner_id"] != b.RunnerID || body["scope_id"] != b.ScopeID || body["environment"] != b.Environment {
			t.Errorf("the fetch body must be the bare machine envelope: %v", body)
		}
		if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/cronhub/runners/"+b.RunnerID+"/scripts/"+scriptVersion) {
			t.Errorf("fetch %s %s", req.Method, req.URL.Path)
		}
		f.mu.Lock()
		f.calls++
		reply := f.reply
		f.mu.Unlock()
		status, payload := reply(scriptVersion)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(payload)
	}
}

func (f *fetchServer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func fetched(ref scriptRef, content string) map[string]any {
	return map[string]any{"protocol_version": 1, "script_version_id": ref.VersionID, "sha256": ref.SHA256, "interpreter": ref.Interpreter,
		"size": len(content), "parameters": []any{}, "content": content}
}

func TestScriptContentUsesTheCacheAndFetchesWhatIsMissing(t *testing.T) {
	const content = "echo fetched\n"
	s := newScriptRunner(t, nil)
	_, ref := s.plan(content)
	server := &fetchServer{reply: func(string) (int, any) { return http.StatusOK, fetched(ref, content) }}
	s.client = testHTTPS(t, server.handler(t))

	got, err := s.scriptContent(t.Context(), ref)
	if err != nil || string(got) != content || server.count() != 1 {
		t.Fatalf("fetch: %q %v calls=%d", got, err, server.count())
	}
	if cached, ok := s.cache.get(ref.SHA256); !ok || string(cached) != content {
		t.Fatal("a verified fetch is cached")
	}
	if got, err := s.scriptContent(t.Context(), ref); err != nil || string(got) != content || server.count() != 1 {
		t.Fatalf("a cached script must not be fetched again: %q %v calls=%d", got, err, server.count())
	}
	// A cached entry of the wrong size is refused without a fetch.
	bad := ref
	bad.Size++
	if _, err := s.scriptContent(t.Context(), bad); err == nil || server.count() != 1 {
		t.Fatalf("size mismatch: %v calls=%d", err, server.count())
	}
	// A tampered cache file is dropped and the script is fetched again.
	if err := os.WriteFile(filepath.Join(s.cache.dir, ref.SHA256), []byte("echo evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.scriptContent(t.Context(), ref); err != nil || string(got) != content || server.count() != 2 {
		t.Fatalf("after tampering: %q %v calls=%d", got, err, server.count())
	}
}

func TestScriptContentRefusesAndNeverCachesWhatDoesNotMatchTheAssignment(t *testing.T) {
	const content = "echo fetched\n"
	for name, tc := range map[string]struct {
		edit func(ref scriptRef) (scriptRef, map[string]any) // the reference of the claim and the answer of the center
	}{
		"other content under the right digest": {func(ref scriptRef) (scriptRef, map[string]any) {
			a := fetched(ref, content)
			a["content"] = "echo other\n"
			a["size"] = len(content)
			return ref, a
		}},
		"other content of the same size": {func(ref scriptRef) (scriptRef, map[string]any) {
			a := fetched(ref, content)
			a["content"] = "echo FETCHED\n"
			return ref, a
		}},
		"the answer names another digest": {func(ref scriptRef) (scriptRef, map[string]any) {
			a := fetched(ref, content)
			a["sha256"] = digestHex([]byte("x"))
			return ref, a
		}},
		"the answer names another interpreter": {func(ref scriptRef) (scriptRef, map[string]any) {
			a := fetched(ref, content)
			a["interpreter"] = "bash"
			return ref, a
		}},
		"the answer's size differs": {func(ref scriptRef) (scriptRef, map[string]any) {
			a := fetched(ref, content)
			a["size"] = len(content) + 1
			return ref, a
		}},
		"the claim's size differs": {func(ref scriptRef) (scriptRef, map[string]any) {
			r := ref
			r.Size++
			return r, fetched(ref, content)
		}},
		"the claim's digest differs": {func(ref scriptRef) (scriptRef, map[string]any) {
			r := ref
			r.SHA256 = digestHex([]byte("not this"))
			return r, fetched(ref, content)
		}},
		"the answer is for another version": {func(ref scriptRef) (scriptRef, map[string]any) {
			a := fetched(ref, content)
			a["script_version_id"] = "10000000-0000-4000-8000-0000000000e2"
			return ref, a
		}},
		"the answer has another protocol version": {func(ref scriptRef) (scriptRef, map[string]any) {
			a := fetched(ref, content)
			a["protocol_version"] = 2
			return ref, a
		}},
		"the answer has an unknown member": {func(ref scriptRef) (scriptRef, map[string]any) {
			a := fetched(ref, content)
			a["command"] = "/bin/sh"
			return ref, a
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newScriptRunner(t, nil)
			_, ref := s.plan(content)
			claim, answer := tc.edit(ref)
			server := &fetchServer{reply: func(string) (int, any) { return http.StatusOK, answer }}
			s.client = testHTTPS(t, server.handler(t))
			if got, err := s.scriptContent(t.Context(), claim); err == nil {
				t.Fatalf("accepted %q", got)
			}
			if server.count() != 1 {
				t.Fatalf("fetches: %d", server.count())
			}
			entries, _ := os.ReadDir(s.cache.dir)
			if len(entries) != 0 {
				t.Fatalf("something was cached: %v", entries)
			}
			if _, ok := s.cache.get(digestHex([]byte(content))); ok {
				t.Fatal("cached")
			}
		})
	}
}

func TestScriptContentFetchFailures(t *testing.T) {
	const content = "echo fetched\n"
	for name, status := range map[string]int{"not found": http.StatusNotFound, "revoked": http.StatusConflict, "server error": http.StatusInternalServerError} {
		s := newScriptRunner(t, nil)
		_, ref := s.plan(content)
		server := &fetchServer{reply: func(string) (int, any) { return status, map[string]any{"code": "script_revoked"} }}
		s.client = testHTTPS(t, server.handler(t))
		if _, err := s.scriptContent(t.Context(), ref); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// A bad version id never leaves the machine.
	s := newScriptRunner(t, nil)
	server := &fetchServer{reply: func(string) (int, any) { return http.StatusOK, nil }}
	s.client = testHTTPS(t, server.handler(t))
	for _, id := range []string{"", "../x", "not-a-uuid", strings.ToUpper(scriptVersion)} {
		if _, err := s.api().fetchScript(t.Context(), id); err == nil {
			t.Errorf("fetchScript(%q) accepted", id)
		}
	}
	if server.count() != 0 {
		t.Fatalf("requests sent: %d", server.count())
	}
	// An answer above the bound is refused.
	_, ref := s.plan(content)
	big := fetched(ref, strings.Repeat("x", maxFetchBytes))
	server = &fetchServer{reply: func(string) (int, any) { return http.StatusOK, big }}
	s.client = testHTTPS(t, server.handler(t))
	if _, err := s.scriptContent(t.Context(), ref); err == nil {
		t.Fatal("an oversized answer was accepted")
	}
}

func TestScriptCachedThroughPrepareManagedFetchPath(t *testing.T) {
	const content = "echo fetched\n"
	s := newScriptRunner(t, nil)
	p, ref := s.plan(content)
	server := &fetchServer{reply: func(string) (int, any) { return http.StatusOK, fetched(ref, content) }}
	s.client = testHTTPS(t, server.handler(t))
	q, refused := s.prepareManaged(t.Context(), p)
	if refused != nil || string(q.content) != content || server.count() != 1 {
		t.Fatalf("%+v %+v calls=%d", q, refused, server.count())
	}
	// A Local tick never fetches: with the entry gone it is policy_denied and the center is not asked.
	if err := os.Remove(filepath.Join(s.cache.dir, ref.SHA256)); err != nil {
		t.Fatal(err)
	}
	p.cacheOnly = true
	_, refused = s.prepareManaged(t.Context(), p)
	wantDenied(t, refused, "")
	if server.count() != 1 {
		t.Fatal("a cache-only preparation fetched")
	}
	// A refused fetch gives policy_denied for the attempt.
	p.cacheOnly = false
	server.mu.Lock()
	server.reply = func(string) (int, any) {
		a := fetched(ref, content)
		a["content"] = "echo tampered\n"
		return http.StatusOK, a
	}
	server.mu.Unlock()
	_, refused = s.prepareManaged(t.Context(), p)
	wantDenied(t, refused, "")
}

// --- the heartbeat advertisement -----------------------------------------------------------------------------------

func hasCapability(caps []string, name string) bool {
	for _, c := range caps {
		if c == name {
			return true
		}
	}
	return false
}

func TestAdvertisementOfAMachineThatDidNotOptIn(t *testing.T) {
	s := newScriptRunner(t, func(e *executionConfig) { *e = executionConfig{CentralSlots: 2} })
	caps, profile := s.advertisement()
	if hasCapability(caps, managedScriptCapability) || !hasCapability(caps, slotsCapability) {
		t.Fatalf("capabilities %v", caps)
	}
	data, _ := json.Marshal(profile)
	if string(data) != `{"slots":2,"max_run_seconds":21600}` {
		t.Fatalf("profile %s: a machine that did not opt in sends exactly what earlier releases sent", data)
	}
	// Even with a launcher that answers.
	s.managed.available.Store(true)
	if caps, profile = s.advertisement(); hasCapability(caps, managedScriptCapability) || profile.Launcher != nil || profile.Root != nil {
		t.Fatalf("%v %+v", caps, profile)
	}
}

func TestAdvertisementOfAWorkingLauncher(t *testing.T) {
	s := newScriptRunner(t, func(e *executionConfig) {
		e.Interpreters = map[string]string{"sh": trustedShell(t), "bash": trustedShell(t), "python3": "/nonexistent/python3"}
	})
	caps, profile := s.advertisement()
	if !hasCapability(caps, managedScriptCapability) {
		t.Fatalf("capabilities %v", caps)
	}
	if profile.Launcher == nil || !*profile.Launcher || profile.Root == nil || !*profile.Root || profile.ManagedScripts == nil || !*profile.ManagedScripts {
		t.Fatalf("profile %+v", profile)
	}
	if !reflect.DeepEqual(profile.Interpreters, []string{"bash", "sh"}) {
		t.Fatalf("interpreters %v: only those that pass trustedExecutable, sorted", profile.Interpreters)
	}
	if !reflect.DeepEqual(profile.Accounts, []string{"backup", "etl"}) {
		t.Fatalf("accounts %v: root is never an account", profile.Accounts)
	}
	data, _ := json.Marshal(profile)
	for _, want := range []string{`"launcher":true`, `"root":true`, `"managed_scripts":true`, `"interpreters":["bash","sh"]`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%s lacks %s", data, want)
		}
	}
	// No allow_root: root is false (present, not omitted).
	s.config.Execution.AllowRoot = nil
	_, profile = s.advertisement()
	if profile.Root == nil || *profile.Root {
		t.Fatalf("root %v", profile.Root)
	}
	data, _ = json.Marshal(profile)
	if !strings.Contains(string(data), `"root":false`) {
		t.Fatalf("profile %s", data)
	}
}

func TestAdvertisementFollowsTheKillSwitchesAndTheLauncher(t *testing.T) {
	s := newScriptRunner(t, nil)
	// deny-scripts: no managed scripts, no capability; root stays.
	write(t, s.dir, denyScriptsFile)
	s.checkKillSwitches()
	caps, profile := s.advertisement()
	if hasCapability(caps, managedScriptCapability) || !hasCapability(caps, taskLauncherCapability) || *profile.ManagedScripts || !*profile.Root || !*profile.Launcher {
		t.Fatalf("deny-scripts (root catalog keeps task_launcher/1): %v %+v", caps, profile)
	}
	remove(t, s.dir, denyScriptsFile)
	// deny-root: root false, scripts stay.
	write(t, s.dir, denyRootFile)
	s.checkKillSwitches()
	caps, profile = s.advertisement()
	if !hasCapability(caps, managedScriptCapability) || !*profile.ManagedScripts || *profile.Root {
		t.Fatalf("deny-root: %v %+v", caps, profile)
	}
	remove(t, s.dir, denyRootFile)
	s.checkKillSwitches()
	if caps, profile = s.advertisement(); !hasCapability(caps, managedScriptCapability) || !*profile.Root {
		t.Fatalf("switches off: %v %+v", caps, profile)
	}
	// The launcher goes away: launcher false, root false, no capability.
	s.managed.setAvailable(false, "list failed")
	caps, profile = s.advertisement()
	if hasCapability(caps, managedScriptCapability) || hasCapability(caps, taskLauncherCapability) || *profile.Launcher || *profile.Root || !*profile.ManagedScripts {
		t.Fatalf("launcher down: %v %+v", caps, profile)
	}
	// No managed executor at all (the launcher was never started).
	s.managed = nil
	if caps, profile = s.advertisement(); hasCapability(caps, managedScriptCapability) || *profile.Launcher {
		t.Fatalf("no executor: %v %+v", caps, profile)
	}
	// No interpreter that passes the checks: no capability, whatever else is true.
	s2 := newScriptRunner(t, func(e *executionConfig) { e.Interpreters = map[string]string{"sh": "/nonexistent/sh"} })
	if caps, profile = s2.advertisement(); hasCapability(caps, managedScriptCapability) || len(profile.Interpreters) != 0 {
		t.Fatalf("no trusted interpreter: %v %+v", caps, profile)
	}
	// Root only (managed_scripts false) is an opt-in too, without the script capability.
	s3 := newScriptRunner(t, func(e *executionConfig) { e.ManagedScripts = false })
	caps, profile = s3.advertisement()
	if hasCapability(caps, managedScriptCapability) || !hasCapability(caps, taskLauncherCapability) || *profile.ManagedScripts || !*profile.Root || !*profile.Launcher {
		t.Fatalf("root only (task_launcher/1 for the claim's job_id): %v %+v", caps, profile)
	}
}

func TestHeartbeatBodyCarriesTheAdvertisement(t *testing.T) {
	s := newScriptRunner(t, nil)
	var mu sync.Mutex
	var bodies []map[string]any
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	client.capabilities = []string{"stale"}
	client.profile = &heartbeatProfile{Slots: 99}
	client.advertise = s.advertisement
	s.client = client
	if err := client.heartbeat(t.Context(), []heartbeatTask{}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	caps, _ := bodies[0]["capabilities"].([]any)
	profile, _ := bodies[0]["profile"].(map[string]any)
	if !reflect.DeepEqual(caps, []any{slotsCapability, longRunCapability, cancelSignalCapability, taskLauncherCapability, managedScriptCapability, catalogRootCapability, catalogDigestCapability, rootWithheldCapability}) {
		t.Fatalf("capabilities %v", caps)
	}
	if profile["launcher"] != true || profile["root"] != true || profile["slots"] != float64(1) || profile["managed_scripts"] != true {
		t.Fatalf("profile %v", profile)
	}
}

func TestCatalogRootEntriesAreOfferedOnlyWhileTheLauncherWorks(t *testing.T) {
	s := newScriptRunner(t, nil)
	s.config.Tasks = []task{
		{ID: "plain", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/dash", WorkingDir: "/", UID: 65534, GID: 65534, TimeoutSeconds: 60},
		{ID: "rooted", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/dash", WorkingDir: "/", UID: 0, GID: 0, TimeoutSeconds: 60},
	}
	ids := func() []string {
		var out []string
		for _, k := range s.catalogKeys() {
			out = append(out, k.ID)
		}
		return out
	}
	if got := ids(); !reflect.DeepEqual(got, []string{"plain", "rooted"}) {
		t.Fatalf("working launcher: %v", got)
	}
	s.managed.setAvailable(false, "down")
	if got := ids(); !reflect.DeepEqual(got, []string{"plain"}) {
		t.Fatalf("launcher down: %v", got)
	}
	s.managed.setAvailable(true, "")
	write(t, s.dir, denyRootFile)
	s.checkKillSwitches()
	if got := ids(); !reflect.DeepEqual(got, []string{"plain"}) {
		t.Fatalf("deny-root: %v", got)
	}
	s.config.Execution.AllowRoot = nil // without the opt-in a uid 0 entry is no root entry of this machine
	if s.catalogViaLauncher(s.config.Tasks[1]) {
		t.Fatal("a root entry runs through the launcher in process only with allow_root")
	}
}

// L2 at runner start: what the host checks disabled is refused before anything starts, with a log that says why,
// and is not advertised; everything else keeps running.
func TestHostRefusalsDisableOnlyTheirPart(t *testing.T) {
	s := newScriptRunner(t, nil)
	s.cached(t, "exit 0")
	entry := task{ID: "rooted", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/true", WorkingDir: "/srv/rw", UID: 0, GID: 0, TimeoutSeconds: 60}
	plain := task{ID: "plain", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/true", WorkingDir: "/", UID: 65534, GID: 65534, TimeoutSeconds: 60}
	s.config.Tasks = []task{entry, plain}
	s.config.refused = hostRefusals{accounts: map[string]string{"backup": "uid 1901 holds the group docker"},
		catalog: map[taskKey]string{entry.key(): "the root working directory /srv/rw is writable"}, rootDir: "the root working directory /srv/x is writable"}

	p, _ := s.plan("exit 0")
	_, refused := s.prepareManaged(t.Context(), p)
	wantDenied(t, refused, reasonConfigRefused)
	if !strings.Contains(refused.log, "config_refused") || !strings.Contains(refused.log, "group docker") {
		t.Fatalf("log %q", refused.log)
	}
	p.runAs = "etl" // another account is not affected
	if _, refused := s.prepareManaged(t.Context(), p); refused != nil {
		t.Fatalf("etl: %+v", refused)
	}
	p.runAs = runAsRoot
	_, refused = s.prepareManaged(t.Context(), p)
	wantDenied(t, refused, reasonConfigRefused)
	_, refused = s.prepareManaged(t.Context(), managedPlan{id: managedAttempt, jobID: execJob, runAs: runAsRoot, catalog: &entry, limit: time.Minute})
	wantDenied(t, refused, reasonConfigRefused)
	if r := s.refusedEntry(managedAttempt, plain); r != nil {
		t.Fatalf("plain entry refused: %+v", r)
	}

	_, profile := s.advertisement()
	if !reflect.DeepEqual(profile.Accounts, []string{"etl"}) || profile.Root == nil || *profile.Root {
		t.Fatalf("accounts %v root %v", profile.Accounts, profile.Root)
	}
	if s.catalogUsable(entry) || !s.catalogUsable(plain) {
		t.Fatal("only the refused catalog entry is withheld")
	}
	// A started Central attempt ends failed (no reason goes with it) and keeps the log.
	if got := startedOutcome(*refused); got.status != "failed" || got.reason != "" || got.log != refused.log {
		t.Fatalf("started outcome %+v", got)
	}
	for reason, want := range map[string]string{reasonConfigRefused: reasonConfigRefused, "runner_internal": "", reasonKillSwitch: reasonKillSwitch,
		reasonLauncherUnavailable: reasonLauncherUnavailable, reasonDraining: reasonDraining, "": ""} {
		if got := serverReason(reason); got != want {
			t.Errorf("serverReason(%q)=%q, want %q", reason, got, want)
		}
	}
}
