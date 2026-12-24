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

// reasonsOnTheWire is what the server accepts for a result's reason (its enum and the attempt_results CHECK).
var reasonsOnTheWire = []string{reasonKillSwitch, reasonDraining, reasonLauncherUnavailable}

// reasonServer answers like the real server: a reason outside the enum is refused with 422 not_in_enum, which the
// runner would then retry for ever. It keeps every body it was sent.
type reasonServer struct {
	mu     sync.Mutex
	bodies []map[string]any
}

func (s *reasonServer) handler(ok func(w http.ResponseWriter)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		s.mu.Lock()
		s.bodies = append(s.bodies, body)
		s.mu.Unlock()
		if reason, has := body["reason"]; has && !slices.Contains(reasonsOnTheWire, reason.(string)) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "status": 422,
				"errors": []map[string]any{{"pointer": "/reason", "code": "not_in_enum"}}})
			return
		}
		ok(w)
	}
}

func (s *reasonServer) wantOneBodyWithoutReason(t *testing.T, log string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bodies) != 1 {
		t.Fatalf("requests %d, want 1: %v", len(s.bodies), s.bodies)
	}
	body := s.bodies[0]
	if reason, has := body["reason"]; has {
		t.Fatalf("a runner-internal reason reached the wire: %v", reason)
	}
	if body["log"] != log {
		t.Fatalf("the log line was not kept: %v", body["log"])
	}
}

func TestReportNeverSendsARunnerOnlyReason(t *testing.T) {
	const log = "not started: this machine's account and directory checks refused the task (config_refused): x\n"
	srv := &reasonServer{}
	client := testHTTPS(t, srv.handler(func(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }))
	out := resultReport{attemptRef: attemptN(1), EventID: "10000000-0000-4000-8000-0000000000f1", Status: "policy_denied", Reason: reasonConfigRefused, Log: log}
	if err := client.report(t.Context(), out); err != nil {
		t.Fatalf("a refusal by the host checks must be delivered: %v", err)
	}
	srv.wantOneBodyWithoutReason(t, log)
	if client.noReason.Load() {
		t.Fatal("the client must not conclude that the server lacks the reason field")
	}
}

func TestLocalReportNeverSendsARunnerOnlyReason(t *testing.T) {
	const log = "not started: this machine's account and directory checks refused the task (config_refused): x\n"
	srv := &reasonServer{}
	client := testHTTPS(t, srv.handler(func(w http.ResponseWriter) { _ = json.NewEncoder(w).Encode(map[string]any{"status": "recorded"}) }))
	out := localReport{binding: testBinding(), JobID: testJob, RevisionID: testRevision, EventID: "10000000-0000-4000-8000-0000000000f3",
		ScheduledFor: time.Date(2026, 3, 2, 10, 2, 0, 0, time.UTC), Status: "policy_denied", Reason: reasonConfigRefused, Log: log}
	if err := client.localReport(t.Context(), out); err != nil {
		t.Fatalf("a refusal by the host checks must be delivered: %v", err)
	}
	srv.wantOneBodyWithoutReason(t, log)
	if client.noReason.Load() {
		t.Fatal("the client must not conclude that the server lacks the reason field")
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
	if reports[0].Reason != "" {
		t.Fatalf("the runner-only reason was sent: %q", reports[0].Reason)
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
