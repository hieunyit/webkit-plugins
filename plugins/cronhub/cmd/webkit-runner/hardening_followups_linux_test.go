package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Follow-ups of the review of the runner hardening (PR #34).

// reasonsOfOldServer is what a server before migration 00030 accepts for a result's reason (its enum and the
// attempt_results CHECK); reasonsOfServer is what a current one accepts.
var (
	reasonsOfOldServer = []string{reasonKillSwitch, reasonDraining, reasonLauncherUnavailable}
	reasonsOfServer    = append(slices.Clone(reasonsOfOldServer), reasonConfigRefused)
)

// reasonServer answers like the real server: a reason outside its enum is refused with 422 not_in_enum, which the
// runner would then retry for ever. It keeps every body it was sent.
type reasonServer struct {
	mu      sync.Mutex
	accepts []string
	bodies  []map[string]any
}

func (s *reasonServer) handler(ok func(w http.ResponseWriter)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		s.mu.Lock()
		s.bodies = append(s.bodies, body)
		s.mu.Unlock()
		if reason, has := body["reason"]; has && !slices.Contains(s.accepts, reason.(string)) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "status": 422,
				"errors": []map[string]any{{"pointer": "/reason", "code": "not_in_enum"}}})
			return
		}
		ok(w)
	}
}

// wantBodies requires exactly the bodies' reasons (nil: no reason member) in order, and the log kept in each.
func (s *reasonServer) wantBodies(t *testing.T, log string, reasons ...any) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bodies) != len(reasons) {
		t.Fatalf("requests %d, want %d: %v", len(s.bodies), len(reasons), s.bodies)
	}
	for i, want := range reasons {
		got, has := s.bodies[i]["reason"]
		if (want == nil) == has || (has && got != want) {
			t.Fatalf("body %d reason %v (present %t), want %v: %v", i, got, has, want, s.bodies[i])
		}
		if s.bodies[i]["log"] != log || s.bodies[i]["status"] != "policy_denied" {
			t.Fatalf("body %d lost its log or status: %v", i, s.bodies[i])
		}
	}
}

const refusedLog = "not started: this machine's account and directory checks refused the task (config_refused): x\n"

func refusedResult(event string, reason string) resultReport {
	return resultReport{attemptRef: attemptN(1), EventID: event, Status: "policy_denied", Reason: reason, Log: refusedLog}
}

func refusedLocalReport(event string, reason string) localReport {
	return localReport{binding: testBinding(), JobID: testJob, RevisionID: testRevision, EventID: event,
		ScheduledFor: time.Date(2026, 3, 2, 10, 2, 0, 0, time.UTC), Status: "policy_denied", Reason: reason, Log: refusedLog}
}

func noContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }
func recorded(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "recorded"})
}

// A server that has the value (migration 00030) gets it, once.
func TestReportSendsConfigRefusedToAServerThatHasIt(t *testing.T) {
	srv := &reasonServer{accepts: reasonsOfServer}
	client := testHTTPS(t, srv.handler(noContent))
	if err := client.report(t.Context(), refusedResult("10000000-0000-4000-8000-0000000000f1", reasonConfigRefused)); err != nil {
		t.Fatal(err)
	}
	srv.wantBodies(t, refusedLog, reasonConfigRefused)
	if client.noReason.Load() || client.noConfigRefused.Load() {
		t.Fatal("a server that accepted the reason was marked as lacking it")
	}
}

// An older server refuses config_refused as not_in_enum: the result is delivered once more without the reason, the
// client remembers it, the next result is sent without it at once (no loop, one request each), and the reasons that
// server does know are still sent.
func TestReportFallsBackForAServerWithoutConfigRefused(t *testing.T) {
	srv := &reasonServer{accepts: reasonsOfOldServer}
	client := testHTTPS(t, srv.handler(noContent))
	if err := client.report(t.Context(), refusedResult("10000000-0000-4000-8000-0000000000f1", reasonConfigRefused)); err != nil {
		t.Fatalf("a refusal by the host checks must be delivered: %v", err)
	}
	srv.wantBodies(t, refusedLog, reasonConfigRefused, nil)
	if !client.noConfigRefused.Load() {
		t.Fatal("the client must remember that the server refuses config_refused")
	}
	if client.noReason.Load() {
		t.Fatal("the server knows the reason field: only the one value is dropped")
	}
	srv.bodies = nil
	if err := client.report(t.Context(), refusedResult("10000000-0000-4000-8000-0000000000f2", reasonConfigRefused)); err != nil {
		t.Fatal(err)
	}
	srv.wantBodies(t, refusedLog, nil)
	srv.bodies = nil
	other := refusedResult("10000000-0000-4000-8000-0000000000f3", reasonLauncherUnavailable)
	if err := client.report(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	srv.wantBodies(t, refusedLog, reasonLauncherUnavailable)
}

func TestLocalReportSendsConfigRefusedToAServerThatHasIt(t *testing.T) {
	srv := &reasonServer{accepts: reasonsOfServer}
	client := testHTTPS(t, srv.handler(recorded))
	if err := client.localReport(t.Context(), refusedLocalReport("10000000-0000-4000-8000-0000000000f3", reasonConfigRefused)); err != nil {
		t.Fatal(err)
	}
	srv.wantBodies(t, refusedLog, reasonConfigRefused)
	if client.noReason.Load() || client.noConfigRefused.Load() {
		t.Fatal("a server that accepted the reason was marked as lacking it")
	}
}

func TestLocalReportFallsBackForAServerWithoutConfigRefused(t *testing.T) {
	srv := &reasonServer{accepts: reasonsOfOldServer}
	client := testHTTPS(t, srv.handler(recorded))
	if err := client.localReport(t.Context(), refusedLocalReport("10000000-0000-4000-8000-0000000000f3", reasonConfigRefused)); err != nil {
		t.Fatalf("a refusal by the host checks must be delivered: %v", err)
	}
	srv.wantBodies(t, refusedLog, reasonConfigRefused, nil)
	if !client.noConfigRefused.Load() || client.noReason.Load() {
		t.Fatalf("noConfigRefused=%t noReason=%t", client.noConfigRefused.Load(), client.noReason.Load())
	}
	srv.bodies = nil
	if err := client.localReport(t.Context(), refusedLocalReport("10000000-0000-4000-8000-0000000000f4", reasonConfigRefused)); err != nil {
		t.Fatal(err)
	}
	srv.wantBodies(t, refusedLog, nil)
}

// A server that refuses even the fallback is not asked again: the error comes back after exactly two requests.
func TestConfigRefusedFallbackDoesNotLoop(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "errors": []map[string]any{{"pointer": "/reason", "code": "not_in_enum"}}})
	})
	if err := client.report(t.Context(), refusedResult("10000000-0000-4000-8000-0000000000f1", reasonConfigRefused)); err == nil {
		t.Fatal("a server that refuses every body must make the report fail")
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 2 {
		t.Fatalf("requests %d, want 2 (one with the reason, one without)", requests)
	}
}

// not_in_enum on a reason other than config_refused, a refusal of config_refused for another pointer or code, and an
// invalid_format on /reason say nothing about the server's enum: no retry, nothing remembered.
func TestOtherReasonRefusalsAreNotRetried(t *testing.T) {
	for name, tc := range map[string]struct {
		reason, pointer, code string
	}{
		"not_in_enum for kill_switch":       {reasonKillSwitch, "/reason", "not_in_enum"},
		"invalid_format for config_refused": {reasonConfigRefused, "/reason", "invalid_format"},
		"not_in_enum on another field":      {reasonConfigRefused, "/status", "not_in_enum"},
	} {
		var mu sync.Mutex
		requests := 0
		client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			requests++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "errors": []map[string]any{{"pointer": tc.pointer, "code": tc.code}}})
		})
		err := client.report(t.Context(), refusedResult("10000000-0000-4000-8000-0000000000f1", tc.reason))
		mu.Lock()
		n := requests
		mu.Unlock()
		if err == nil || n != 1 || client.noReason.Load() || client.noConfigRefused.Load() {
			t.Errorf("%s: err=%v requests=%d", name, err, n)
		}
	}
}

// A value that exists only inside the runner never reaches any server: serverReason drops it, so there is no 422 to
// recover from.
func TestReportNeverSendsAValueTheServerCannotHave(t *testing.T) {
	srv := &reasonServer{accepts: reasonsOfServer}
	client := testHTTPS(t, srv.handler(noContent))
	if err := client.report(t.Context(), refusedResult("10000000-0000-4000-8000-0000000000f1", "runner_internal")); err != nil {
		t.Fatal(err)
	}
	srv.wantBodies(t, refusedLog, nil)
	if client.noReason.Load() || client.noConfigRefused.Load() {
		t.Fatal("nothing was refused, nothing may be remembered")
	}
}

// A catalog entry that the host checks refused is not started when a server assigns it from an advertisement that was
// made before (or without) the refusal: for a non-root entry this is the only check before the start.
func TestAssignmentOfARefusedCatalogEntryIsNotStarted(t *testing.T) {
	var started atomic.Int32
	offer := offerN(1)
	entry := task{ID: "demo", Version: "1", PolicyID: "policy", PolicyVersion: "1", Executable: "/usr/bin/dash", WorkingDir: "/", UID: 65534, GID: 65534, TimeoutSeconds: 60}
	r := &runner{config: config{LogLimitBytes: 1024, Tasks: []task{entry},
		refused: hostRefusals{catalog: map[taskKey]string{entry.key(): "uid 65534 holds the group docker"}}},
		runTask: func(ctx context.Context, _ task, _ int, _ []*regexp.Regexp) outcome {
			started.Add(1)
			return outcome{status: "succeeded"}
		}}
	got := r.runAssignment(t.Context(), &attemptRecord{Offer: offer}, newAttemptWorker(offer.attemptRef))
	if got.status != "policy_denied" || got.reason != reasonConfigRefused || !strings.Contains(got.log, "config_refused") || !strings.Contains(got.log, "group docker") {
		t.Fatalf("outcome %+v", got)
	}
	if started.Load() != 0 {
		t.Fatal("a refused catalog entry was started")
	}
}

func TestLocalTickOfARefusedCatalogEntryIsNotStarted(t *testing.T) {
	f := newLocalFixture(t)
	entry := f.r.config.Tasks[0]
	f.r.config.refused = hostRefusals{catalog: map[taskKey]string{entry.key(): "uid 0 holds the group docker"}}
	f.own()
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	if f.runs() != 0 {
		t.Fatal("a refused catalog entry was started")
	}
	reports := f.reportsOf("policy_denied")
	if len(reports) != 1 || !strings.Contains(reports[0].Log, "config_refused") || !strings.Contains(reports[0].Log, "group docker") {
		t.Fatalf("reports %v", f.statuses())
	}
	if reports[0].Reason != reasonConfigRefused {
		t.Fatalf("the report must carry the reason config_refused: %q", reports[0].Reason)
	}
}

// pathProblem follows every link and checks every directory that holds one, however many links are chained: a user who
// owns the directory of the second link can repoint it, although the configured path and its final target are safe.
func TestRootDirectoryChainedLinksAreEachChecked(t *testing.T) {
	link := fakeDir{mode: fs.ModeSymlink | 0o777}
	chain := map[string]string{"/a/l1": "/m/l2", "/m/l2": "/x/y"}
	for _, tc := range []struct {
		name  string
		dir   string
		dirs  map[string]fakeDir
		links map[string]string
		match string // "" = accepted
	}{
		{"second link in a user-owned directory", "/a/l1",
			map[string]fakeDir{"/a/l1": link, "/m/l2": link, "/m": dir(1000, 0o755)}, chain, "through /m "},
		{"second link in a group-writable directory", "/a/l1",
			map[string]fakeDir{"/a/l1": link, "/m/l2": link, "/m": dir(0, 0o775)}, chain, "through /m "},
		{"chain in root-owned directories", "/a/l1", map[string]fakeDir{"/a/l1": link, "/m/l2": link}, chain, ""},
		{"relative links", "/a/l1", map[string]fakeDir{"/a/l1": link, "/a/m/l2": link, "/a/m": dir(1000, 0o755)},
			map[string]string{"/a/l1": "m/l2", "/a/m/l2": "../x/y"}, "through /a/m "},
		{"a link in the middle of the path", "/a/l1/work", map[string]fakeDir{"/a/l1": link, "/m/l2": link, "/m": dir(1000, 0o755)},
			chain, "through /m "},
		{"the final target is writable", "/a/l1", map[string]fakeDir{"/a/l1": link, "/m/l2": link, "/x/y": dir(0, 0o777)}, chain, "through /x/y "},
		{"a .. in a link target changes the directory checked", "/a/b/l",
			map[string]fakeDir{"/a/b/l": link, "/a/evil": dir(1000, 0o755)}, map[string]string{"/a/b/l": "../evil/x"}, "through /a/evil "},
		{"the root directory is group-writable", "/srv/x", map[string]fakeDir{"/": dir(0, 0o775)}, nil, "through / "},
		{"the root directory is world-writable", "/srv/x", map[string]fakeDir{"/": dir(0, 0o777)}, nil, "through / "},
		{"the final component is a regular file", "/srv/x", map[string]fakeDir{"/srv/x": {mode: 0o644}}, nil, "is not a directory"},
		{"a loop", "/a/l1", map[string]fakeDir{"/a/l1": link, "/m/l2": link},
			map[string]string{"/a/l1": "/m/l2", "/m/l2": "/a/l1"}, "too many links"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := pathProblem(fakeHost(tc.dirs, tc.links), tc.dir)
			switch {
			case tc.match == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case tc.match != "" && (err == nil || !strings.Contains(err.Error(), tc.match)):
				t.Fatalf("got %v, want a refusal mentioning %q", err, tc.match)
			}
		})
	}
}

// The directory is checked again at every start of a root catalog entry: a user may have taken it over since the
// runner started and checked it.
func TestRootCatalogDirectoryIsCheckedAtEveryStart(t *testing.T) {
	s := newScriptRunner(t, nil)
	entry := task{ID: "restart", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/dash", WorkingDir: "/srv/tasks", TimeoutSeconds: 60}
	plan := managedPlan{id: managedAttempt, jobID: execJob, runAs: runAsRoot, catalog: &entry, limit: time.Minute}
	if _, refused := s.prepareManaged(t.Context(), plan); refused != nil {
		t.Fatalf("a clean directory was refused: %+v", refused)
	}
	s.host = fakeHost(map[string]fakeDir{"/srv": dir(1000, 0o755)}, nil) // drift after the runner started
	q, refused := s.prepareManaged(t.Context(), plan)
	wantDenied(t, refused, reasonConfigRefused)
	if !strings.Contains(refused.log, "/srv/tasks") || !strings.Contains(refused.log, "through /srv ") || q.id != "" {
		t.Fatalf("log %q request %+v", refused.log, q)
	}
	if ops := s.launcher.ops(); len(ops) != 0 {
		t.Fatalf("a refusal must not reach the launcher: %v", ops)
	}
}

// `webkit-runner run` needs root, so a test cannot call it: it builds its runner with newServiceRunner, which applies
// the host checks (prepareRunConfig).
func TestRunBuildsItsRunnerWithTheHostChecks(t *testing.T) {
	saved := systemHost
	t.Cleanup(func() { systemHost = saved })
	systemHost = fakeHost(map[string]fakeDir{"/srv/rootwork": dir(0, 0o777)}, nil)
	cfg := execBase(fullExecution())
	cfg.Execution.AllowRoot.WorkingDir = "/srv/rootwork"
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	r := newServiceRunner(*cfg, nil, nil, nil, "/etc/webkit-runner/runner.json")
	if r.config.refused.rootDir == "" {
		t.Fatalf("the run path did not apply the host checks: %+v", r.config.refused)
	}
}
