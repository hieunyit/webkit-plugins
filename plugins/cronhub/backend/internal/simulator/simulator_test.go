package simulator

import (
	"reflect"
	"testing"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
)

var epoch = time.Date(2026, time.December, 20, 18, 0, 0, 0, time.UTC)

func setup(t *testing.T, runners []Runner, revisions []Revision, assignments []Assignment) *Simulator {
	t.Helper()
	s, err := New(epoch, 10*time.Second, runners, revisions, assignments)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func schedule(id string, mode governance.Mode, targets ...string) Revision {
	return Revision{ID: id, Mode: mode, Targets: targets, Expression: "* * * * *", Timezone: "UTC"}
}

func grant(runnerID, revisionID string) Assignment {
	return Assignment{RunnerID: runnerID, RevisionID: revisionID, EffectiveFrom: epoch.Add(-time.Hour), ValidUntil: epoch.Add(time.Hour)}
}

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func central(t *testing.T, s *Simulator) int {
	t.Helper()
	id, err := s.TickCentral()
	requireOK(t, err)
	return id
}

func local(t *testing.T, s *Simulator, runnerID string) int {
	t.Helper()
	id, err := s.TickLocal(runnerID)
	requireOK(t, err)
	return id
}

func targets(t *testing.T, s *Simulator, id int, want ...State) Execution {
	t.Helper()
	e, ok := s.Snapshot(id)
	if !ok || len(e.Targets) != len(want) {
		t.Fatalf("execution %d targets = %+v, want states %v", id, e.Targets, want)
	}
	for i := range want {
		if e.Targets[i].State != want[i] {
			t.Fatalf("execution %d target %s = %s, want %s", id, e.Targets[i].RunnerID, e.Targets[i].State, want[i])
		}
	}
	return e
}

func TestCentralTwinTicksKeepApprovedFanOut(t *testing.T) {
	runners := []Runner{{ID: "one", Online: true}, {ID: "two"}, {ID: "three", Online: true, Replies: []Reply{{Denied: true}}}, {ID: "extra", Online: true}}
	rev := schedule("r1", governance.Central, "two", "three", "one")
	s := setup(t, runners, []Revision{rev}, []Assignment{grant("one", rev.ID), grant("two", rev.ID), grant("three", rev.ID)})
	if id := local(t, s, "one"); id != 0 {
		t.Fatalf("local tick started a central execution %d", id)
	}
	rev.Targets[0] = "extra"
	id := central(t, s)
	if again := central(t, s); again != id {
		t.Fatalf("second replica created %d, want %d", again, id)
	}
	e := targets(t, s, id, Succeeded, PolicyDenied, Offline)
	if e.Targets[0].RunnerID != "one" || e.Targets[1].RunnerID != "three" || e.Targets[2].RunnerID != "two" || !e.ScheduledFor.Equal(epoch) {
		t.Fatalf("wrong frozen target set or time: %+v", e)
	}
	requireOK(t, s.SetOnline("two", true))
	central(t, s)
	if s.Starts("one") != 1 || s.Starts("two") != 0 || s.Starts("three") != 0 || s.Starts("extra") != 0 {
		t.Fatal("twin tick, policy denial, reconnect, or unapproved runner started a task")
	}
	if len(e.Targets[1].Attempts) != 1 || !e.Targets[1].Attempts[0].StartedAt.IsZero() {
		t.Fatal("policy denied attempt records an actual start")
	}
}

func TestLocalOfflineExpiryAndPauseAcknowledgement(t *testing.T) {
	long := grant("one", "r1")
	long.OfflineUntil = epoch.Add(time.Minute)
	short := grant("two", "r1")
	short.OfflineUntil = epoch
	short.ValidUntil = epoch
	s := setup(t, []Runner{{ID: "one"}, {ID: "two"}, {ID: "three", Online: true}},
		[]Revision{schedule("r1", governance.Local, "one", "two", "three")}, []Assignment{long, short, grant("three", "r1")})
	requireOK(t, s.RequestPause("one"))
	if err := s.ConfirmPause("one"); err == nil {
		t.Fatal("offline runner confirmed pause")
	}
	id := local(t, s, "one")
	if central(t, s) != id {
		t.Fatal("a local start before the central forecast got a second identity")
	}
	targets(t, s, id, Running, Expected)
	if local(t, s, "two") != 0 {
		t.Fatal("the expired local owner was admitted to the existing tick")
	}
	if local(t, s, "three") != id || local(t, s, "three") != id {
		t.Fatal("the local report or replay did not join the existing tick")
	}
	targets(t, s, id, Running, Succeeded)
	requireOK(t, s.Advance(epoch.Add(time.Minute)))
	atExpiry := local(t, s, "one")
	targets(t, s, atExpiry, Offline, Expected)
	requireOK(t, s.SetOnline("one", true))
	targets(t, s, id, Succeeded, Succeeded)
	requireOK(t, s.ConfirmPause("one"))
	requireOK(t, s.Advance(epoch.Add(2*time.Minute)))
	targets(t, s, local(t, s, "one"), Paused, Expected)
	if s.Starts("one") != 1 || s.Starts("two") != 0 || s.Starts("three") != 1 {
		t.Fatal("local pause, expiry, or central forecast started an extra task")
	}
}

func TestUnknownBlockedUntilReconciledAndOwnerStopped(t *testing.T) {
	r1 := schedule("r1", governance.Central, "one", "two")
	r1.SafeRepeat, r1.MaxRetries = true, 1
	r2 := schedule("r2", governance.Local, "one", "two")
	s := setup(t, []Runner{{ID: "one", Online: true, Replies: []Reply{{Lost: true}}}, {ID: "two", Online: true, Replies: []Reply{{Delay: 20 * time.Second}}}},
		[]Revision{r1, r2}, []Assignment{grant("one", r1.ID), grant("two", r1.ID)})
	id := central(t, s)
	change := grant("one", r2.ID)
	change.EffectiveFrom = epoch
	if err := s.Handoff(change, true); err == nil {
		t.Fatal("transferred a running owner")
	}
	requireOK(t, s.Advance(epoch.Add(10*time.Second)))
	targets(t, s, id, Unknown, Unknown)
	if s.Retry(id, "one") || s.Retry(id, "two") {
		t.Fatal("retried unknown evidence")
	}
	if err := s.Report(id, "one", r2.ID, 1, false, false); err == nil {
		t.Fatal("stale revision resolved an unknown attempt")
	}
	requireOK(t, s.Advance(epoch.Add(time.Minute)))
	change.EffectiveFrom = epoch.Add(time.Minute)
	if err := s.Handoff(change, true); err == nil {
		t.Fatal("transferred an unknown owner")
	}
	overlap := central(t, s)
	targets(t, s, overlap, Overlap, Succeeded)
	e := targets(t, s, id, Unknown, Succeeded)
	want := []State{ledger.Queued, ledger.Claimed, Running, Unknown, Succeeded}
	if got := e.Targets[1].Attempts[0].States; !reflect.DeepEqual(got, want) {
		t.Fatalf("delayed acknowledgement history = %v, want %v", got, want)
	}
	requireOK(t, s.Report(id, "one", r1.ID, 1, false, false))
	requireOK(t, s.Report(id, "one", r1.ID, 1, false, false))
	resolved := targets(t, s, id, Succeeded, Succeeded)
	if got := resolved.Targets[0].Attempts[0].States; !reflect.DeepEqual(got, want) {
		t.Fatalf("replayed evidence history = %v, want %v", got, want)
	}
	if err := s.Handoff(change, false); err == nil {
		t.Fatal("transferred owner without stop confirmation")
	}
	requireOK(t, s.Handoff(change, true))
	if local(t, s, "one") != 0 || s.Starts("one") != 1 {
		t.Fatal("handoff redispatched an old occurrence")
	}
	requireOK(t, s.Advance(epoch.Add(2*time.Minute)))
	next := local(t, s, "one")
	targets(t, s, next, Succeeded, Expected)
	if central(t, s) != next || s.Starts("one") != 2 || s.Starts("two") != 3 {
		t.Fatal("per-runner handoff changed another runner's owner")
	}
}

func TestManualReadinessIdempotencyAndBoundedRetry(t *testing.T) {
	r1 := Revision{ID: "r1", Mode: governance.Manual, Targets: []string{"one", "two"}, SafeRepeat: true, MaxRetries: 1}
	r2 := Revision{ID: "r2", Mode: governance.Manual, Targets: []string{"one"}}
	temporary := Reply{Failed: true, Transient: true}
	s := setup(t, []Runner{{ID: "one", Online: true, Replies: []Reply{temporary, temporary}}, {ID: "two", Replies: []Reply{temporary}}},
		[]Revision{r1, r2}, []Assignment{grant("one", r1.ID), grant("two", r1.ID)})
	if id := central(t, s); id != 0 {
		t.Fatalf("manual revision got recurring execution %d", id)
	}
	if _, err := s.RunManual("operator", "1", r1.ID); err == nil || s.Starts("one") != 0 {
		t.Fatal("manual fan-out partially started while offline")
	}
	requireOK(t, s.SetOnline("two", true))
	requireOK(t, s.ApplyRevision("one", r2.ID))
	if _, err := s.RunManual("operator", "1", r1.ID); err == nil || s.Starts("one") != 0 {
		t.Fatal("manual fan-out started against a stale revision")
	}
	requireOK(t, s.ApplyRevision("one", r1.ID))
	id, err := s.RunManual("operator", "1", r1.ID)
	requireOK(t, err)
	replay, err := s.RunManual("operator", "1", r1.ID)
	requireOK(t, err)
	if id != replay || !s.Retry(id, "one") || s.Retry(id, "one") || !s.Retry(id, "two") {
		t.Fatal("manual replay or bounded retry violated attempt identity")
	}
	if _, err := s.RunManual("operator", "1", r2.ID); err == nil {
		t.Fatal("same manual key accepted a different revision")
	}
	if err := s.Report(id, "two", r1.ID, 1, true, true); err == nil {
		t.Fatal("old result overwrote a new attempt")
	}
	e := targets(t, s, id, Failed, Succeeded)
	if s.Starts("one") != 2 || s.Starts("two") != 2 || e.Targets[1].Attempts[1].Number != 2 || !e.ScheduledFor.IsZero() {
		t.Fatalf("unexpected attempts in %+v", e)
	}
}

func TestCalendarSkipsRepeatedDSTHour(t *testing.T) {
	rev := schedule("r1", governance.Central, "one")
	rev.Expression, rev.Timezone = "30 1 * * *", "America/New_York"
	first := time.Date(2026, time.November, 1, 5, 30, 0, 0, time.UTC)
	a := Assignment{RunnerID: "one", RevisionID: rev.ID, EffectiveFrom: first.Add(-time.Hour), ValidUntil: first.Add(2 * time.Hour)}
	s, err := New(first, time.Second, []Runner{{ID: "one", Online: true}}, []Revision{rev}, []Assignment{a})
	requireOK(t, err)
	targets(t, s, central(t, s), Succeeded)
	requireOK(t, s.Advance(first.Add(time.Hour)))
	if id := central(t, s); id != 0 || s.Starts("one") != 1 {
		t.Fatal("calendar repeated the same local minute")
	}
}

func TestDisconnectAfterStartAndStaleScheduleRevision(t *testing.T) {
	r1 := schedule("r1", governance.Central, "one", "two")
	r2 := schedule("r2", governance.Central, "two")
	s := setup(t, []Runner{
		{ID: "one", Online: true, Replies: []Reply{{Delay: 5 * time.Second, Failed: true, Transient: true}}},
		{ID: "two", Online: true},
	}, []Revision{r1, r2}, []Assignment{grant("one", r1.ID), grant("two", r1.ID)})
	requireOK(t, s.ApplyRevision("two", r2.ID))
	id := central(t, s)
	targets(t, s, id, Running, StaleRevision)
	requireOK(t, s.SetOnline("one", false))
	requireOK(t, s.Advance(epoch.Add(10*time.Second)))
	targets(t, s, id, Unknown, StaleRevision)
	requireOK(t, s.SetOnline("one", true))
	targets(t, s, id, Failed, StaleRevision)
	if s.Retry(id, "one") || s.Starts("one") != 1 || s.Starts("two") != 0 {
		t.Fatal("a default-disabled retry or stale revision started a task")
	}
}

func TestFixtureReplayProducesIdenticalSnapshots(t *testing.T) {
	replay := func() Execution {
		t.Helper()
		s := setup(t, []Runner{{ID: "one", Online: true, Replies: []Reply{{Delay: 15 * time.Second}}}},
			[]Revision{schedule("r1", governance.Central, "one")}, []Assignment{grant("one", "r1")})
		id := central(t, s)
		requireOK(t, s.Advance(epoch.Add(20*time.Second)))
		return targets(t, s, id, Succeeded)
	}
	first, second := replay(), replay()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("same fixture produced different snapshots: %+v and %+v", first, second)
	}
}

func TestCentralSnapshotOmitsStoppedExpiredAndUnassignedRunners(t *testing.T) {
	rev := schedule("r1", governance.Central, "stopped", "expired", "offline", "unassigned")
	stopped := grant("stopped", rev.ID)
	stopped.StoppedAt = epoch
	expired := grant("expired", rev.ID)
	expired.ValidUntil = epoch
	s := setup(t, []Runner{{ID: "stopped", Online: true}, {ID: "expired", Online: true}, {ID: "offline"}, {ID: "unassigned", Online: true}},
		[]Revision{rev}, []Assignment{stopped, expired, grant("offline", rev.ID)})
	id := central(t, s)
	e := targets(t, s, id, Offline)
	if e.Targets[0].RunnerID != "offline" || central(t, s) != id || s.Starts("stopped") != 0 || s.Starts("expired") != 0 || s.Starts("unassigned") != 0 {
		t.Fatalf("invalid scheduled target snapshot: %+v", e)
	}
}

func TestLocalReportJoinsCentralForecast(t *testing.T) {
	rev := schedule("r1", governance.Local, "one", "two")
	s := setup(t, []Runner{{ID: "one", Online: true}, {ID: "two", Online: true}},
		[]Revision{rev}, []Assignment{grant("one", rev.ID), grant("two", rev.ID)})
	id := central(t, s)
	targets(t, s, id, Expected, Expected)
	if local(t, s, "two") != id || local(t, s, "two") != id || central(t, s) != id {
		t.Fatal("local report or replay created a duplicate execution")
	}
	e := targets(t, s, id, Expected, Succeeded)
	if len(e.Targets[1].Attempts) != 1 || e.Targets[1].RevisionID != rev.ID || s.Starts("one") != 0 || s.Starts("two") != 1 {
		t.Fatalf("local report affected the wrong targets: %+v", e)
	}
}

func TestHandoffRequiresSettledLocalExpectation(t *testing.T) {
	old := schedule("old", governance.Local, "one")
	next := schedule("next", governance.Central, "one")
	s := setup(t, []Runner{{ID: "one", Online: true}}, []Revision{old, next}, []Assignment{grant("one", old.ID)})
	id := central(t, s)
	targets(t, s, id, Expected)
	change := grant("one", next.ID)
	change.EffectiveFrom = epoch
	if err := s.Handoff(change, true); err == nil {
		t.Fatal("transferred pending expectation to a new owner")
	}
	if local(t, s, "one") != id {
		t.Fatal("failed handoff changed original owner")
	}
	targets(t, s, id, Succeeded)
	requireOK(t, s.Handoff(change, true))
	if central(t, s) != id || s.Starts("one") != 1 {
		t.Fatal("handoff repeated a settled occurrence")
	}
}

func TestMixedOwnerRolloutRejectsIncompatibleTick(t *testing.T) {
	old := schedule("old", governance.Central, "one", "two")
	for _, change := range []string{"targets", "expression", "timezone"} {
		t.Run(change, func(t *testing.T) {
			next := schedule("next", governance.Local, "two", "one")
			switch change {
			case "targets":
				next.Targets = []string{"one"}
			case "expression":
				next.Expression = "1 * * * *"
			case "timezone":
				next.Timezone = "Asia/Ho_Chi_Minh"
			}
			s := setup(t, []Runner{{ID: "one", Online: true}, {ID: "two", Online: true}}, []Revision{old, next}, []Assignment{grant("one", old.ID), grant("two", old.ID)})
			move := grant("one", next.ID)
			move.EffectiveFrom = epoch
			// As in ledger.Assign the owner can change, but no tick is valid
			// until every effective owner agrees on the approved set and calendar.
			requireOK(t, s.Handoff(move, true))
			if id, err := s.TickCentral(); id != 0 || err != ledger.ErrConflict {
				t.Fatal("central accepted incompatible rollout", id, err)
			}
			if id, err := s.TickLocal("one"); id != 0 || err != ledger.ErrConflict {
				t.Fatal("local accepted incompatible rollout", id, err)
			}
			if _, exists := s.Snapshot(1); exists || s.Starts("one") != 0 || s.Starts("two") != 0 {
				t.Fatal("incompatible rollout started work")
			}
		})
	}
}
