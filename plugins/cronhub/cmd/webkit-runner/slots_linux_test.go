package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Slots, long runs and drain (docs/architecture/managed-scripts.md 2.1, 2.2, 3.4; PR R1). The server side is a fake
// that keeps the wire exactly: with oldServer set it decodes every request strictly into the fields of the previous
// release, like the real server's DisallowUnknownFields does.

const testWait = 10 * time.Second // only bounds a failure: every wait below is for an event

func attemptN(n int) attemptRef {
	b := testBinding()
	return attemptRef{b, "10000000-0000-4000-8000-0000000002" + fmt.Sprintf("%02d", n), "10000000-0000-4000-8000-0000000003" + fmt.Sprintf("%02d", n),
		"10000000-0000-4000-8000-0000000004" + fmt.Sprintf("%02d", n), "10000000-0000-4000-8000-000000000006"}
}

func offerN(n int) assignment {
	return assignment{attemptRef: attemptN(n), TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "1", ExpiresAt: time.Now().Add(maxLease)}
}

// fakeCentral is the server of the Central protocol.
type fakeCentral struct {
	t  *testing.T
	mu sync.Mutex
	// offers is the queue the next claims answer.
	offers      []assignment
	heartbeats  []map[string]any
	claims      []map[string]any
	batches     []map[string]any
	singles     []string
	results     []resultReport
	renewTokens []string
	renewed     chan struct{} // when set, receives once per renewal
	oldServer   bool          // decodes bodies strictly into the previous release's fields; no batched route
	noBatch     bool          // only the batched route is missing
	ceiling     *int          // ceiling_remaining_seconds on start and check answers
	cancel      map[string]bool
	missing     map[string]bool // attempts answered not_found in a batch
	maxRun      int
}

func (f *fakeCentral) strict(req *http.Request, into any) map[string]any {
	data := new(bytes.Buffer)
	_, _ = data.ReadFrom(req.Body)
	var loose map[string]any
	_ = json.Unmarshal(data.Bytes(), &loose)
	if into != nil {
		if err := decodeJSON(bytes.NewReader(data.Bytes()), into); err != nil {
			return nil
		}
	}
	return loose
}

func (f *fakeCentral) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		action := filepath.Base(req.URL.Path)
		reject := func() {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "status": 422,
				"errors": []map[string]any{{"pointer": "/profile", "code": "unknown_field"}}})
		}
		lease := func() map[string]any {
			reply := map[string]any{"canceled": false, "expires_at": time.Now().Add(maxLease)}
			if f.ceiling != nil {
				reply["ceiling_remaining_seconds"] = *f.ceiling
			}
			return reply
		}
		switch {
		case action == "heartbeat":
			var old struct {
				binding
				Tasks        []taskKey `json:"tasks"`
				Capabilities []string  `json:"capabilities"`
			}
			var into any
			if f.oldServer {
				into = &old
			}
			body := f.strict(req, into)
			if body == nil {
				reject()
				return
			}
			f.heartbeats = append(f.heartbeats, body)
			w.WriteHeader(http.StatusNoContent)
		case action == "claim":
			var old binding
			var into any
			if f.oldServer {
				into = &old
			}
			body := f.strict(req, into)
			if body == nil {
				reject()
				return
			}
			f.claims = append(f.claims, body)
			if len(f.offers) == 0 {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			offer := f.offers[0]
			f.offers = f.offers[1:]
			if f.maxRun > 0 {
				offer.MaxRunSeconds = f.maxRun
			}
			_ = json.NewEncoder(w).Encode(offer)
		case action == "check" && strings.HasSuffix(filepath.Dir(req.URL.Path), "/attempts"):
			if f.oldServer || f.noBatch {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			var body struct {
				Attempts []batchAttempt `json:"attempts"`
			}
			f.batches = append(f.batches, f.strict(req, nil))
			data, _ := json.Marshal(f.batches[len(f.batches)-1])
			_ = json.Unmarshal(data, &body)
			items := []map[string]any{}
			for _, a := range body.Attempts {
				switch {
				case f.missing[a.AttemptID]:
					items = append(items, map[string]any{"attempt_id": a.AttemptID, "canceled": true, "code": "not_found"})
				default:
					item := lease()
					item["attempt_id"] = a.AttemptID
					item["canceled"] = f.cancel[a.AttemptID]
					// The real server adds this member for a runner that advertises cancel_signal/1, as every
					// runner of this release does in production.
					item["cancel_requested"] = f.cancel[a.AttemptID]
					items = append(items, item)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"protocol_version": 1, "attempts": items})
		case action == "check":
			id := filepath.Base(filepath.Dir(req.URL.Path))
			f.singles = append(f.singles, id)
			reply := lease()
			reply["canceled"] = f.cancel[id]
			_ = json.NewEncoder(w).Encode(reply)
		case action == "start":
			_ = json.NewEncoder(w).Encode(lease())
		case action == "renew":
			f.renewTokens = append(f.renewTokens, req.Header.Get("Authorization"))
			if f.renewed != nil {
				select {
				case f.renewed <- struct{}{}:
				default:
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"expires_at": time.Now().Add(maxLease), "remaining_seconds": int(maxLease / time.Second), "renewal_no": 1})
		case action == "result":
			var report resultReport
			_ = json.NewDecoder(req.Body).Decode(&report)
			f.results = append(f.results, report)
			w.WriteHeader(http.StatusNoContent)
		default:
			f.t.Errorf("unexpected operation %s", req.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}
}

func (f *fakeCentral) claimBody(i int) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.claims[i]
}

func (f *fakeCentral) heldIn(i int) []any {
	held, _ := f.claimBody(i)["held_attempt_ids"].([]any)
	return held
}

// taskGate is the fake task: each run announces itself and ends when the test releases it or its context ends.
type taskGate struct {
	mu      sync.Mutex
	next    int
	started chan int
	release map[int]chan outcome
}

func newTaskGate() *taskGate {
	return &taskGate{started: make(chan int, 64), release: map[int]chan outcome{}}
}

func (g *taskGate) run(ctx context.Context, _ task, _ int, _ []*regexp.Regexp) outcome {
	g.mu.Lock()
	g.next++
	n := g.next
	done := make(chan outcome, 1)
	g.release[n] = done
	g.mu.Unlock()
	g.started <- n
	select {
	case result := <-done:
		return result
	case <-ctx.Done():
		return canceledOutcome(ctx)
	}
}

func (g *taskGate) finish(n int, result outcome) {
	g.mu.Lock()
	done := g.release[n]
	g.mu.Unlock()
	done <- result
}

func (g *taskGate) waitStarted(t *testing.T) int {
	t.Helper()
	select {
	case n := <-g.started:
		return n
	case <-time.After(testWait):
		t.Fatal("no task started")
		return 0
	}
}

func slotRunner(t *testing.T, f *fakeCentral, exec executionConfig) (*runner, *stateStore, *taskGate) {
	t.Helper()
	gate := newTaskGate()
	state := &stateStore{dir: t.TempDir()}
	cfg := config{LogLimitBytes: 1024, Execution: exec, Tasks: []task{{ID: "demo", Version: "1", PolicyID: "policy", PolicyVersion: "1",
		Executable: "/usr/bin/dash", WorkingDir: "/", TimeoutSeconds: 3600, CaptureOutput: true}}}
	client := testHTTPS(t, f.handler())
	client.capabilities = []string{slotsCapability, longRunCapability}
	client.profile = &heartbeatProfile{Slots: exec.central(), MaxRunSeconds: exec.maxRun()}
	r := &runner{client: client, state: state, config: cfg, runTask: gate.run, jitter: func() float64 { return 0 }}
	return r, state, gate
}

func (r *runner) mustCycle(t *testing.T, ctx context.Context) {
	t.Helper()
	if retry, fatal := r.cycle(ctx); retry != nil || fatal != nil {
		t.Fatalf("cycle: retry=%v fatal=%v", retry, fatal)
	}
}

func TestSlotPoolsShareMaxTasks(t *testing.T) {
	p := newSlotPools(executionConfig{CentralSlots: 2, LocalSlots: 3, MaxTasks: 4})
	for range 2 {
		if !p.tryAcquire(poolCentral) {
			t.Fatal("a central token inside the pool was refused")
		}
	}
	if p.tryAcquire(poolCentral) {
		t.Fatal("a third central token was given although central_slots is 2")
	}
	for range 2 {
		if !p.tryAcquire(poolLocal) {
			t.Fatal("a local token was refused although max_tasks allows 4")
		}
	}
	if p.tryAcquire(poolLocal) {
		t.Fatal("max_tasks (4) did not bound the two pools together")
	}
	p.release(poolCentral)
	if !p.tryAcquire(poolLocal) {
		t.Fatal("a released central token did not free max_tasks")
	}
	if c, l := p.used(); c != 1 || l != 3 {
		t.Fatalf("used = %d central, %d local", c, l)
	}
	// Defaults: one central slot, eight local, nine in all (today's behaviour).
	d := newSlotPools(executionConfig{})
	if d.central != 1 || d.local != 8 || d.max != 9 {
		t.Fatalf("defaults = %d/%d/%d", d.central, d.local, d.max)
	}
	// A release never goes below zero.
	d.release(poolLocal)
	if _, l := d.used(); l != 0 {
		t.Fatalf("local used %d", l)
	}
}

func TestExecutionConfigDefaultsAndLimits(t *testing.T) {
	base := func() config {
		return config{Server: "https://webkit.example.invalid", RunnerID: testBinding().RunnerID, ScopeID: testBinding().ScopeID, Environment: "test", StateDir: "/var/lib/webkit-runner",
			Tasks: []task{{ID: "a", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/bin/true", WorkingDir: "/", UID: 1000, GID: 1000, TimeoutSeconds: 3600}}}
	}
	cfg := base()
	if err := cfg.validate(); err != nil || cfg.Execution.central() != 1 || cfg.Execution.local() != 8 || cfg.Execution.maxTasks() != 9 || cfg.Execution.maxRun() != 21600 {
		t.Fatalf("defaults: %v %+v", err, cfg.Execution)
	}
	// A catalog timeout above 3600 is allowed up to the machine cap (the runner advertises long_run/1) ...
	cfg = base()
	cfg.Tasks[0].TimeoutSeconds = 21600
	if err := cfg.validate(); err != nil {
		t.Fatalf("6 h with the default cap: %v", err)
	}
	// ... and no further than execution.max_run_seconds, which an operator may lower to keep the old 1 h behaviour.
	cfg.Execution.MaxRunSeconds = 3600
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "execution.max_run_seconds") {
		t.Fatalf("a timeout above the machine cap was accepted: %v", err)
	}
	cfg.Tasks[0].TimeoutSeconds = 3600
	if err := cfg.validate(); err != nil {
		t.Fatalf("1 h under a 1 h cap: %v", err)
	}
	for _, bad := range []executionConfig{{CentralSlots: 17}, {CentralSlots: -1}, {LocalSlots: 65}, {MaxTasks: 129}, {MaxRunSeconds: 59}, {MaxRunSeconds: 21601}} {
		cfg = base()
		cfg.Execution = bad
		if err := cfg.validate(); err == nil {
			t.Fatalf("%+v accepted", bad)
		}
	}
	// The block is strict like the rest of the file.
	var decoded config
	if err := decodeJSON(strings.NewReader(`{"execution":{"central_slots":2,"surprise":1}}`), &decoded); err == nil {
		t.Fatal("an unknown execution field was accepted")
	}
	if err := decodeJSON(strings.NewReader(`{"execution":{"central_slots":2,"local_slots":4,"max_tasks":5,"max_run_seconds":7200}}`), &decoded); err != nil || decoded.Execution.maxTasks() != 5 {
		t.Fatalf("execution block: %v %+v", err, decoded.Execution)
	}
}

func TestUnitLimitsAreRequiredOnlyForParallelOrLongCatalogTasks(t *testing.T) {
	fileset := func(memory, pids string) func(string) ([]byte, error) {
		return func(path string) ([]byte, error) {
			switch path {
			case "/proc/self/cgroup":
				return []byte("0::/system.slice/webkit-runner.service\n"), nil
			case "/sys/fs/cgroup/system.slice/webkit-runner.service/memory.max":
				return []byte(memory), nil
			case "/sys/fs/cgroup/system.slice/webkit-runner.service/pids.max":
				return []byte(pids), nil
			}
			return nil, os.ErrNotExist
		}
	}
	plain := config{Tasks: []task{{TimeoutSeconds: 3600}}}
	parallel := config{Execution: executionConfig{CentralSlots: 2}}
	long := config{Tasks: []task{{TimeoutSeconds: 3601}}}
	shipped := fileset("268435456\n", "64\n")
	raised := fileset("2147483648\n", "512\n")
	unlimited := fileset("max\n", "max\n")
	if err := checkUnitLimits(plain, shipped); err != nil {
		t.Fatalf("the default configuration needs no drop-in: %v", err)
	}
	for name, cfg := range map[string]config{"central_slots 2": parallel, "timeout above 3600": long} {
		if err := checkUnitLimits(cfg, shipped); err == nil || !strings.Contains(err.Error(), "catalog-concurrency.conf") {
			t.Fatalf("%s with the shipped limits: %v", name, err)
		}
		if err := checkUnitLimits(cfg, raised); err != nil {
			t.Fatalf("%s with the drop-in: %v", name, err)
		}
		if err := checkUnitLimits(cfg, unlimited); err != nil {
			t.Fatalf("%s without limits: %v", name, err)
		}
		if err := checkUnitLimits(cfg, func(string) ([]byte, error) { return nil, os.ErrNotExist }); err != nil {
			t.Fatalf("%s where cgroup limits cannot be read: %v", name, err)
		}
	}
}

func TestHeartbeatAdvertisesSlotsLongRunAndProfile(t *testing.T) {
	f := &fakeCentral{t: t}
	r, _, _ := slotRunner(t, f, executionConfig{CentralSlots: 3, MaxRunSeconds: 7200})
	if err := r.heartbeat(t.Context()); err != nil {
		t.Fatal(err)
	}
	hb := f.heartbeats[0]
	caps, _ := hb["capabilities"].([]any)
	profile, _ := hb["profile"].(map[string]any)
	if len(caps) != 5 || caps[0] != "slots/1" || caps[1] != "long_run/1" || caps[2] != catalogRootCapability || caps[3] != catalogDigestCapability || caps[4] != rootWithheldCapability || profile["slots"] != float64(3) || profile["max_run_seconds"] != float64(7200) || len(profile) != 2 {
		t.Fatalf("heartbeat = %v", hb)
	}
}

func TestClaimsCarryTheHeldAttemptsAndStopAtTheSlotLimit(t *testing.T) {
	f := &fakeCentral{t: t, offers: []assignment{offerN(1), offerN(2), offerN(3), offerN(4)}, maxRun: 7200}
	r, state, gate := slotRunner(t, f, executionConfig{CentralSlots: 3})
	ctx := t.Context()
	var ids []string
	for i := 1; i <= 3; i++ {
		r.mustCycle(t, ctx)
		gate.waitStarted(t) // the run is in flight; the pass did not wait for it
		ids = append(ids, attemptN(i).AttemptID)
		if i > 1 {
			held := f.heldIn(len(f.claims) - 1)
			if len(held) != i-1 {
				t.Fatalf("claim %d carried %v, want the %d held attempts", i, held, i-1)
			}
		}
	}
	if f.claimBody(0)["held_attempt_ids"] != nil {
		t.Fatalf("an idle runner must send the body of earlier releases: %v", f.claimBody(0))
	}
	// Three held, three slots: no fourth claim.
	r.mustCycle(t, ctx)
	if len(f.claims) != 3 {
		t.Fatalf("%d claims with every slot held", len(f.claims))
	}
	records, err := state.readAttempts(testBinding())
	if err != nil || len(records) != 3 {
		t.Fatalf("records %v %v", len(records), err)
	}
	// Finishing one frees exactly one slot: the report goes first, the claim follows on the next pass.
	gate.finish(1, outcome{status: "succeeded"})
	select {
	case <-r.wakeChannel():
	case <-time.After(testWait):
		t.Fatal("the finished attempt did not wake the main loop")
	}
	r.mustCycle(t, ctx) // reports it; a pass that settled work does not claim
	r.mustCycle(t, ctx)
	if len(f.claims) != 4 || len(f.heldIn(3)) != 2 {
		t.Fatalf("after one finished: %d claims, last held %v", len(f.claims), f.heldIn(len(f.claims)-1))
	}
	gate.waitStarted(t) // the fourth run is in flight now
	for i := 2; i <= 4; i++ {
		gate.finish(i, outcome{status: "succeeded"})
	}
	r.wait()
}

func TestMaxTasksBoundsClaimsAcrossPools(t *testing.T) {
	f := &fakeCentral{t: t, offers: []assignment{offerN(1), offerN(2), offerN(3)}}
	r, _, gate := slotRunner(t, f, executionConfig{CentralSlots: 3, MaxTasks: 2})
	ctx := t.Context()
	for range 2 {
		r.mustCycle(t, ctx)
		gate.waitStarted(t)
	}
	r.mustCycle(t, ctx)
	if len(f.claims) != 2 {
		t.Fatalf("a third claim was made with max_tasks = 2: %d claims", len(f.claims))
	}
	// A Local run takes from the same limit.
	if r.pools().tryAcquire(poolLocal) {
		t.Fatal("a local run started beyond max_tasks")
	}
	gate.finish(1, outcome{status: "succeeded"})
	gate.finish(2, outcome{status: "succeeded"})
	r.wait()
}

func TestOldServerKeepsOneSlotAndTheOldBodies(t *testing.T) {
	// The previous release's server rejects profile and held_attempt_ids (unknown fields) and has no batched route.
	f := &fakeCentral{t: t, oldServer: true, offers: []assignment{offerN(1), offerN(2)}}
	r, _, gate := slotRunner(t, f, executionConfig{CentralSlots: 4})
	ctx := t.Context()
	r.mustCycle(t, ctx)
	gate.waitStarted(t)
	if r.api().proto.Load() != protoCapabilities {
		t.Fatalf("protocol level %d, want capabilities only", r.api().proto.Load())
	}
	hb := f.heartbeats[len(f.heartbeats)-1]
	if _, has := hb["profile"]; has || hb["capabilities"] == nil {
		t.Fatalf("heartbeat for the old server = %v", hb)
	}
	if r.centralSlots() != 1 {
		t.Fatalf("an old server must get one slot, got %d", r.centralSlots())
	}
	// One attempt held: no second claim although central_slots is 4.
	r.mustCycle(t, ctx)
	if len(f.claims) != 1 {
		t.Fatalf("%d claims against an old server with an attempt held", len(f.claims))
	}
	// The check is one request per attempt.
	r.mu.Lock()
	w := r.active[attemptN(1).AttemptID]
	r.mu.Unlock()
	w.setStarted(time.Now().Add(-time.Hour)) // old enough for the 10 s cadence, which an old server never gets
	r.checkRound(ctx)
	f.mu.Lock()
	singles, batches := len(f.singles), len(f.batches)
	f.mu.Unlock()
	if singles != 1 || batches != 0 {
		t.Fatalf("checks: %d single, %d batched", singles, batches)
	}
	gate.finish(1, outcome{status: "succeeded"})
	r.wait()
}

func TestHeartbeatRefusedForAnotherReasonNeverDemotes(t *testing.T) {
	var refuse atomic.Bool
	refuse.Store(true)
	var seen []string
	var mu sync.Mutex
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		_, hasProfile := body["profile"]
		seen = append(seen, fmt.Sprint(hasProfile))
		if refuse.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	client.capabilities = []string{slotsCapability, longRunCapability}
	client.profile = &heartbeatProfile{Slots: 2, MaxRunSeconds: 100}
	if err := client.heartbeat(t.Context(), nil); err == nil {
		t.Fatal("a 503 heartbeat succeeded")
	}
	refuse.Store(false)
	if err := client.heartbeat(t.Context(), nil); err != nil || client.proto.Load() != protoRootWithheld {
		t.Fatalf("a 503 must not demote the protocol: %v level %d", err, client.proto.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(seen, ",") != "true,true" {
		t.Fatalf("profile sent %v", seen)
	}
}

func TestBatchedCheckIsOneRequestAndDeliversVerdicts(t *testing.T) {
	ceiling := 3600
	f := &fakeCentral{t: t, ceiling: &ceiling, cancel: map[string]bool{attemptN(2).AttemptID: true}, missing: map[string]bool{attemptN(3).AttemptID: true}}
	r, _, _ := slotRunner(t, f, executionConfig{CentralSlots: 3})
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }
	var workers []*attemptWorker
	for i := 1; i <= 3; i++ {
		w := newAttemptWorker(attemptN(i))
		w.setStarted(now)
		r.register(w)
		workers = append(workers, w)
	}
	r.checkRound(t.Context())
	f.mu.Lock()
	batches, singles := len(f.batches), len(f.singles)
	f.mu.Unlock()
	if batches != 1 || singles != 0 {
		t.Fatalf("%d batched and %d single requests for three attempts", batches, singles)
	}
	want := now.Add(time.Duration(ceiling)*time.Second - ceilingMargin)
	if v := workers[0].take(); v.canceled || v.lost || !v.ceiling.Equal(want) {
		t.Fatalf("attempt 1 verdict %+v, want ceiling %s", v, want)
	}
	if v := workers[1].take(); !v.canceled || v.lost {
		t.Fatalf("attempt 2 verdict %+v", v)
	}
	if v := workers[2].take(); !v.lost {
		t.Fatalf("an attempt the center does not know must be lost: %+v", v)
	}
}

func TestChecksSlowDownOnceARunIsOlderThanTenMinutes(t *testing.T) {
	f := &fakeCentral{t: t}
	r, _, _ := slotRunner(t, f, executionConfig{CentralSlots: 2})
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	w := newAttemptWorker(attemptN(1))
	w.setStarted(start)
	r.register(w)
	count := func(from time.Time, d time.Duration) int {
		n := 0
		for at := from; at.Before(from.Add(d)); at = at.Add(checkInterval) {
			n += len(r.dueChecks(at, true))
		}
		return n
	}
	if got := count(start, 5*time.Minute); got != 150 {
		t.Fatalf("a young run is checked every %s: %d checks in 5 minutes", checkInterval, got)
	}
	if got := count(start.Add(time.Hour), 5*time.Minute); got != 30 {
		t.Fatalf("an old run is checked every %s: %d checks in 5 minutes", longRunCheckInterval, got)
	}
	// A server without the batch keeps the two-second cadence it always had.
	w.setStarted(start)
	if got := func() int {
		n := 0
		for at := start.Add(time.Hour); at.Before(start.Add(time.Hour + 5*time.Minute)); at = at.Add(checkInterval) {
			n += len(r.dueChecks(at, false))
		}
		return n
	}(); got != 150 {
		t.Fatalf("without the batch an old run is checked every %s: %d", checkInterval, got)
	}
}

func TestMissingBatchRouteFallsBackToSingleChecks(t *testing.T) {
	f := &fakeCentral{t: t, noBatch: true}
	r, _, _ := slotRunner(t, f, executionConfig{CentralSlots: 2})
	w := newAttemptWorker(attemptN(1))
	w.setStarted(time.Now())
	r.register(w)
	r.checkRound(t.Context())
	f.mu.Lock()
	singles := len(f.singles)
	f.mu.Unlock()
	if !r.api().noBatchCheck.Load() || singles != 1 {
		t.Fatalf("fallback: noBatch=%v singles=%d", r.api().noBatchCheck.Load(), singles)
	}
}

func TestRunLimitIsTheSmallestOfTaskRevisionAndMachineCap(t *testing.T) {
	r := &runner{config: config{Execution: executionConfig{MaxRunSeconds: 7200}}}
	long := task{TimeoutSeconds: 21600}
	for _, tc := range []struct {
		name  string
		entry task
		offer assignment
		want  time.Duration
	}{
		{"revision lowest", task{TimeoutSeconds: 7200}, assignment{MaxRunSeconds: 600}, 600 * time.Second},
		{"catalog lowest", task{TimeoutSeconds: 300}, assignment{MaxRunSeconds: 7200}, 300 * time.Second},
		{"machine cap lowest", long, assignment{MaxRunSeconds: 21600}, 7200 * time.Second},
		// A server that sends no revision maximum has the older 1 h ceiling from the claim.
		{"older server", long, assignment{}, 3600 * time.Second},
	} {
		if got := r.runLimit(tc.entry, tc.offer); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestTaskIsKilledAtTheEarlierOfItsOwnMaximumAndTheServerCeiling(t *testing.T) {
	newRunner := func(f *fakeCentral) (*runner, *taskGate) {
		r, _, gate := slotRunner(t, f, executionConfig{})
		r.monitorTick = time.Hour // renewals are not the subject here
		return r, gate
	}
	t.Run("own maximum", func(t *testing.T) {
		r, gate := newRunner(&fakeCentral{t: t})
		w := newAttemptWorker(attemptN(1))
		result := r.monitor(t.Context(), task{TimeoutSeconds: 3600}, w, monitorPlan{leaseExpires: time.Now().Add(maxLease), limit: 20 * time.Millisecond})
		if result.status != "timed_out" {
			t.Fatalf("status %s, want timed_out (never unknown)", result.status)
		}
		<-gate.started
	})
	t.Run("ceiling known at the start", func(t *testing.T) {
		r, gate := newRunner(&fakeCentral{t: t})
		w := newAttemptWorker(attemptN(1))
		// The ceiling falls before the own maximum of an hour: it ends the run.
		result := r.monitor(t.Context(), task{TimeoutSeconds: 3600}, w, monitorPlan{leaseExpires: time.Now().Add(maxLease), ceiling: time.Now().Add(20 * time.Millisecond)})
		if result.status != "timed_out" {
			t.Fatalf("status %s, want timed_out", result.status)
		}
		<-gate.started
	})
	t.Run("ceiling learned from a check", func(t *testing.T) {
		r, gate := newRunner(&fakeCentral{t: t})
		w := newAttemptWorker(attemptN(1))
		done := make(chan outcome, 1)
		go func() {
			done <- r.monitor(t.Context(), task{TimeoutSeconds: 3600}, w, monitorPlan{leaseExpires: time.Now().Add(maxLease)})
		}()
		gate.waitStarted(t)
		w.post(checkVerdict{ceiling: time.Now().Add(20 * time.Millisecond)})
		select {
		case result := <-done:
			if result.status != "timed_out" {
				t.Fatalf("status %s", result.status)
			}
		case <-time.After(testWait):
			t.Fatal("the ceiling from a check did not stop the task")
		}
	})
	t.Run("ceiling never moves later", func(t *testing.T) {
		r, gate := newRunner(&fakeCentral{t: t})
		w := newAttemptWorker(attemptN(1))
		done := make(chan outcome, 1)
		go func() {
			done <- r.monitor(t.Context(), task{TimeoutSeconds: 3600}, w, monitorPlan{leaseExpires: time.Now().Add(maxLease), ceiling: time.Now().Add(50 * time.Millisecond)})
		}()
		gate.waitStarted(t)
		w.post(checkVerdict{ceiling: time.Now().Add(time.Hour)})
		select {
		case result := <-done:
			if result.status != "timed_out" {
				t.Fatalf("status %s", result.status)
			}
		case <-time.After(testWait):
			t.Fatal("a later ceiling postponed the kill")
		}
	})
	t.Run("a start already inside the margin does not launch the task", func(t *testing.T) {
		remaining := int(ceilingMargin/time.Second) - 1
		f := &fakeCentral{t: t, ceiling: &remaining}
		r, _, gate := slotRunner(t, f, executionConfig{})
		record := &attemptRecord{Offer: offerN(1), StartEventID: attemptN(9).AttemptID}
		result := r.runAssignment(t.Context(), record, newAttemptWorker(record.Offer.attemptRef))
		if result.status != "timed_out" || len(gate.started) != 0 {
			t.Fatalf("status %s, started %d", result.status, len(gate.started))
		}
	})
}

func TestCancelAndLostVerdictsStopTheTask(t *testing.T) {
	for _, tc := range []struct {
		name    string
		verdict checkVerdict
		status  string
	}{{"cancel", checkVerdict{canceled: true}, "cancelled"}, {"lost", checkVerdict{lost: true}, "unknown"}} {
		t.Run(tc.name, func(t *testing.T) {
			r, _, gate := slotRunner(t, &fakeCentral{t: t}, executionConfig{})
			w := newAttemptWorker(attemptN(1))
			done := make(chan outcome, 1)
			go func() {
				done <- r.monitor(t.Context(), task{TimeoutSeconds: 3600}, w, monitorPlan{leaseExpires: time.Now().Add(maxLease)})
			}()
			gate.waitStarted(t)
			w.post(tc.verdict)
			if result := <-done; result.status != tc.status {
				t.Fatalf("status %s, want %s", result.status, tc.status)
			}
		})
	}
}

// A credential renewal swaps the client while runs are in flight. The run keeps going and its next renewal uses the
// new credential: nothing in a worker holds on to the client it started with.
func TestCredentialRenewalMidRunKeepsTheRunAlive(t *testing.T) {
	first := &fakeCentral{t: t}
	r, _, gate := slotRunner(t, first, executionConfig{})
	r.client.token = "wkmt_" + strings.Repeat("A", 43)
	second := &fakeCentral{t: t, renewed: make(chan struct{}, 1)}
	next := testHTTPS(t, second.handler())
	next.token = "wkmt_" + strings.Repeat("B", 43)
	var reads atomic.Int64
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return base.Add(time.Duration(reads.Add(1)) * 2 * time.Second) }
	r.monitorTick = time.Millisecond
	w := newAttemptWorker(attemptN(1))
	done := make(chan outcome, 1)
	renewed := make(chan struct{})
	go func() {
		done <- r.monitor(t.Context(), task{TimeoutSeconds: 3600}, w, monitorPlan{leaseExpires: r.now().Add(maxLease), onRenewed: func() { close(renewed) }})
	}()
	gate.waitStarted(t)
	select {
	case <-renewed: // renewed once with the first credential
	case <-time.After(testWait):
		t.Fatal("no renewal with the first credential")
	}
	// The main loop's renewal installs a new client (renew() does exactly this).
	r.clientMu.Lock()
	r.client = next
	r.clientMu.Unlock()
	select {
	case result := <-done:
		t.Fatalf("the run ended at the renewal: %+v", result)
	default:
	}
	// The next renewal reaches the second server with the second token, still inside the same run.
	select {
	case <-second.renewed:
	case <-time.After(testWait):
		t.Fatal("the run never renewed with the new credential")
	}
	second.mu.Lock()
	token := second.renewTokens[0]
	second.mu.Unlock()
	if token != "Bearer "+next.token {
		t.Fatalf("renewal used %q", token)
	}
	gate.finish(1, outcome{status: "succeeded"})
	if result := <-done; result.status != "succeeded" {
		t.Fatalf("status %s", result.status)
	}
}

func TestRenewStartsTheNewClientAtTheFullLevel(t *testing.T) {
	f := newRenewalFixture(t)
	f.r.client.proto.Store(protoCapabilities)
	f.r.client.noBatchCheck.Store(true)
	f.r.config.Execution = executionConfig{CentralSlots: 2}
	f.r.nextHeartbeat = time.Now().Add(time.Hour)
	if _, err := f.r.renew(t.Context(), f.first); err != nil {
		t.Fatal(err)
	}
	// A renewal is a moment to notice an upgraded server: the new client starts at the top and heartbeats at once.
	if f.r.api().proto.Load() != protoRootWithheld || f.r.api().noBatchCheck.Load() || !f.r.nextHeartbeat.IsZero() {
		t.Fatal("the renewed client did not start over")
	}
	if f.r.api().profile == nil || f.r.api().profile.Slots != 2 {
		t.Fatal("the renewed client lost the profile")
	}
}

func TestSteppedDownRunnerProbesTheFullLevelAgain(t *testing.T) {
	f := &fakeCentral{t: t, oldServer: true}
	r, _, _ := slotRunner(t, f, executionConfig{CentralSlots: 2})
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	c := r.api()
	c.clock = func() time.Time { return now }
	if err := c.heartbeat(t.Context(), nil); err != nil || c.proto.Load() != protoCapabilities {
		t.Fatalf("step down: %v level %d", err, c.proto.Load())
	}
	f.mu.Lock()
	n := len(f.heartbeats)
	f.mu.Unlock()
	// Before the probe is due the heartbeat goes straight to the remembered level.
	now = now.Add(heartbeatReprobe - time.Second)
	_ = c.heartbeat(t.Context(), nil)
	f.mu.Lock()
	same := len(f.heartbeats) == n+1
	f.mu.Unlock()
	if !same {
		t.Fatal("a heartbeat before the probe was due tried the full level")
	}
	// The server is upgraded in place: the next due probe succeeds and the runner is back at the top.
	f.mu.Lock()
	f.oldServer = false
	f.mu.Unlock()
	now = now.Add(2 * time.Second)
	if err := c.heartbeat(t.Context(), nil); err != nil || c.proto.Load() != protoRootWithheld {
		t.Fatalf("probe: %v level %d", err, c.proto.Load())
	}
	f.mu.Lock()
	_, withProfile := f.heartbeats[len(f.heartbeats)-1]["profile"]
	f.mu.Unlock()
	if !withProfile {
		t.Fatal("the probe did not carry the profile")
	}
}

func TestOnlyAnUnknownFieldRefusalStepsDown(t *testing.T) {
	var levels []string
	var mu sync.Mutex
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		_, hasProfile := body["profile"]
		levels = append(levels, fmt.Sprint(hasProfile))
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		// A validation error that is not about an unknown field (for example a bad task reference).
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "errors": []map[string]any{{"pointer": "/tasks/0", "code": "invalid_format"}}})
	})
	client.capabilities = []string{slotsCapability}
	client.profile = &heartbeatProfile{Slots: 1, MaxRunSeconds: 60}
	if err := client.heartbeat(t.Context(), nil); err == nil || client.proto.Load() != protoRootWithheld {
		t.Fatalf("a 422 that names no unknown field changed the level: %v %d", err, client.proto.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(levels) != 1 {
		t.Fatalf("the heartbeat was repeated %d times", len(levels))
	}
}

func TestDrainFileIsSeenWhileHeartbeatsFail(t *testing.T) {
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	state := &stateStore{dir: t.TempDir()}
	r := &runner{client: client, state: state, jitter: func() float64 { return 0 }}
	if err := os.WriteFile(filepath.Join(state.dir, drainFile), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if retry, _ := r.cycle(t.Context()); retry == nil {
		t.Fatal("the failing heartbeat was not reported")
	}
	if !r.draining.Load() {
		t.Fatal("the drain file was not noticed while the server was unreachable")
	}
}

// One unusable record, or a failing write, must not end the runner: that would cancel every task in flight.
func TestACorruptRecordIsSetAsideAndRunsContinue(t *testing.T) {
	f := &fakeCentral{t: t, offers: []assignment{offerN(1)}}
	r, state, gate := slotRunner(t, f, executionConfig{CentralSlots: 2})
	r.mustCycle(t, t.Context())
	gate.waitStarted(t)
	dir := filepath.Join(state.dir, attemptsDir)
	if err := os.WriteFile(filepath.Join(dir, attemptN(7).AttemptID+".json"), []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stray.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	retry, fatal := r.cycle(t.Context())
	if retry != nil || fatal != nil {
		t.Fatalf("a corrupt record stopped the cycle: %v %v", retry, fatal)
	}
	if len(gate.started) != 0 || len(r.activeIDs()) != 1 {
		t.Fatal("the running attempt was disturbed")
	}
	entries, _ := os.ReadDir(filepath.Join(state.dir, rejectedDir))
	if len(entries) != 2 {
		t.Fatalf("%d records set aside, want 2", len(entries))
	}
	if n := spooled(t, state); n != 1 {
		t.Fatalf("%d records left, want the running one", n)
	}
	gate.finish(1, outcome{status: "succeeded"})
	r.wait()
}

func TestLeftoverTempFilesDoNotBlockTheMigration(t *testing.T) {
	state := &stateStore{dir: t.TempDir()}
	legacy := attemptRecord{Offer: offerN(1), StartEventID: attemptN(9).AttemptID}
	if err := state.write(attemptFile, &legacy); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(state.dir, attemptsDir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state.dir, attemptsDir, ".runner-write-123"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := state.migrateLegacyAttempt(); err != nil {
		t.Fatalf("an interrupted write blocked the migration: %v", err)
	}
}

func TestRunnerHoldsStateReadsTheLockTable(t *testing.T) {
	dir := t.TempDir()
	if runnerHoldsState(dir) {
		t.Fatal("no lock file, no runner")
	}
	file, err := os.OpenFile(filepath.Join(dir, "runner.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if runnerHoldsState(dir) {
		t.Fatal("an unlocked file counts as a runner")
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if !runnerHoldsState(dir) {
		t.Fatal("a held lock was not seen")
	}
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	if runnerHoldsState(dir) {
		t.Fatal("a released lock was still seen")
	}
}

func TestDrainMarkerMustNameTheLockHolder(t *testing.T) {
	dir := t.TempDir()
	if drainCapable(dir) {
		t.Fatal("no marker")
	}
	file, err := os.OpenFile(filepath.Join(dir, "runner.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := writeDrainMarker(dir); err != nil {
		t.Fatal(err)
	}
	if drainCapable(dir) {
		t.Fatal("a marker without a lock holder was accepted")
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if !drainCapable(dir) {
		t.Fatal("this process holds the lock and wrote the marker")
	}
	// A marker of another PID (a crashed 0.6 runner, then an older runner holding the lock) means nothing.
	if err := os.WriteFile(filepath.Join(dir, drainMarker), []byte("2147483646\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if drainCapable(dir) {
		t.Fatal("a marker of another process was accepted")
	}
	removeDrainMarker(dir)
}

func TestParseLockHolderMatchesDeviceInodeAndKind(t *testing.T) {
	table := `1: POSIX  ADVISORY  WRITE 111 08:01:500 0 EOF
2: FLOCK  ADVISORY  WRITE 222 08:02:500 0 EOF
3: FLOCK  ADVISORY  WRITE 333 08:01:500 0 EOF
4: FLOCK  ADVISORY  READ  444 08:01:501 0 EOF
5: OFDLCK ADVISORY  WRITE 555 08:01:500 0 EOF
`
	if pid, ok := parseLockHolder(table, 8, 1, 500); !ok || pid != 333 {
		t.Fatalf("holder %d %v, want 333 (same inode on another device and other lock kinds must not match)", pid, ok)
	}
	if pid, ok := parseLockHolder(table, 8, 2, 500); !ok || pid != 222 {
		t.Fatalf("holder %d %v, want 222", pid, ok)
	}
	if _, ok := parseLockHolder(table, 9, 1, 500); ok {
		t.Fatal("matched a device that holds nothing")
	}
	if _, ok := parseLockHolder(table, 8, 1, 50); ok {
		t.Fatal("matched a prefix of an inode number")
	}
}

func TestAnActiveAttemptIsNeverSetAsideOrStartedTwice(t *testing.T) {
	f := &fakeCentral{t: t, offers: []assignment{offerN(1), offerN(1)}}
	r, state, gate := slotRunner(t, f, executionConfig{CentralSlots: 3})
	r.mustCycle(t, t.Context())
	gate.waitStarted(t)
	path := filepath.Join(state.dir, attemptsDir, attemptN(1).AttemptID+".json")
	if err := os.WriteFile(path, []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	// The record of a running attempt is damaged: it stays where it is, no worker is added, and the replayed offer
	// (the server's second answer for the same attempt) is ignored although no held id names it.
	r.mustCycle(t, t.Context())
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the record of an active attempt was moved: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(state.dir, rejectedDir)); len(entries) != 0 {
		t.Fatal("an active record was quarantined")
	}
	if len(gate.started) != 0 || len(r.activeIDs()) != 1 {
		t.Fatalf("a second worker ran for the same attempt")
	}
	gate.finish(1, outcome{status: "succeeded"})
	r.wait()
}

func TestDrainStopsClaimingWaitsForTheRunAndExitsClean(t *testing.T) {
	f := &fakeCentral{t: t, offers: []assignment{offerN(1), offerN(2)}}
	r, state, gate := slotRunner(t, f, executionConfig{CentralSlots: 2})
	r.config.PollSeconds = 30 // only events move the loop in this test
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- r.run(ctx, credentials{ExpiresAt: time.Now().Add(24 * time.Hour)}) }()
	gate.waitStarted(t) // first claim runs
	r.beginDrain("test")
	// The run is still in flight: the runner must not have exited, and must not claim any more.
	select {
	case err := <-result:
		t.Fatalf("the runner exited with a run in flight: %v", err)
	default:
	}
	claimsAtDrain := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.claims) }
	before := claimsAtDrain()
	gate.finish(1, outcome{status: "succeeded"})
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("drain ended with %v", err)
		}
	case <-time.After(testWait):
		t.Fatal("the runner did not exit after the drained run was reported")
	}
	if after := claimsAtDrain(); after != before {
		t.Fatalf("claims during drain: %d before, %d after", before, after)
	}
	f.mu.Lock()
	reported := len(f.results)
	f.mu.Unlock()
	if reported != 1 {
		t.Fatalf("%d results reported", reported)
	}
	if _, err := os.Stat(filepath.Join(state.dir, attemptsDir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a clean drain must leave no attempts/ directory: %v", err)
	}
}

func TestDrainFileAndStartupRules(t *testing.T) {
	f := &fakeCentral{t: t}
	r, state, _ := slotRunner(t, f, executionConfig{})
	if err := os.WriteFile(filepath.Join(state.dir, drainFile), nil, 0600); err != nil {
		t.Fatal(err)
	}
	r.checkDrainFile()
	if !r.draining.Load() {
		t.Fatal("the drain file did not start a drain")
	}
	// Nothing in flight: drained at once, the file and attempts/ are gone, the exit is clean.
	if !r.drained() {
		t.Fatal("an idle runner in drain must be drained")
	}
	if err := r.finishDrain(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state.dir, drainFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the drain file survived the drain")
	}
	// A starting runner clears a request left from before (the process that drained is gone).
	if err := os.WriteFile(filepath.Join(state.dir, drainFile), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := clearDrainFile(state.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state.dir, drainFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a stale drain file was kept at start")
	}
}

func TestDrainWithARecordLeftIsNotDrained(t *testing.T) {
	f := &fakeCentral{t: t}
	r, state, _ := slotRunner(t, f, executionConfig{})
	record := &attemptRecord{Offer: offerN(1), StartEventID: attemptN(9).AttemptID, Result: &resultReport{attemptRef: attemptN(1), EventID: attemptN(8).AttemptID, Status: "succeeded"}}
	if err := state.writeAttempt(record); err != nil {
		t.Fatal(err)
	}
	r.beginDrain("test")
	if r.drained() {
		t.Fatal("drained with an unreported attempt")
	}
	if err := state.removeEmptyAttemptsDir(); err != nil {
		t.Fatal(err)
	}
	if n := spooled(t, state); n != 1 {
		t.Fatal("removeEmptyAttemptsDir removed a record")
	}
}

func TestDrainCommand(t *testing.T) {
	dir := t.TempDir()
	attempts := filepath.Join(dir, attemptsDir)
	if err := os.MkdirAll(attempts, 0700); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(attempts, attemptN(1).AttemptID+".json")
	if err := os.WriteFile(record, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	var polls int
	alive := true
	deps := drainDeps{
		now:     time.Now,
		running: func(string) bool { return alive },
		capable: func(string) bool { return true },
		sleep: func(context.Context, time.Duration) error {
			polls++
			if polls == 3 {
				_ = os.Remove(record) // the runner reported the attempt
			}
			if polls == 4 {
				alive = false // and exited
			}
			return nil
		},
	}
	var out bytes.Buffer
	// --timeout 0 is a probe: it reports and asks for nothing.
	if err := runDrain(t.Context(), dir, true, 0, &out, deps); !errors.Is(err, errDrainPending) {
		t.Fatalf("probe with an attempt in flight: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, drainFile)); err == nil {
		t.Fatal("a probe asked the runner to drain")
	}
	// --wait asks, then waits until the record is gone.
	out.Reset()
	if err := runDrain(t.Context(), dir, true, -1, &out, deps); err != nil || polls != 4 {
		t.Fatalf("wait: %v after %d polls\n%s", err, polls, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, drainFile)); err != nil {
		t.Fatal("--wait did not create the drain file")
	}
	if err := runDrain(t.Context(), dir, true, 0, &out, deps); err != nil {
		t.Fatalf("probe with nothing in flight: %v", err)
	}
	// A timeout with the attempt still there.
	alive = true
	if err := os.WriteFile(record, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	deps.now = func() time.Time { clock = clock.Add(time.Minute); return clock }
	deps.sleep = func(context.Context, time.Duration) error { return nil }
	if err := runDrain(t.Context(), dir, true, 5*time.Minute, &out, deps); !errors.Is(err, errDrainPending) || !strings.Contains(out.String(), "timed out") {
		t.Fatalf("timeout: %v\n%s", err, out.String())
	}
	// An older runner (no drain) in flight: nothing is asked of it, the answer is exit status 5.
	if err := os.WriteFile(record, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(dir, drainFile))
	old := deps
	old.capable = func(string) bool { return false }
	out.Reset()
	if err := runDrain(t.Context(), dir, true, -1, &out, old); !errors.Is(err, errDrainUnsupported) || !strings.Contains(out.String(), "predates drain") {
		t.Fatalf("older runner: %v\n%s", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, drainFile)); err == nil {
		t.Fatal("a drain file was created for a runner that cannot drain")
	}
	// The probe is allowed against it, and exits 5 (not 4) while attempts are in flight.
	if err := runDrain(t.Context(), dir, true, 0, &out, old); !errors.Is(err, errDrainUnsupported) {
		t.Fatalf("probe of an older runner: %v", err)
	}
	// A runner that is not running cannot report: waiting would never end.
	deps.running = func(string) bool { return false }
	out.Reset()
	if err := runDrain(t.Context(), dir, true, -1, &out, deps); !errors.Is(err, errDrainPending) || !strings.Contains(out.String(), "not running") {
		t.Fatalf("stopped runner: %v\n%s", err, out.String())
	}
	// Without --wait it only asks.
	if err := runDrain(t.Context(), dir, false, -1, &out, deps); err != nil {
		t.Fatalf("no wait: %v", err)
	}
	// A Local run in flight counts as well.
	_ = os.Remove(record)
	if err := os.MkdirAll(filepath.Join(dir, localDir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, localDir, localStateFile), []byte(`{"version":1,"jobs":{"j":{"running":{"tick":"2026-12-01T00:00:00Z"}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runDrain(t.Context(), dir, true, 0, &out, deps); !errors.Is(err, errDrainPending) {
		t.Fatalf("a Local run in flight: %v", err)
	}
}

// With the records gone but the process still running, --wait keeps waiting until it has exited.
func TestDrainWaitsForTheProcessToExit(t *testing.T) {
	dir := t.TempDir()
	polls := 0
	deps := drainDeps{
		now:     time.Now,
		capable: func(string) bool { return true },
		running: func(string) bool { return polls < 3 },
		sleep:   func(context.Context, time.Duration) error { polls++; return nil },
	}
	var out bytes.Buffer
	if err := runDrain(t.Context(), dir, true, -1, &out, deps); err != nil || polls != 3 {
		t.Fatalf("%v after %d polls", err, polls)
	}
	// A probe does not wait for anything.
	polls = 0
	deps.running = func(string) bool { return true }
	if err := runDrain(t.Context(), dir, true, 0, &out, deps); err != nil || polls != 0 {
		t.Fatalf("probe: %v %d", err, polls)
	}
	// And the wait is bounded.
	clock := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	deps.now = func() time.Time { clock = clock.Add(time.Minute); return clock }
	if err := runDrain(t.Context(), dir, true, 5*time.Minute, &out, deps); !errors.Is(err, errDrainPending) {
		t.Fatalf("a process that never exits: %v", err)
	}
}

func TestLegacyAttemptRecordMovesIntoAttemptsAndIsResolved(t *testing.T) {
	f := &fakeCentral{t: t}
	r, state, _ := slotRunner(t, f, executionConfig{})
	record := attemptRecord{Offer: offerN(1), StartEventID: attemptN(9).AttemptID}
	if err := state.write(attemptFile, &record); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(filepath.Join(state.dir, attemptFile))
	if err := state.migrateLegacyAttempt(); err != nil {
		t.Fatal(err)
	}
	moved, err := os.ReadFile(filepath.Join(state.dir, attemptsDir, attemptN(1).AttemptID+".json"))
	if err != nil || !bytes.Equal(original, moved) {
		t.Fatalf("the record must move with the same content: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state.dir, attemptFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the legacy file is still there")
	}
	// It is an attempt without a result and without a worker: recorded as unknown, reported, removed. No task runs.
	r.runTask = func(context.Context, task, int, []*regexp.Regexp) outcome {
		t.Error("a task was started")
		return outcome{}
	}
	r.mustCycle(t, t.Context())
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.results) != 1 || f.results[0].Status != "unknown" || spooled(t, state) != 0 {
		t.Fatalf("results %+v, records %d", f.results, spooled(t, state))
	}
}

func TestStartRefusesALegacyRecordBesideNewOnes(t *testing.T) {
	state := &stateStore{dir: t.TempDir()}
	legacy := attemptRecord{Offer: offerN(1), StartEventID: attemptN(9).AttemptID}
	if err := state.write(attemptFile, &legacy); err != nil {
		t.Fatal(err)
	}
	other := attemptRecord{Offer: offerN(2), StartEventID: attemptN(9).AttemptID}
	if err := state.writeAttempt(&other); err != nil {
		t.Fatal(err)
	}
	if err := state.migrateLegacyAttempt(); err == nil || !strings.Contains(err.Error(), "both") {
		t.Fatalf("a runner started with both layouts: %v", err)
	}
	if _, err := state.readAttempts(testBinding()); err == nil {
		t.Fatal("records were read from a state that is both old and new")
	}
	// An empty attempts/ beside a legacy file is fine (a drained new runner leaves none; an older one never made it).
	if err := os.Remove(filepath.Join(state.dir, attemptsDir, attemptN(2).AttemptID+".json")); err != nil {
		t.Fatal(err)
	}
	if err := state.migrateLegacyAttempt(); err != nil {
		t.Fatalf("an empty attempts/ must not block the migration: %v", err)
	}
}

func TestCleanDrainLeavesTheStateAnOlderReleaseCanRead(t *testing.T) {
	// The downgrade rule of the README: only a drained state is safe, because attempts/ is gone and no record is
	// left in a layout the older runner does not know.
	f := &fakeCentral{t: t, offers: []assignment{offerN(1)}}
	r, state, gate := slotRunner(t, f, executionConfig{})
	r.mustCycle(t, t.Context())
	gate.waitStarted(t)
	gate.finish(1, outcome{status: "succeeded"})
	r.wait()
	r.mustCycle(t, t.Context()) // reports and clears the record
	r.beginDrain("test")
	if !r.drained() {
		t.Fatal("not drained")
	}
	if err := r.finishDrain(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(state.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == attemptsDir || e.Name() == attemptFile {
			t.Fatalf("%s left behind by a clean drain", e.Name())
		}
	}
}

func TestLocalTicksAreSkippedWhileDrainingAndHonourThePool(t *testing.T) {
	f := newLocalFixture(t)
	f.own()
	f.advance(2 * time.Minute)
	f.r.beginDrain("test")
	f.tick()
	f.settle()
	if f.runs() != 0 {
		t.Fatal("a Local tick started a run while draining")
	}
	if got := f.statuses(); len(got) == 0 || !strings.HasSuffix(got[len(got)-1], ":skipped_overlap") {
		t.Fatalf("draining tick not reported skipped_overlap: %v", got)
	}
	f.r.draining.Store(false)
	// The Local pool is bounded by execution.local_slots and by max_tasks, and a Local run releases its token.
	f.r.config.Execution = executionConfig{LocalSlots: 1, MaxTasks: 1}
	f.r.slots = nil
	if !f.r.pools().tryAcquire(poolLocal) {
		t.Fatal("pool refused its only token")
	}
	f.advance(time.Minute)
	f.tick()
	f.settle()
	if f.runs() != 0 {
		t.Fatal("a Local run started with the pool exhausted")
	}
	f.r.pools().release(poolLocal)
	f.advance(time.Minute)
	f.tick()
	f.settle()
	if f.runs() != 1 {
		t.Fatalf("runs = %d once the pool was free", f.runs())
	}
	if _, l := f.r.pools().used(); l != 0 {
		t.Fatalf("a finished Local run kept its token: %d", l)
	}
}

func TestClaimOfAHeldAttemptIsIgnored(t *testing.T) {
	// A server that replays an attempt the runner holds must not make the task run twice.
	f := &fakeCentral{t: t, offers: []assignment{offerN(1), offerN(1)}}
	r, _, gate := slotRunner(t, f, executionConfig{CentralSlots: 2})
	r.mustCycle(t, t.Context())
	gate.waitStarted(t)
	r.mustCycle(t, t.Context())
	if len(gate.started) != 0 {
		t.Fatal("the same attempt was started twice")
	}
	gate.finish(1, outcome{status: "succeeded"})
	r.wait()
}

// The exact key sets the runner sends. backend/runner_wire_test.go decodes the same bodies strictly with the server
// structs, so a field added on one side only fails a test on the other.
func TestRunnerRequestBodiesHaveTheAgreedKeys(t *testing.T) {
	keys := func(m map[string]any) string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	ceiling := 3600
	f := &fakeCentral{t: t, offers: []assignment{offerN(1), offerN(2)}, ceiling: &ceiling}
	r, _, gate := slotRunner(t, f, executionConfig{CentralSlots: 2})
	r.mustCycle(t, t.Context())
	gate.waitStarted(t)
	r.mustCycle(t, t.Context())
	gate.waitStarted(t)
	r.mu.Lock()
	for _, w := range r.active {
		w.setStarted(time.Now())
	}
	r.mu.Unlock()
	r.checkRound(t.Context())
	want := func(extra ...string) string {
		all := append([]string{"environment", "protocol_version", "runner_id", "scope_id"}, extra...)
		slices.Sort(all)
		return strings.Join(all, ",")
	}
	f.mu.Lock()
	heartbeat, claims, batches := f.heartbeats[0], slices.Clone(f.claims), slices.Clone(f.batches)
	f.mu.Unlock()
	if got := keys(heartbeat); got != want("capabilities", "profile", "tasks") {
		t.Fatalf("heartbeat keys %s", got)
	}
	if got := keys(claims[0]); got != want() {
		t.Fatalf("idle claim keys %s", got)
	}
	if got := keys(claims[1]); got != want("held_attempt_ids") {
		t.Fatalf("claim keys %s", got)
	}
	if got := keys(batches[0]); got != want("attempts") {
		t.Fatalf("batched check keys %s", got)
	}
	for _, item := range batches[0]["attempts"].([]any) {
		if got := keys(item.(map[string]any)); got != "attempt_id,execution_id,revision_id,target_id" {
			t.Fatalf("batched entry keys %s", got)
		}
	}
	gate.finish(1, outcome{status: "succeeded"})
	gate.finish(2, outcome{status: "succeeded"})
	r.wait()
}

func TestReadAttemptsLeavesAWritersTemporaryFileAlone(t *testing.T) {
	// A concurrent writeAttempt owns its .runner-write-* file until the rename. Removing it from a reader failed the write
	// ("rename .runner-write-...: no such file or directory"); only openStateStore clears temporary files, at start.
	state := &stateStore{dir: t.TempDir()}
	if err := os.MkdirAll(filepath.Join(state.dir, attemptsDir), 0700); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(state.dir, attemptsDir, ".runner-write-123")
	if err := os.WriteFile(tmp, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := state.readAttempts(testBinding()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tmp); err != nil {
		t.Fatalf("readAttempts removed a temporary file that may belong to a writer: %v", err)
	}
}

func TestWritesSurviveConcurrentReadAttempts(t *testing.T) {
	state := &stateStore{dir: t.TempDir()}
	stop := make(chan struct{})
	readerDone := make(chan error, 1)
	go func() {
		for {
			select {
			case <-stop:
				readerDone <- nil
				return
			default:
			}
			if _, err := state.readAttempts(testBinding()); err != nil {
				readerDone <- err
				return
			}
		}
	}()
	for i := 1; i <= 200; i++ {
		record := attemptRecord{Offer: offerN(i)}
		if err := state.writeAttempt(&record); err != nil {
			close(stop)
			t.Fatalf("write %d failed while attempts were being read: %v", i, err)
		}
	}
	close(stop)
	if err := <-readerDone; err != nil {
		t.Fatal(err)
	}
}

func TestClearWriteTempsRemovesOnlyInterruptedWrites(t *testing.T) {
	dir := t.TempDir()
	if err := clearWriteTemps(filepath.Join(dir, "missing")); err != nil {
		t.Fatalf("a missing directory is fine: %v", err)
	}
	for _, name := range []string{".runner-write-1", ".runner-write-2", "keep.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := clearWriteTemps(dir); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "keep.json" {
		t.Fatalf("left %v, want only keep.json", entries)
	}
}

func TestPruneRejectedLeavesAWritersTemporaryFileAlone(t *testing.T) {
	state := &stateStore{dir: t.TempDir()}
	dir := filepath.Join(state.dir, rejectedDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, ".runner-write-9")
	if err := os.WriteFile(tmp, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	state.pruneRejected(dir, time.Now())
	if _, err := os.Stat(tmp); err != nil {
		t.Fatalf("pruneRejected removed a temporary file that may belong to a writer: %v", err)
	}
}

// The local schedule syncs only after a heartbeat of this process was accepted: a refused or failed one must not open it.
func TestHeartbeatSentFlagFollowsAcceptedHeartbeats(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusUnauthorized)
	r := &runner{}
	r.client = testHTTPS(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(int(status.Load())) })
	for _, code := range []int32{http.StatusUnauthorized, http.StatusServiceUnavailable} {
		status.Store(code)
		if err := r.heartbeat(t.Context()); err == nil {
			t.Fatalf("a %d heartbeat succeeded", code)
		}
		if r.heartbeatSent.Load() {
			t.Fatalf("heartbeatSent set after a %d heartbeat", code)
		}
	}
	status.Store(http.StatusNoContent)
	if err := r.heartbeat(t.Context()); err != nil || !r.heartbeatSent.Load() {
		t.Fatalf("accepted heartbeat: err=%v sent=%t", err, r.heartbeatSent.Load())
	}
}

// A batched check answered 200 with a body the runner cannot read changes nothing (the lease renewal stays the
// authority), but it is logged, at most once every ten minutes, so an incompatible answer is not silent.
func TestUnreadableBatchedCheckIsLoggedAtMostEveryTenMinutes(t *testing.T) {
	var batches atomic.Int32
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		batches.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"protocol_version": 1, "attempts": []map[string]any{{
			"attempt_id": attemptN(1).AttemptID, "canceled": true, "expires_at": time.Now().Add(time.Minute), "member_from_the_future": 1,
		}}})
	})
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r := &runner{client: client, now: func() time.Time { return now }}
	w := newAttemptWorker(attemptN(1))
	w.setStarted(now)
	r.register(w)
	lines := func() int { return strings.Count(logs.String(), "batched check answer could not be used") }
	for _, step := range []struct {
		after time.Duration
		want  int
	}{{0, 1}, {2 * time.Second, 1}, {9 * time.Minute, 1}, {10*time.Minute + 2*time.Second, 2}} {
		now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).Add(step.after)
		r.checkRound(t.Context())
		if got := lines(); got != step.want {
			t.Fatalf("after %s: %d log lines, want %d:\n%s", step.after, got, step.want, logs.String())
		}
	}
	if batches.Load() != 4 {
		t.Fatalf("%d batched checks, want 4", batches.Load())
	}
	if v := w.take(); v.canceled || v.lost {
		t.Fatalf("an unreadable answer must not deliver a verdict: %+v", v)
	}
}

// The checker's ticker fires every checkInterval, but each round reads the clock a little after its tick and the
// next check counts from that reading. A round that reads the clock a little sooner after its tick than the previous
// one must still check: otherwise an attempt is checked every second tick (4 s) instead of every 2 s.
func TestChecksAreDueEveryTickDespiteWakeupJitter(t *testing.T) {
	r, _, _ := slotRunner(t, &fakeCentral{t: t}, executionConfig{CentralSlots: 1})
	tick := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	w := newAttemptWorker(attemptN(1))
	w.setStarted(tick)
	r.register(w)
	// Wake-up delays after each tick: 30 ms, then 5 ms (sooner), then 40 ms, then 1 ms.
	for i, delay := range []time.Duration{30 * time.Millisecond, 5 * time.Millisecond, 40 * time.Millisecond, time.Millisecond} {
		at := tick.Add(time.Duration(i)*checkInterval + delay)
		if got := len(r.dueChecks(at, true)); got != 1 {
			t.Fatalf("tick %d (read at +%s): %d due, want 1", i, delay, got)
		}
		// Never twice within one tick.
		if got := len(r.dueChecks(at.Add(checkInterval/4), true)); got != 0 {
			t.Fatalf("tick %d: checked again a quarter tick later", i)
		}
	}
}

// A run older than youngRunAge on a batched server is checked every longRunCheckInterval, exactly, whatever the
// wake-up jitter: neither a tick early nor 2 s late.
func TestOldRunsAreCheckedEveryTenSecondsDespiteWakeupJitter(t *testing.T) {
	r, _, _ := slotRunner(t, &fakeCentral{t: t}, executionConfig{CentralSlots: 1})
	started := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	w := newAttemptWorker(attemptN(1))
	w.setStarted(started)
	r.register(w)
	first := started.Add(youngRunAge + time.Minute)
	if got := len(r.dueChecks(first, true)); got != 1 {
		t.Fatalf("first check of an old run: %d due, want 1", got)
	}
	// Next check is 10 s after the reading (due from half a tick early); ticks are 2 s apart with a little jitter.
	jitter := []time.Duration{40 * time.Millisecond, time.Millisecond, 30 * time.Millisecond, 5 * time.Millisecond}
	for i, d := range jitter {
		at := first.Add(time.Duration(i+1) * checkInterval).Add(d)
		if got := len(r.dueChecks(at, true)); got != 0 {
			t.Fatalf("read at +%s: an old run was checked before its %s", at.Sub(first), longRunCheckInterval)
		}
	}
	// 10 s after the reading (inside the half-tick slack the schedule allows) it is due, and then not again.
	at := first.Add(longRunCheckInterval)
	if got := len(r.dueChecks(at, true)); got != 1 {
		t.Fatalf("10 s later: %d due, want 1", got)
	}
	if got := len(r.dueChecks(at.Add(checkInterval), true)); got != 0 {
		t.Fatal("checked again one tick after a slow check")
	}
	if got := len(r.dueChecks(at.Add(longRunCheckInterval-checkInterval/2), true)); got != 1 {
		t.Fatalf("a slow check is due 10 s after the previous one (read half a tick early): %d due, want 1", got)
	}
}
