package main

import (
	"context"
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

// --- assignment validation -----------------------------------------------------------------------------------------

func scriptOffer(n int) assignment {
	ref := scriptRef{VersionID: scriptVersion, SHA256: digestHex([]byte("echo hi\n")), Interpreter: "bash", Size: 8}
	scheduled := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	return assignment{attemptRef: attemptN(n), PolicyID: "policy", PolicyVersion: "1", ExpiresAt: time.Now().Add(maxLease),
		TaskKind: taskKindScript, Script: &ref, RunAs: "backup", Arguments: json.RawMessage(`{"x":"1","n":42,"on":true}`),
		JobID: execJob, ScheduledFor: &scheduled}
}

func TestScriptAssignmentValidation(t *testing.T) {
	b := testBinding()
	if err := scriptOffer(1).validate(b); err != nil {
		t.Fatalf("a script claim: %v", err)
	}
	for name, edit := range map[string]func(a *assignment){
		"run as root":              func(a *assignment) { a.RunAs = runAsRoot },
		"no arguments":             func(a *assignment) { a.Arguments = nil },
		"no job id":                func(a *assignment) { a.JobID = "" },
		"sh interpreter":           func(a *assignment) { a.Script.Interpreter = "sh" },
		"python3 interpreter":      func(a *assignment) { a.Script.Interpreter = "python3" },
		"empty arguments":          func(a *assignment) { a.Arguments = json.RawMessage(`{}`) },
		"largest script":           func(a *assignment) { a.Script.Size = maxScriptBytes },
		"a run maximum":            func(a *assignment) { a.MaxRunSeconds = 7200 },
		"account name with a dash": func(a *assignment) { a.RunAs = "db-backup_1" },
	} {
		a := scriptOffer(1)
		edit(&a)
		if err := a.validate(b); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, edit := range map[string]func(a *assignment){
		"task_id present with a script":      func(a *assignment) { a.TaskID = "demo" },
		"task_version present with a script": func(a *assignment) { a.TaskVersion = "1" },
		"sha256 upper case":                  func(a *assignment) { a.Script.SHA256 = strings.ToUpper(a.Script.SHA256) },
		"sha256 too short":                   func(a *assignment) { a.Script.SHA256 = a.Script.SHA256[:63] },
		"sha256 not hex":                     func(a *assignment) { a.Script.SHA256 = strings.Repeat("z", 64) },
		"unknown interpreter":                func(a *assignment) { a.Script.Interpreter = "perl" },
		"empty interpreter":                  func(a *assignment) { a.Script.Interpreter = "" },
		"interpreter is a path":              func(a *assignment) { a.Script.Interpreter = "/bin/sh" },
		"run_as catalog":                     func(a *assignment) { a.RunAs = runAsCatalog },
		"run_as empty":                       func(a *assignment) { a.RunAs = "" },
		"run_as with upper case":             func(a *assignment) { a.RunAs = "Backup" },
		"run_as with a slash":                func(a *assignment) { a.RunAs = "a/b" },
		"arguments as an array":              func(a *assignment) { a.Arguments = json.RawMessage(`[1]`) },
		"arguments as null":                  func(a *assignment) { a.Arguments = json.RawMessage(`null`) },
		"arguments with a float":             func(a *assignment) { a.Arguments = json.RawMessage(`{"a":1.5}`) },
		"arguments with a nested object":     func(a *assignment) { a.Arguments = json.RawMessage(`{"a":{"b":1}}`) },
		"arguments with a bad name":          func(a *assignment) { a.Arguments = json.RawMessage(`{"A":1}`) },
		"no script":                          func(a *assignment) { a.Script = nil },
		"script version not a UUID":          func(a *assignment) { a.Script.VersionID = "v1" },
		"script size 0":                      func(a *assignment) { a.Script.Size = 0 },
		"script size above 256 KiB":          func(a *assignment) { a.Script.Size = maxScriptBytes + 1 },
		"unknown task kind":                  func(a *assignment) { a.TaskKind = "shell" },
		"job id not a UUID":                  func(a *assignment) { a.JobID = "job" },
		"run maximum below the minimum":      func(a *assignment) { a.MaxRunSeconds = 30 },
		"no policy":                          func(a *assignment) { a.PolicyID = "" },
	} {
		a := scriptOffer(1)
		edit(&a)
		if err := a.validate(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A catalog claim keeps exactly its older shape: script members are refused, absence of task_kind means catalog.
	catalog := assignment{attemptRef: attemptN(1), TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "1", ExpiresAt: time.Now().Add(maxLease)}
	if err := catalog.validate(b); err != nil || catalog.script() {
		t.Fatalf("catalog: %v", err)
	}
	for name, edit := range map[string]func(a *assignment){
		"script":    func(a *assignment) { a.Script = &scriptRef{} },
		"run_as":    func(a *assignment) { a.RunAs = "backup" },
		"arguments": func(a *assignment) { a.Arguments = json.RawMessage(`{}`) },
		"no task":   func(a *assignment) { a.TaskID = "" },
	} {
		a := catalog
		edit(&a)
		if err := a.validate(b); err == nil {
			t.Errorf("a catalog claim with %s: accepted", name)
		}
	}
	// A claim for another binding is refused, script or not.
	other := scriptOffer(1)
	other.ScopeID = "10000000-0000-4000-8000-000000000009"
	if err := other.validate(b); err == nil {
		t.Error("a script claim of another scope was accepted")
	}
}

// --- the Central path ---------------------------------------------------------------------------------------------

type managedHook struct {
	mu    sync.Mutex
	calls []managedRequest
	out   outcome
	ran   chan struct{}
}

func (h *managedHook) run(_ context.Context, q managedRequest) outcome {
	h.mu.Lock()
	h.calls = append(h.calls, q)
	out := h.out
	h.mu.Unlock()
	return out
}

func (h *managedHook) requests() []managedRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]managedRequest(nil), h.calls...)
}

// centralStub wraps the fake Central server of the slots tests: it counts the operations and can serve the script fetch.
type centralStub struct {
	*fakeCentral
	mu     sync.Mutex
	counts map[string]int
	fetch  *fetchServer
	// result, when set, answers result requests before the fake does (it sees the decoded body).
	result func(body map[string]any) (int, any, bool)
}

func (c *centralStub) handler(t *testing.T) http.HandlerFunc {
	inner := c.fakeCentral.handler()
	return func(w http.ResponseWriter, req *http.Request) {
		action := filepath.Base(req.URL.Path)
		if strings.Contains(req.URL.Path, "/scripts/") {
			action = "fetch"
		}
		c.mu.Lock()
		c.counts[action]++
		c.mu.Unlock()
		if action == "fetch" {
			if c.fetch == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			c.fetch.handler(t)(w, req)
			return
		}
		if action == "result" && c.result != nil {
			var body map[string]any
			_ = json.NewDecoder(req.Body).Decode(&body)
			if status, payload, handled := c.result(body); handled {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(status)
				if payload != nil {
					_ = json.NewEncoder(w).Encode(payload)
				}
				return
			}
			// Give the fake the body again.
			encoded, _ := json.Marshal(body)
			req.Body = readCloser{strings.NewReader(string(encoded))}
		}
		inner(w, req)
	}
}

type readCloser struct{ *strings.Reader }

func (readCloser) Close() error { return nil }

func (c *centralStub) count(action string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[action]
}

type centralScriptRun struct {
	*scriptRunner
	stub *centralStub
	hook *managedHook
}

func newCentralScriptRun(t *testing.T, offer assignment, edit func(e *executionConfig)) *centralScriptRun {
	t.Helper()
	s := newScriptRunner(t, edit)
	stub := &centralStub{fakeCentral: &fakeCentral{t: t, offers: []assignment{offer}}, counts: map[string]int{}}
	client := testHTTPS(t, stub.handler(t))
	client.capabilities = []string{slotsCapability, longRunCapability, managedScriptCapability}
	client.profile = &heartbeatProfile{Slots: 1, MaxRunSeconds: 21600}
	hook := &managedHook{out: outcome{status: "succeeded", exitCode: ptrInt(0), log: "done\n"}}
	s.client, s.state, s.jitter, s.runManaged = client, &stateStore{dir: t.TempDir()}, func() float64 { return 0 }, hook.run
	return &centralScriptRun{scriptRunner: s, stub: stub, hook: hook}
}

// drive claims, runs and reports one attempt.
func (c *centralScriptRun) drive(t *testing.T) resultReport {
	t.Helper()
	c.runner.mustCycle(t, t.Context())
	c.wait()
	c.runner.mustCycle(t, t.Context())
	c.stub.fakeCentral.mu.Lock()
	defer c.stub.fakeCentral.mu.Unlock()
	if len(c.stub.fakeCentral.results) != 1 {
		t.Fatalf("results: %+v", c.stub.fakeCentral.results)
	}
	return c.stub.fakeCentral.results[0]
}

func TestCentralScriptClaimIsPreparedRunAndReported(t *testing.T) {
	const content = "echo hi\n"
	offer := scriptOffer(1)
	offer.Script.SHA256, offer.Script.Size = digestHex([]byte(content)), len(content)
	offer.MaxRunSeconds = 600
	c := newCentralScriptRun(t, offer, nil)
	c.cached(t, content)
	c.hook.out = outcome{status: "failed", exitCode: ptrInt(7), log: "boom\n", reason: reasonKillSwitch}

	got := c.drive(t)
	if got.Status != "failed" || got.Reason != reasonKillSwitch || got.ExitCode == nil || *got.ExitCode != 7 || got.Log != "boom\n" || got.AttemptID != offer.AttemptID {
		t.Fatalf("reported %+v", got)
	}
	reqs := c.hook.requests()
	if len(reqs) != 1 {
		t.Fatalf("runManaged calls: %d", len(reqs))
	}
	args := map[string]any{"x": "1", "n": int64(42), "on": true}
	want := managedRequest{id: offer.AttemptID, jobID: execJob, script: true, account: "backup", content: []byte(content), path: c.sh,
		args: []string{"--noprofile", "--norc"}, dir: "/var/lib/backup", limit: 600 * time.Second, logLimit: 4096, patterns: defaultRedaction,
		env: scriptEnvironment("/home-of-backup", map[string]string{"CRONHUB_JOB_ID": execJob, "CRONHUB_EXECUTION_ID": offer.ExecutionID,
			"CRONHUB_ATTEMPT_ID": offer.AttemptID, "CRONHUB_SCHEDULED_FOR": "2026-12-24T10:00:00Z"}, args)}
	if !reflect.DeepEqual(reqs[0], want) {
		t.Fatalf("got\n%+v\nwant\n%+v", reqs[0], want)
	}
	for _, e := range reqs[0].env {
		if strings.HasPrefix(e, "CRONHUB_PARAM_") && e != "CRONHUB_PARAM_N=42" && e != "CRONHUB_PARAM_ON=true" && e != "CRONHUB_PARAM_X=1" {
			t.Fatalf("unexpected parameter variable %q", e)
		}
	}
	if c.stub.count("start") != 1 || c.stub.count("fetch") != 0 {
		t.Fatalf("start=%d fetch=%d: a cached script is not fetched", c.stub.count("start"), c.stub.count("fetch"))
	}
}

func TestCentralScriptIsFetchedVerifiedAndCached(t *testing.T) {
	const content = "echo fetched\n"
	offer := scriptOffer(1)
	offer.Script.SHA256, offer.Script.Size = digestHex([]byte(content)), len(content)
	c := newCentralScriptRun(t, offer, nil)
	c.stub.fetch = &fetchServer{reply: func(string) (int, any) { return http.StatusOK, fetched(*offer.Script, content) }}
	if got := c.drive(t); got.Status != "succeeded" || got.Reason != "" {
		t.Fatalf("reported %+v", got)
	}
	if reqs := c.hook.requests(); len(reqs) != 1 || string(reqs[0].content) != content {
		t.Fatalf("requests %+v", reqs)
	}
	if _, ok := c.cache.get(offer.Script.SHA256); !ok {
		t.Fatal("the fetched script is cached")
	}
}

func TestCentralPolicyDeniedBeforeStartNeverStartsOrCallsRunManaged(t *testing.T) {
	const content = "echo hi\n"
	for _, tc := range []struct {
		name   string
		offer  func(a *assignment)
		setup  func(c *centralScriptRun)
		reason string
	}{
		{"deny-scripts file", nil, func(c *centralScriptRun) { write(t, c.dir, denyScriptsFile) }, reasonKillSwitch},
		{"deny-root file for root", func(a *assignment) { a.RunAs = runAsRoot }, func(c *centralScriptRun) { write(t, c.dir, denyRootFile) }, reasonKillSwitch},
		{"launcher unavailable", nil, func(c *centralScriptRun) { c.managed.setAvailable(false, "no socket") }, reasonLauncherUnavailable},
		{"account not configured", func(a *assignment) { a.RunAs = "ghost" }, nil, ""},
		{"root not allowed here", func(a *assignment) { a.RunAs = runAsRoot }, func(c *centralScriptRun) { c.config.Execution.AllowRoot = nil }, ""},
		{"interpreter not configured", nil, func(c *centralScriptRun) { delete(c.config.Execution.Interpreters, "bash") }, ""},
		{"not cached and the center refuses the fetch", nil, func(c *centralScriptRun) {
			if err := os.Remove(filepath.Join(c.cache.dir, digestHex([]byte(content)))); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"no job id in the claim", func(a *assignment) { a.JobID = "" }, nil, ""},
		{"unparseable arguments never get that far", nil, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			offer := scriptOffer(1)
			offer.Script.SHA256, offer.Script.Size = digestHex([]byte(content)), len(content)
			if tc.offer != nil {
				tc.offer(&offer)
			}
			c := newCentralScriptRun(t, offer, nil)
			c.cached(t, content)
			if tc.setup != nil {
				tc.setup(c)
			}
			if tc.name == "unparseable arguments never get that far" {
				// The claim itself is refused by validation, so nothing is started and nothing is run either.
				bad := offer
				bad.Arguments = json.RawMessage(`{"a":1.5}`)
				c.stub.fakeCentral.offers = []assignment{bad}
				if _, err := c.client.claim(t.Context(), nil); err == nil {
					t.Fatal("a claim with unparseable arguments was accepted")
				}
				if c.stub.count("start") != 0 || len(c.hook.requests()) != 0 {
					t.Fatal("started")
				}
				return
			}
			got := c.drive(t)
			if got.Status != "policy_denied" || got.Reason != tc.reason {
				t.Fatalf("reported %+v, want policy_denied with reason %q", got, tc.reason)
			}
			if c.stub.count("start") != 0 {
				t.Fatalf("the start was requested %d times for a refused attempt", c.stub.count("start"))
			}
			if n := len(c.hook.requests()); n != 0 {
				t.Fatalf("runManaged was called %d times", n)
			}
			if ops := c.launcher.ops(); len(ops) != 0 {
				t.Fatalf("the launcher was called: %v", ops)
			}
		})
	}
}

func TestCentralFetchMismatchIsPolicyDeniedAndNeverCached(t *testing.T) {
	const content = "echo hi\n"
	offer := scriptOffer(1)
	offer.Script.SHA256, offer.Script.Size = digestHex([]byte(content)), len(content)
	c := newCentralScriptRun(t, offer, nil)
	tampered := fetched(*offer.Script, content)
	tampered["content"] = "echo HI!\n"
	c.stub.fetch = &fetchServer{reply: func(string) (int, any) { return http.StatusOK, tampered }}
	if got := c.drive(t); got.Status != "policy_denied" || got.Reason != "" {
		t.Fatalf("reported %+v", got)
	}
	if c.stub.count("start") != 0 || len(c.hook.requests()) != 0 {
		t.Fatal("a script that does not match its digest must not be started")
	}
	if entries, _ := os.ReadDir(c.cache.dir); len(entries) != 0 {
		t.Fatalf("cached: %v", entries)
	}
}

func TestResultIsRetriedWithoutReasonWhenTheServerDoesNotKnowIt(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		if _, has := body["reason"]; has {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "status": 422,
				"errors": []map[string]any{{"pointer": "/reason", "code": "unknown_field"}}})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	report := resultReport{attemptRef: attemptN(1), EventID: "10000000-0000-4000-8000-0000000000f1", Status: "failed", Reason: reasonKillSwitch, Log: "x"}
	if err := client.report(t.Context(), report); err != nil {
		t.Fatalf("the result must be delivered without the reason: %v", err)
	}
	mu.Lock()
	if len(bodies) != 2 || bodies[0]["reason"] != reasonKillSwitch {
		t.Fatalf("bodies %v", bodies)
	}
	if _, has := bodies[1]["reason"]; has || bodies[1]["status"] != "failed" || bodies[1]["event_id"] != report.EventID || bodies[1]["log"] != "x" {
		t.Fatalf("the retry must be the same result without the reason: %v", bodies[1])
	}
	bodies = nil
	mu.Unlock()
	if !client.noReason.Load() {
		t.Fatal("the client must remember that the server does not know the reason")
	}
	// The next result is sent without the field at once.
	report.EventID = "10000000-0000-4000-8000-0000000000f2"
	if err := client.report(t.Context(), report); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 {
		t.Fatalf("one request expected, got %d", len(bodies))
	}
	if _, has := bodies[0]["reason"]; has {
		t.Fatal("a client that learned the server's limits still sent the reason")
	}
}

func TestOtherRefusalsDoNotMakeTheClientDropTheReason(t *testing.T) {
	for name, tc := range map[string]struct {
		status  int
		payload map[string]any
	}{
		"422 about another field": {http.StatusUnprocessableEntity, map[string]any{"code": "validation_failed", "errors": []map[string]any{{"pointer": "/status", "code": "invalid_format"}}}},
		"422 without errors":      {http.StatusUnprocessableEntity, map[string]any{"code": "validation_failed"}},
		"409":                     {http.StatusConflict, map[string]any{"code": "conflict"}},
		"503":                     {http.StatusServiceUnavailable, nil},
	} {
		var mu sync.Mutex
		requests := 0
		client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			requests++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(tc.status)
			if tc.payload != nil {
				_ = json.NewEncoder(w).Encode(tc.payload)
			}
		})
		err := client.report(t.Context(), resultReport{attemptRef: attemptN(1), EventID: "10000000-0000-4000-8000-0000000000f1", Status: "failed", Reason: reasonKillSwitch})
		mu.Lock()
		n := requests
		mu.Unlock()
		if err == nil || n != 1 || client.noReason.Load() {
			t.Errorf("%s: err=%v requests=%d noReason=%t", name, err, n, client.noReason.Load())
		}
	}
	// An unknown_field refusal of a result that carried no reason is not about the reason: no retry.
	requests := 0
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "errors": []map[string]any{{"pointer": "/log", "code": "unknown_field"}}})
	})
	if err := client.report(t.Context(), resultReport{attemptRef: attemptN(1), EventID: "10000000-0000-4000-8000-0000000000f1", Status: "succeeded"}); err == nil || requests != 1 {
		t.Fatalf("err=%v requests=%d", err, requests)
	}
}

func TestLocalReportIsRetriedWithoutReasonToo(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		if _, has := body["reason"]; has {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "errors": []map[string]any{{"pointer": "/reason", "code": "unknown_field"}}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "recorded"})
	})
	report := localReport{binding: testBinding(), JobID: testJob, RevisionID: testRevision, EventID: "10000000-0000-4000-8000-0000000000f3",
		ScheduledFor: time.Date(2026, 3, 2, 10, 2, 0, 0, time.UTC), Status: "policy_denied", Reason: reasonLauncherUnavailable}
	if err := client.localReport(t.Context(), report); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || bodies[0]["reason"] != reasonLauncherUnavailable {
		t.Fatalf("bodies %v", bodies)
	}
	if _, has := bodies[1]["reason"]; has || bodies[1]["status"] != "policy_denied" {
		t.Fatalf("retry %v", bodies[1])
	}
	if !client.noReason.Load() {
		t.Fatal("remembered")
	}
}

// --- the Local path -----------------------------------------------------------------------------------------------

type localScriptFixture struct {
	*localFixture
	sh     string
	hook   *managedHook
	fetch  *fetchServer
	launch *fakeLauncher
	// grant lets a test change the script grant before its digest is computed.
	grant func(g *localGrant)
	// content is what the grant's script holds.
	content string
	ref     scriptRef
}

func newLocalScriptFixture(t *testing.T) *localScriptFixture {
	t.Helper()
	const content = "echo local\n"
	f := &localScriptFixture{localFixture: newLocalFixture(t), sh: trustedShell(t), launch: &fakeLauncher{}, content: content}
	f.ref = scriptRef{VersionID: scriptVersion, SHA256: digestHex([]byte(content)), Interpreter: "bash", Size: len(content)}
	r := f.r
	r.config.Execution = executionConfig{ManagedScripts: true, Interpreters: map[string]string{"bash": f.sh, "sh": f.sh},
		Accounts:  []account{{Name: "backup", UID: 1901, GID: 1901, WorkingDir: "/var/lib/backup"}},
		AllowRoot: &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}}
	r.cache = newScriptCache(f.dir, time.Now)
	r.local = f.s // run() sets it in production; the cache eviction reads the held grants through it
	r.switches = &killSwitches{dir: t.TempDir()}
	r.managed = newManagedExec(f.launch, nil)
	r.managed.available.Store(true)
	f.hook = &managedHook{out: outcome{status: "succeeded", exitCode: ptrInt(0), log: "ok\n"}}
	r.runManaged = f.hook.run
	center := f.center
	f.fetch = &fetchServer{reply: func(string) (int, any) { return http.StatusOK, fetched(f.ref, f.content) }}
	r.client = testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/local/sync"):
			center.mu.Lock()
			defer center.mu.Unlock()
			server := center.now().Add(center.skew)
			grants := []localGrant{}
			if center.state != "" {
				g := f.scriptGrant()
				if center.state != "stop" && center.state != "offer" {
					g.EffectiveFrom, g.ValidForSeconds = server, &center.validFor
				}
				if center.state == "stop" {
					g = localGrant{JobID: testJob, RevisionID: testRevision, State: "stop"}
				}
				grants = append(grants, g)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"protocol_version": 1, "server_time": server, "grants": grants})
		case strings.Contains(req.URL.Path, "/scripts/"):
			f.fetch.handler(t)(w, req)
		default:
			center.handle(t, r)(w, req)
		}
	})
	r.client.capabilities = []string{localCapability}
	return f
}

// scriptGrant is the grant the center sends for the fixture's script job, with a correct digest.
func (f *localScriptFixture) scriptGrant() localGrant {
	maxRun := 3600
	g := localGrant{JobID: testJob, RevisionID: testRevision, State: f.center.state, Schedule: "* * * * *", Timezone: "UTC", Dialect: cronDialect,
		RulesVersion: cronRulesVersion, PolicyID: "policy", PolicyVersion: "1", OfflineTTL: 600, TaskKind: taskKindScript, Script: &f.ref,
		RunAs: "backup", Arguments: json.RawMessage(`{"mode":"fast"}`), MaxRunSeconds: &maxRun}
	if f.grant != nil {
		f.grant(&g)
	}
	g.Digest = localDigestOf(g)
	return g
}

func (f *localScriptFixture) offerOnly() {
	f.t.Helper()
	f.center.state = "offer"
	f.sync()
}

func (f *localScriptFixture) held() bool {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	return f.s.st.Jobs[testJob] != nil
}

func TestLocalScriptGrantIsAcceptedOnlyWhenCachedAndConfigured(t *testing.T) {
	parallel, four := policyParallel, 4
	for _, tc := range []struct {
		name   string
		setup  func(f *localScriptFixture)
		accept bool
		fetch  int // expected number of fetches
	}{
		{"cached", func(f *localScriptFixture) { f.cacheIt(t) }, true, 0},
		{"not cached: fetched, verified and cached first", nil, true, 1},
		{"not cached and the center refuses the fetch", func(f *localScriptFixture) {
			f.fetch.reply = func(string) (int, any) { return http.StatusNotFound, map[string]any{"code": "not_found"} }
		}, false, 1},
		{"not cached and the center sends other content", func(f *localScriptFixture) {
			f.fetch.reply = func(string) (int, any) { return http.StatusOK, fetched(f.ref, "echo other\n") }
		}, false, 1},
		{"cached entry of another size than the grant says", func(f *localScriptFixture) { f.cacheIt(t); f.ref.Size++ }, false, 0},
		{"account not configured", func(f *localScriptFixture) { f.cacheIt(t); f.grant = func(g *localGrant) { g.RunAs = "ghost" } }, false, 0},
		{"interpreter not configured", func(f *localScriptFixture) { f.cacheIt(t); delete(f.r.config.Execution.Interpreters, "bash") }, false, 0},
		{"managed_scripts off", func(f *localScriptFixture) { f.cacheIt(t); f.r.config.Execution.ManagedScripts = false }, false, 0},
		{"root without allow_root", func(f *localScriptFixture) {
			f.cacheIt(t)
			f.r.config.Execution.AllowRoot = nil
			f.grant = func(g *localGrant) { g.RunAs = runAsRoot }
		}, false, 0},
		{"root with allow_root", func(f *localScriptFixture) { f.cacheIt(t); f.grant = func(g *localGrant) { g.RunAs = runAsRoot } }, true, 0},
		{"root outside job_ids", func(f *localScriptFixture) {
			f.cacheIt(t)
			f.r.config.Execution.AllowRoot.JobIDs = []string{otherJob}
			f.grant = func(g *localGrant) { g.RunAs = runAsRoot }
		}, false, 0},
		{"a run maximum below the minimum", func(f *localScriptFixture) {
			f.cacheIt(t)
			f.grant = func(g *localGrant) { m := 30; g.MaxRunSeconds = &m }
		}, false, 0},
		{"no run maximum", func(f *localScriptFixture) { f.cacheIt(t); f.grant = func(g *localGrant) { g.MaxRunSeconds = nil } }, false, 0},
		{"invalid arguments", func(f *localScriptFixture) {
			f.cacheIt(t)
			f.grant = func(g *localGrant) { g.Arguments = json.RawMessage(`{"a":1.5}`) }
		}, false, 0},
		{"unknown interpreter name", func(f *localScriptFixture) {
			f.cacheIt(t)
			f.grant = func(g *localGrant) { s := *g.Script; s.Interpreter = "perl"; g.Script = &s }
		}, false, 0},
		{"format 4 parallel", func(f *localScriptFixture) {
			f.cacheIt(t)
			f.grant = func(g *localGrant) { g.ConcurrencyPolicy, g.MaxParallel = &parallel, &four }
		}, true, 0},
		{"format 4 with an out of range parallel count", func(f *localScriptFixture) {
			f.cacheIt(t)
			nine := 9
			f.grant = func(g *localGrant) { g.ConcurrencyPolicy, g.MaxParallel = &parallel, &nine }
		}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLocalScriptFixture(t)
			if tc.setup != nil {
				tc.setup(f)
			}
			f.offerOnly()
			if got := f.held(); got != tc.accept {
				t.Fatalf("held=%t, want %t", got, tc.accept)
			}
			if f.fetch.count() != tc.fetch {
				t.Fatalf("fetches %d, want %d", f.fetch.count(), tc.fetch)
			}
			if tc.accept {
				job := f.s.st.Jobs[testJob]
				if job.TaskKind != taskKindScript || job.Script == nil || job.Script.SHA256 != f.ref.SHA256 || job.MaxRunSeconds != 3600 || job.TaskID != "" {
					t.Fatalf("job %+v", job)
				}
				if _, ok := f.r.cache.get(f.ref.SHA256); !ok {
					t.Fatal("an accepted grant has its script in the cache")
				}
			}
		})
	}
}

// A snapshot that the digest function refuses (a policy pair of skip, which a script snapshot never has) has no digest,
// and the check `localDigestOf(g) != g.Digest` then passes for a grant whose digest member is empty too.
func TestLocalRefusesAnInvalidScriptSnapshotWithAnEmptyDigest(t *testing.T) {
	skip, one := policySkip, 1
	f := newLocalScriptFixture(t)
	f.cacheIt(t)
	f.grant = func(g *localGrant) { g.ConcurrencyPolicy, g.MaxParallel = &skip, &one }
	f.offerOnly()
	if f.held() {
		t.Fatal("a script grant with an empty digest and a skip policy pair was accepted")
	}
}

func (f *localScriptFixture) cacheIt(t *testing.T) {
	t.Helper()
	if err := f.r.cache.put(digestHex([]byte(f.content)), []byte(f.content)); err != nil {
		t.Fatal(err)
	}
}

func TestLocalTickOfAnOwnedScriptJobRunsItThroughTheLauncherPath(t *testing.T) {
	f := newLocalScriptFixture(t)
	f.own() // offer (the script is fetched and cached), then run
	if f.fetch.count() != 1 {
		t.Fatalf("fetches %d", f.fetch.count())
	}
	f.advance(2 * time.Minute) // 10:02:20: the 10:02 tick
	f.tick()
	f.settle()
	reqs := f.hook.requests()
	if len(reqs) != 1 {
		t.Fatalf("runManaged calls: %d", len(reqs))
	}
	reports := f.reportsOf("succeeded")
	if len(reports) != 1 {
		t.Fatalf("reports %v", f.statuses())
	}
	q := reqs[0]
	if q.id != reports[0].EventID || !validUUID(q.id) {
		t.Fatalf("the unit is named after the event id: %q vs %q", q.id, reports[0].EventID)
	}
	if q.jobID != testJob || !q.script || q.account != "backup" || string(q.content) != f.content || q.path != f.sh ||
		!reflect.DeepEqual(q.args, []string{"--noprofile", "--norc"}) || q.dir != "/var/lib/backup" || q.limit != time.Hour {
		t.Fatalf("request %+v", q)
	}
	scheduled := reports[0].ScheduledFor.UTC().Format(time.RFC3339)
	want := scriptEnvironment("/var/lib/backup", map[string]string{"CRONHUB_JOB_ID": testJob, "CRONHUB_SCHEDULED_FOR": scheduled}, map[string]any{"mode": "fast"})
	if !reflect.DeepEqual(q.env, want) {
		t.Fatalf("env %q, want %q", q.env, want)
	}
	for _, e := range q.env {
		if strings.HasPrefix(e, "CRONHUB_EXECUTION_ID") || strings.HasPrefix(e, "CRONHUB_ATTEMPT_ID") {
			t.Fatalf("a Local run has no execution or attempt id: %q", e)
		}
	}
	if r := reports[0]; r.Reason != "" || r.ExitCode == nil || *r.ExitCode != 0 || r.Log != "ok\n" {
		t.Fatalf("report %+v", r)
	}
	if reports[0].RunAs != "" {
		t.Fatalf("a script tick carries no run_as (its revision says it): %q", reports[0].RunAs)
	}
	if ops := f.launch.ops(); len(ops) != 0 {
		t.Fatalf("the fake runManaged replaces the launcher: %v", ops)
	}
}

func TestLocalScriptRunOutcomesAndReasons(t *testing.T) {
	// A kill switch stopped it: failed with the reason.
	f := newLocalScriptFixture(t)
	f.hook.out = outcome{status: "failed", reason: reasonKillSwitch, log: "cut\n"}
	f.own()
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	if got := f.reportsOf("failed"); len(got) != 1 || got[0].Reason != reasonKillSwitch {
		t.Fatalf("reports %+v", got)
	}
	// A reason on a result that is not a failure is not reported.
	g := newLocalScriptFixture(t)
	g.hook.out = outcome{status: "succeeded", exitCode: ptrInt(0), reason: reasonKillSwitch}
	g.own()
	g.advance(2 * time.Minute)
	g.tick()
	g.settle()
	if got := g.reportsOf("succeeded"); len(got) != 1 || got[0].Reason != "" {
		t.Fatalf("reports %+v", got)
	}
}

func TestLocalScriptTickWithoutAUsableLauncherIsPolicyDenied(t *testing.T) {
	for _, tc := range []struct {
		name   string
		setup  func(f *localScriptFixture)
		reason string
	}{
		{"launcher unavailable", func(f *localScriptFixture) { f.r.managed.setAvailable(false, "no socket") }, reasonLauncherUnavailable},
		{"deny-scripts file", func(f *localScriptFixture) { write(t, f.r.switches.dir, denyScriptsFile) }, reasonKillSwitch},
		{"the cache entry was lost", func(f *localScriptFixture) {
			if err := os.Remove(filepath.Join(f.r.cache.dir, f.ref.SHA256)); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"the cache entry was changed", func(f *localScriptFixture) {
			if err := os.WriteFile(filepath.Join(f.r.cache.dir, f.ref.SHA256), []byte("echo evil\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"the launcher is unavailable and so is the cache", func(f *localScriptFixture) {
			f.r.managed.setAvailable(false, "x")
			_ = os.Remove(filepath.Join(f.r.cache.dir, f.ref.SHA256))
		}, reasonLauncherUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLocalScriptFixture(t)
			f.own()
			tc.setup(f)
			f.advance(2 * time.Minute)
			f.tick()
			f.settle()
			if n := len(f.hook.requests()); n != 0 {
				t.Fatalf("runManaged was called %d times", n)
			}
			got := f.reportsOf("policy_denied")
			if len(got) != 1 || got[0].Reason != tc.reason {
				t.Fatalf("reports %v: %+v", f.statuses(), got)
			}
			// Offline too: nothing in this path needs the network (the center is only asked at the next sync).
			if f.fetch.count() != 1 {
				t.Fatalf("a Local tick must never fetch: %d fetches", f.fetch.count())
			}
		})
	}
}

func TestLocalScriptTickIsSkippedWhileDraining(t *testing.T) {
	f := newLocalScriptFixture(t)
	f.own()
	f.r.draining.Store(true)
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	if n := len(f.hook.requests()); n != 0 {
		t.Fatalf("runManaged was called %d times while draining", n)
	}
	got := f.reportsOf("skipped_overlap")
	if len(got) != 1 || got[0].Reason != reasonDraining {
		t.Fatalf("reports %v: %+v", f.statuses(), got)
	}
	// A catalog job is reported the same way (the reason is not specific to scripts).
	c := newLocalFixture(t)
	c.own()
	c.r.draining.Store(true)
	c.advance(2 * time.Minute)
	c.tick()
	c.settle()
	if got := c.reportsOf("skipped_overlap"); len(got) != 1 || got[0].Reason != reasonDraining {
		t.Fatalf("catalog: %+v", got)
	}
}

func TestLocalSyncKeepsCachedScriptsOfHeldJobsAndEvictsTheRest(t *testing.T) {
	f := newLocalScriptFixture(t)
	f.own()
	kept := filepath.Join(f.r.cache.dir, f.ref.SHA256)
	stale := digestHex([]byte("a script nobody holds"))
	if err := os.WriteFile(filepath.Join(f.r.cache.dir, stale), []byte("a script nobody holds"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-40 * 24 * time.Hour)
	for _, p := range []string{kept, filepath.Join(f.r.cache.dir, stale)} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if refs := f.r.referencedScripts(); !refs[f.ref.SHA256] || refs[stale] {
		t.Fatalf("referenced %v", refs)
	}
	// Prefetch uses the entry (and refreshes its time); the sync then evicts what is unused for 30 days.
	if err := os.Chtimes(kept, old, old); err != nil {
		t.Fatal(err)
	}
	f.r.cache.evict(f.r.referencedScripts())
	if _, err := os.Stat(kept); err != nil {
		t.Fatalf("the script of a held grant was evicted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.r.cache.dir, stale)); !os.IsNotExist(err) {
		t.Fatalf("an unreferenced old entry was kept: %v", err)
	}
	// The sync itself runs the eviction.
	if err := os.WriteFile(filepath.Join(f.r.cache.dir, stale), []byte("a script nobody holds"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(f.r.cache.dir, stale), old, old); err != nil {
		t.Fatal(err)
	}
	f.sync()
	if _, err := os.Stat(filepath.Join(f.r.cache.dir, stale)); !os.IsNotExist(err) {
		t.Fatal("sync did not evict")
	}
}
