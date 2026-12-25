package backend

import (
	"encoding/json"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Runner slots, claim replay and the batched check (docs/architecture/managed-scripts.md 3.4, PR R1). The wire is
// exercised exactly as the two runner generations send it: the 0.6 runner (profile, held_attempt_ids, batched check)
// and the 0.5/B2 runner (none of them).

// slotRunnerWith binds a runner that advertises slots/1 and long_run/1 and the given profile.
func (h *longRunHarness) slotRunnerWith(name string, slots int, capabilities ...string) *longRunner {
	h.t.Helper()
	r := h.bind(name, capabilities...)
	r.profile(&runnerProfile{Slots: &slots})
	return r
}

func (r *longRunner) profile(p *runnerProfile) {
	r.h.t.Helper()
	m := r.base()
	m.Tasks = tasksOf(taskRef{"system-check", "1", "standard", "1"}, taskRef{"system-check", "1", "standard", "2"})
	m.Capabilities = r.cap
	m.Profile = p
	if code, _ := r.send("heartbeat", m); code != 204 {
		r.h.t.Fatalf("heartbeat with profile: %d", code)
	}
}

func (r *longRunner) claimHeld(held ...uuid.UUID) (*machineMessage, int, map[string]json.RawMessage) {
	r.h.t.Helper()
	m := r.base()
	for _, id := range held {
		m.HeldAttempts = append(m.HeldAttempts, id.String())
	}
	code, body := r.send("claim", m)
	if code != 200 {
		return nil, code, body
	}
	got := r.base()
	for name, dest := range map[string]*uuid.UUID{"execution_id": &got.Execution, "target_id": &got.Target, "attempt_id": &got.Attempt, "revision_id": &got.Revision} {
		if err := json.Unmarshal(body[name], dest); err != nil {
			r.h.t.Fatal(err)
		}
	}
	return &got, code, body
}

func (r *longRunner) checkBatch(attempts ...machineMessage) (int, []map[string]json.RawMessage, map[string]json.RawMessage) {
	r.h.t.Helper()
	m := r.base()
	for _, a := range attempts {
		m.Attempts = append(m.Attempts, attemptTarget{Attempt: a.Attempt, Execution: a.Execution, Target: a.Target, Revision: a.Revision})
	}
	code, body := r.send("attempts_check", m)
	var items []map[string]json.RawMessage
	if code == 200 {
		if err := json.Unmarshal(body["attempts"], &items); err != nil {
			r.h.t.Fatal(err)
		}
	}
	return code, items, body
}

func claimedSlots(h *longRunHarness, runner uuid.UUID) int {
	h.t.Helper()
	var n int
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.runner_id=$1 AND a.lease_until IS NOT NULL`, &n, runner)
	return n
}

func TestSlotsLetARunnerHoldSeveralAttempts(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("two-slots", 2, slotsCapability, longRunCapability)
	var jobs []uuid.UUID
	for i := range 4 {
		job, _ := h.job("slot-job-"+strconv.Itoa(i), ptr(3600), r.id)
		h.run(job)
		jobs = append(jobs, job)
	}
	a1, _ := r.claim()
	a2, _, _ := r.claimHeld(a1.Attempt)
	if a1 == nil || a2 == nil || a1.Attempt == a2.Attempt {
		t.Fatalf("two slots must give two different attempts: %v %v", a1, a2)
	}
	if again, _, _ := r.claimHeld(a1.Attempt, a2.Attempt); again != nil {
		t.Fatal("a third attempt was offered beyond two slots")
	}
	// Each claim is at most one attempt, and both are held at the center.
	if claimedSlots(h, r.id) != 2 {
		t.Fatalf("%d leases", claimedSlots(h, r.id))
	}
	// A finished attempt frees exactly one slot.
	r.start(*a1)
	m := *a1
	m.Event, m.Status = uuid.New(), "succeeded"
	if code, _ := r.send("result", m); code != 204 {
		t.Fatalf("result: %d", code)
	}
	a3, _, _ := r.claimHeld(a2.Attempt)
	if a3 == nil || a3.Attempt == a1.Attempt || a3.Attempt == a2.Attempt {
		t.Fatalf("a freed slot must give the next attempt: %v", a3)
	}
	if again, _, _ := r.claimHeld(a2.Attempt, a3.Attempt); again != nil {
		t.Fatal("a freed slot was handed out twice")
	}
	// An unknown attempt (started, lease lost) keeps its slot until it is reconciled.
	r.start(*a2)
	h.expireLease(a2.Attempt)
	if h.status(a2.Attempt) != "unknown" {
		t.Fatalf("a2 status %s", h.status(a2.Attempt))
	}
	if again, _, _ := r.claimHeld(a3.Attempt); again != nil {
		t.Fatal("an unknown attempt did not hold its slot")
	}
	_ = jobs
	h.noDuplicates()
}

// An older runner (no slots/1 in its capabilities) keeps exactly one slot, whatever a profile says.
func TestRunnerWithoutSlotsCapabilityKeepsOneSlot(t *testing.T) {
	h := newLongRunHarness(t)
	for _, caps := range [][]string{nil, {longRunCapability}} {
		r := h.slotRunnerWith("one-slot-"+strconv.Itoa(len(caps)), 4, caps...)
		for i := range 2 {
			job, _ := h.job("job-"+strconv.Itoa(len(caps))+"-"+strconv.Itoa(i), ptr(3600), r.id)
			h.run(job)
		}
		first, _ := r.claim()
		if first == nil {
			t.Fatal("no attempt offered")
		}
		// The previous protocol: no held list. The first attempt is claimed and not started, so this is its replay.
		if second, _ := r.claim(); second == nil || second.Attempt != first.Attempt {
			t.Fatalf("an older runner must get its own attempt back, got %v", second)
		}
		r.start(*first)
		if second, _ := r.claim(); second != nil {
			t.Fatal("a second attempt was offered to a one-slot runner")
		}
	}
}

func TestClaimReplayAndHeldAttemptIDs(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("replay", 2, slotsCapability, longRunCapability)
	for i := range 3 {
		job, _ := h.job("replay-job-"+strconv.Itoa(i), ptr(3600), r.id)
		h.run(job)
	}
	a1, _, _ := r.claimHeld()
	// A lost reply: the runner does not know a1, so the claim replays it (same attempt, same lease).
	replay, _, _ := r.claimHeld()
	if replay == nil || replay.Attempt != a1.Attempt {
		t.Fatalf("a lost claim must be replayed: %v", replay)
	}
	if claimedSlots(h, r.id) != 1 {
		t.Fatalf("a replay took a slot: %d", claimedSlots(h, r.id))
	}
	// The runner holds a1: the claim skips the replay and takes the next attempt, one per request.
	a2, _, _ := r.claimHeld(a1.Attempt)
	if a2 == nil || a2.Attempt == a1.Attempt || claimedSlots(h, r.id) != 2 {
		t.Fatalf("held attempts must not be replayed: %v", a2)
	}
	// Both held, no slot left: nothing is offered, and the held ones are not replayed either.
	if again, code, _ := r.claimHeld(a1.Attempt, a2.Attempt); again != nil || code != 204 {
		t.Fatalf("expected nothing: %v %d", again, code)
	}
	// held_attempt_ids is bounded by the slots and must hold distinct UUIDs: 422 /held_attempt_ids.
	bad := func(ids ...string) {
		t.Helper()
		m := r.base()
		m.HeldAttempts = ids
		code, body := r.send("claim", m)
		var pointers []string
		if code == 422 {
			var problem struct {
				Errors []struct {
					Pointer string `json:"pointer"`
				} `json:"errors"`
			}
			data, _ := json.Marshal(body)
			_ = json.Unmarshal(data, &problem)
			for _, e := range problem.Errors {
				pointers = append(pointers, e.Pointer)
			}
		}
		if code != 422 || len(pointers) == 0 || pointers[0][:len("/held_attempt_ids")] != "/held_attempt_ids" {
			t.Fatalf("held %v: %d %v", ids, code, body)
		}
	}
	one, two, three := uuid.NewString(), uuid.NewString(), uuid.NewString()
	bad(one, two, three) // more than the two slots
	bad("not-a-uuid")
	bad(one, one)
	bad(uuid.Nil.String())
	// A one-slot runner may list one.
	solo := h.slotRunnerWith("solo", 1, slotsCapability)
	m := solo.base()
	m.HeldAttempts = []string{one, two}
	if code, _ := solo.send("claim", m); code != 422 {
		t.Fatalf("two held for one slot: %d", code)
	}
	h.noDuplicates()
}

func TestHeartbeatProfileIsValidatedStoredAndCleared(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("profile", slotsCapability, longRunCapability)
	stored := func() string {
		var p string
		h.scalar(`SELECT profile::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &p, r.id)
		return p
	}
	r.profile(&runnerProfile{Slots: ptr(3), MaxRunSeconds: ptr(7200)})
	var p map[string]int
	if err := json.Unmarshal([]byte(stored()), &p); err != nil || p["slots"] != 3 || p["max_run_seconds"] != 7200 || len(p) != 2 {
		t.Fatalf("profile %s", stored())
	}
	for _, bad := range []runnerProfile{{Slots: ptr(0)}, {Slots: ptr(17)}, {MaxRunSeconds: ptr(59)}, {MaxRunSeconds: ptr(21601)}} {
		m := r.base()
		m.Tasks, m.Capabilities, m.Profile = []heartbeatTask{}, r.cap, &bad
		if code, _ := r.send("heartbeat", m); code != 422 {
			t.Fatalf("profile %+v: %d", bad, code)
		}
	}
	if err := json.Unmarshal([]byte(stored()), &p); err != nil || p["slots"] != 3 {
		t.Fatalf("a refused heartbeat changed the profile: %s", stored())
	}
	// A heartbeat without a profile (an older runner, or a downgrade) clears it.
	r.heartbeat()
	if stored() != "{}" {
		t.Fatalf("profile after a plain heartbeat: %s", stored())
	}
	// The advertised maximum is what a revision is checked against (B2 reads it).
	r.profile(&runnerProfile{Slots: ptr(1), MaxRunSeconds: ptr(1800)})
	draft := h.settings
	draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.MaxRunSeconds, draft.Reason = "test", "over-cap", "manual", []uuid.UUID{r.id}, ptr(3600), "cap"
	if _, pointers := h.call("create_job", uuid.Nil, uuid.Nil, "", draft, 422); !slices.Equal(pointers, []string{"/max_run_seconds"}) {
		t.Fatalf("above the machine cap: %v", pointers)
	}
}

func TestBatchedCheckAnswersEveryHeldAttempt(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("batch", 3, slotsCapability, longRunCapability)
	var attempts []machineMessage
	var jobs []uuid.UUID
	for i := range 3 {
		job, _ := h.job("batch-job-"+strconv.Itoa(i), ptr(7200), r.id)
		h.run(job)
		jobs = append(jobs, job)
		var held []uuid.UUID
		for _, a := range attempts {
			held = append(held, a.Attempt)
		}
		a, _, _ := r.claimHeld(held...)
		r.start(*a)
		attempts = append(attempts, *a)
	}
	// Cancel the second.
	var version int64
	h.scalar(`SELECT version FROM cronhub.execution_attempts WHERE id=$1`, &version, attempts[1].Attempt)
	h.call("cancel", attempts[1].Attempt, uuid.Nil, `"v`+strconv.FormatInt(version, 10)+`"`, changeRequest{Reason: "stop"}, 200)
	// An attempt that does not exist for this runner.
	ghost := attempts[0]
	ghost.Attempt = uuid.New()
	code, items, _ := r.checkBatch(attempts[0], attempts[1], attempts[2], ghost)
	if code != 200 || len(items) != 4 {
		t.Fatalf("batched check: %d %d items", code, len(items))
	}
	for i, want := range []bool{false, true, false} {
		var id uuid.UUID
		_ = json.Unmarshal(items[i]["attempt_id"], &id)
		if id != attempts[i].Attempt || string(items[i]["canceled"]) != strconv.FormatBool(want) {
			t.Fatalf("item %d = %v", i, items[i])
		}
		// The same answer a single check gives.
		single := r.base()
		single.Attempt, single.Execution, single.Target, single.Revision = attempts[i].Attempt, attempts[i].Execution, attempts[i].Target, attempts[i].Revision
		_, one := r.send("check", single)
		if string(one["canceled"]) != string(items[i]["canceled"]) || string(one["expires_at"]) != string(items[i]["expires_at"]) {
			t.Fatalf("item %d differs from a single check: %v %v", i, items[i], one)
		}
		if c := intField(t, items[i], "ceiling_remaining_seconds"); c < 7200+120-10 || c > 7200+120 {
			t.Fatalf("item %d ceiling %d", i, c)
		}
	}
	if string(items[3]["canceled"]) != "true" || string(items[3]["code"]) != `"not_found"` || items[3]["expires_at"] != nil {
		t.Fatalf("a missing attempt = %v", items[3])
	}
	// Input rules: 1 to 16 distinct, complete entries.
	if code, _, _ := r.checkBatch(); code != 422 {
		t.Fatalf("empty batch: %d", code)
	}
	if code, _, _ := r.checkBatch(attempts[0], attempts[0]); code != 422 {
		t.Fatalf("duplicate: %d", code)
	}
	many := make([]machineMessage, 17)
	for i := range many {
		many[i] = attempts[0]
		many[i].Attempt = uuid.New()
	}
	if code, _, _ := r.checkBatch(many...); code != 422 {
		t.Fatalf("17 attempts: %d", code)
	}
	incomplete := attempts[0]
	incomplete.Target = uuid.Nil
	if code, _, _ := r.checkBatch(incomplete); code != 422 {
		t.Fatalf("incomplete entry: %d", code)
	}
	// Another runner's attempt is not found for this one, never answered.
	other := h.slotRunnerWith("other", 1, slotsCapability, longRunCapability)
	if code, items, _ := other.checkBatch(attempts[0]); code != 200 || string(items[0]["code"]) != `"not_found"` {
		t.Fatalf("another runner's attempt: %d %v", code, items)
	}
	_ = jobs
}

// What an older runner sees is unchanged: no new field in any reply, one attempt, per-attempt check.
func TestOlderRunnerWireIsUnchanged(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("older")
	job, _ := h.job("older-job", ptr(3600), r.id)
	h.run(job)
	a, claim := r.claim()
	for name := range claim {
		switch name {
		case "protocol_version", "runner_id", "scope_id", "environment", "execution_id", "target_id", "attempt_id", "revision_id",
			"task_id", "task_version", "policy_id", "policy_version", "expires_at":
		default:
			t.Fatalf("claim reply carries %q, which a 0.5 runner would refuse", name)
		}
	}
	start := r.start(*a)
	single := r.base()
	single.Attempt, single.Execution, single.Target, single.Revision = a.Attempt, a.Execution, a.Target, a.Revision
	_, check := r.send("check", single)
	for _, reply := range []map[string]json.RawMessage{start, check} {
		keys := make([]string, 0, len(reply))
		for name := range reply {
			keys = append(keys, name)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, []string{"canceled", "expires_at"}) {
			t.Fatalf("lease reply keys %v", keys)
		}
	}
	// The batched answer for a runner without long_run/1 has no ceiling either.
	if code, items, _ := r.checkBatch(*a); code != 200 || items[0]["ceiling_remaining_seconds"] != nil {
		t.Fatalf("batched answer for an older runner: %d %v", code, items)
	}
	_ = time.Second
}

// Concurrent claims of one runner are serialized by the lock on its binding: the slots are never exceeded and no
// attempt is offered twice.
func TestConcurrentClaimsNeverExceedTheSlots(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("racing", 2, slotsCapability, longRunCapability)
	for i := range 5 {
		job, _ := h.job("race-job-"+strconv.Itoa(i), ptr(3600), r.id)
		h.run(job)
	}
	const claimers = 8
	var mu sync.Mutex
	known := map[uuid.UUID]bool{} // what the runner learned so far; a claimer with a stale view may see a replay
	var wg sync.WaitGroup
	for range claimers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 3 {
				mu.Lock()
				held := make([]uuid.UUID, 0, len(known))
				for id := range known {
					held = append(held, id)
				}
				mu.Unlock()
				if a, _, _ := r.claimHeld(held...); a != nil {
					mu.Lock()
					known[a.Attempt] = true
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if claimedSlots(h, r.id) != 2 || len(known) != 2 {
		t.Fatalf("%d leases, %d distinct attempts offered, want exactly 2", claimedSlots(h, r.id), len(known))
	}
	h.noDuplicates()
}

// A Local attempt that is unknown keeps a lease, but it is not a Central run: it holds no slot (3.4).
func TestLocalAttemptsHoldNoCentralSlot(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("local-unknown", 1, slotsCapability, longRunCapability)
	for i := range 2 {
		job, _ := h.job("local-slot-"+strconv.Itoa(i), ptr(3600), r.id)
		h.run(job)
	}
	a1, _ := r.claim()
	if second, _ := r.claim(); second == nil || second.Attempt != a1.Attempt {
		t.Fatal("setup: expected the replay of a1")
	}
	// While a1 is a Central attempt it holds the only slot.
	r.start(*a1)
	if next, _ := r.claim(); next != nil {
		t.Fatal("a Central attempt did not hold the slot")
	}
	// Make a1 what the Local report path leaves behind: an unresolved attempt of a Local revision.
	h.exec(`UPDATE cronhub.job_revisions SET mode='local',schedule='* * * * *',timezone='UTC',offline_ttl_seconds=300 WHERE id=$1`, a1.Revision)
	if next, _ := r.claim(); next == nil || next.Attempt == a1.Attempt {
		t.Fatalf("a Local attempt kept a Central slot: %v", next)
	}
}

func TestBatchedCheckRefusesTopLevelAttemptAddressing(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("strict", 1, slotsCapability, longRunCapability)
	job, _ := h.job("strict-job", ptr(3600), r.id)
	h.run(job)
	a, _ := r.claim()
	m := r.base()
	m.Attempts = []attemptTarget{{Attempt: a.Attempt, Execution: a.Execution, Target: a.Target, Revision: a.Revision}}
	m.Target = a.Target
	if code, _ := r.send("attempts_check", m); code != 422 {
		t.Fatalf("top-level target_id: %d", code)
	}
	// Answers keep the request order whatever the lock order is.
	b := *a
	b.Attempt = uuid.New()
	code, items, _ := r.checkBatch(b, *a)
	var first uuid.UUID
	_ = json.Unmarshal(items[0]["attempt_id"], &first)
	if code != 200 || first != b.Attempt {
		t.Fatalf("answers out of request order: %d", code)
	}
}
