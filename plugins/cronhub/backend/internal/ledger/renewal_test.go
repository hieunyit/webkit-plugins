package ledger

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/jackc/pgx/v5"
)

// runningAttempt records a central tick and takes it to running at tick+1s with the base lease granted at tick.
func runningAttempt(t *testing.T, tx pgx.Tx) (Address, Revision, []uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	ref, ids := fixture(t, tx, governance.Central)
	id, _, err := RecordOnlineTick(ctx, tx, Request{Revision: ref, ScheduledFor: tick}, tick)
	if err != nil {
		t.Fatal(err)
	}
	key := Address{ScopeID: ref.ScopeID, RevisionID: ref.RevisionID, ExecutionID: id, RunnerID: ids[0], Environment: "test"}
	if err := tx.QueryRow(ctx, `SELECT t.id,a.id FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id
        WHERE t.execution_id=$1 AND t.runner_id=$2`, id, ids[0]).Scan(&key.TargetID, &key.AttemptID); err != nil {
		t.Fatal(err)
	}
	claim := Event{SourceID: uuid.New(), Status: Claimed, At: tick, LeaseUntil: tick.Add(LeaseTerm)}
	if _, err := Ingest(ctx, tx, key, claim, tick); err != nil {
		t.Fatal(err)
	}
	if _, err := Ingest(ctx, tx, key, evidence(Running, tick.Add(time.Second)), tick.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	return key, ref, ids
}

func leaseOf(t *testing.T, tx pgx.Tx, key Address) time.Time {
	t.Helper()
	var until time.Time
	if err := tx.QueryRow(t.Context(), `SELECT lease_until FROM cronhub.execution_attempts WHERE id=$1`, key.AttemptID).Scan(&until); err != nil {
		t.Fatal(err)
	}
	return until.UTC()
}

// renewUntilTheCeiling renews every LeaseTerm/3 from just after the start until the refusal and checks that no
// grant passes ceiling, the last grant is exactly the ceiling and the refusal is ErrLeaseLimit. It returns the count.
func renewUntilTheCeiling(t *testing.T, tx pgx.Tx, key Address, ceiling time.Time) int {
	t.Helper()
	ctx := t.Context()
	now := tick.Add(time.Second)
	number := 0
	for {
		now = now.Add(LeaseTerm / 3)
		number++
		until, err := Renew(ctx, tx, key, uuid.New(), number, now)
		if err != nil {
			if !errors.Is(err, ErrLeaseLimit) || now.Before(ceiling.Add(-LeaseTerm)) {
				t.Fatalf("renewal %d at %s: %v", number, now.Sub(tick), err)
			}
			break
		}
		if want := now.Add(LeaseTerm); until.After(ceiling) || (want.Before(ceiling) && !until.Equal(want)) {
			t.Fatalf("renewal %d lease %s, want %s capped at %s", number, until, want, ceiling)
		}
		if now.After(ceiling) {
			t.Fatal("renewal accepted after the ceiling")
		}
	}
	if got := leaseOf(t, tx, key); !got.Equal(ceiling) {
		t.Fatalf("lease %s, want exactly the ceiling %s", got, ceiling)
	}
	return number
}

// A task survives many renewals on a fake clock, the lease never passes the ceiling (claim + the revision's
// max_run_seconds + CeilingGrace; 3600 s for a revision that predates 00019) and the next renewal is refused.
func TestRenewalKeepsALongTaskAliveUntilTheMaximum(t *testing.T) {
	tx := transaction(t, connect(t))
	key, _, _ := runningAttempt(t, tx)
	if n := renewUntilTheCeiling(t, tx, key, tick.Add(time.Hour+CeilingGrace)); n < 80 {
		t.Fatalf("only %d renewals; the task did not outlive many base leases", n)
	}
}

// managed-scripts.md 2.1: the ceiling follows the revision. A 3 h revision renews through hour 2 and ends at
// claim + 3 h + grace; a value above the platform cap is clamped to MaxAttemptCeiling (defence in depth, the schema
// CHECK already refuses it). The ceiling counts from the claim, not from the start.
func TestRenewalCeilingFollowsTheRevision(t *testing.T) {
	ctx := t.Context()
	for name, c := range map[string]struct {
		seconds int
		ceiling time.Duration
	}{
		"3h":       {10800, 3*time.Hour + CeilingGrace},
		"1 minute": {60, time.Minute + CeilingGrace},
		"6h":       {21600, MaxAttemptCeiling + CeilingGrace},
	} {
		t.Run(name, func(t *testing.T) {
			tx := transaction(t, connect(t))
			key, _, _ := runningAttempt(t, tx)
			execSQL(t, tx, `UPDATE cronhub.job_revisions SET max_run_seconds=$2 WHERE id=$1`, key.RevisionID, c.seconds)
			ceiling, err := Ceiling(ctx, tx, key.AttemptID)
			if err != nil || !ceiling.Equal(tick.Add(c.ceiling)) {
				t.Fatalf("ceiling %s %v, want claim + %s", ceiling, err, c.ceiling)
			}
			renewUntilTheCeiling(t, tx, key, tick.Add(c.ceiling))
		})
	}
	tx := transaction(t, connect(t))
	if _, err := Ceiling(ctx, tx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unclaimed attempt: %v", err)
	}
}

func TestRenewalIsIdempotentAndFenced(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	key, _, _ := runningAttempt(t, tx)
	first := uuid.New()
	now := tick.Add(40 * time.Second)
	until, err := Renew(ctx, tx, key, first, 1, now)
	if err != nil || !until.Equal(now.Add(LeaseTerm)) {
		t.Fatal(until, err)
	}
	// A repeat, even much later, is answered from the ledger and writes nothing.
	if again, err := Renew(ctx, tx, key, first, 1, now.Add(10*time.Second)); err != nil || !again.Equal(until) {
		t.Fatal("repeat changed the answer", again, err)
	}
	// Same source with another number, another source on a used number, a skipped number and number zero are all refused.
	for name, c := range map[string]struct {
		source uuid.UUID
		number int
		want   error
	}{
		"same event, other number": {first, 2, ErrRenewalOrder},
		"used number":              {uuid.New(), 1, ErrRenewalOrder},
		"skipped number":           {uuid.New(), 3, ErrRenewalOrder},
		"zero":                     {uuid.New(), 0, ErrInvalid},
	} {
		if _, err := Renew(ctx, tx, key, c.source, c.number, now.Add(20*time.Second)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	// A renewal that arrives before it is needed never shortens the lease.
	early, err := Renew(ctx, tx, key, uuid.New(), 2, now.Add(time.Second))
	if err != nil || early.Before(until) {
		t.Fatal("early renewal shortened the lease", early, err)
	}
	// Other identities cannot renew: wrong runner, wrong scope.
	other := key
	other.RunnerID = uuid.New()
	if _, err := Renew(ctx, tx, other, uuid.New(), 3, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign runner: %v", err)
	}
	other = key
	other.ScopeID = uuid.New()
	if _, err := Renew(ctx, tx, other, uuid.New(), 3, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign scope: %v", err)
	}
}

// Renewal after the lease ran out is refused, before and after the attempt became unknown, and a refused renewal
// leaves the attempt as the observer recorded it.
func TestRenewalAfterExpiryCannotReviveAnAttempt(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	key, _, _ := runningAttempt(t, tx)
	until, err := Renew(ctx, tx, key, uuid.New(), 1, tick.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	// Expired but not yet observed: still refused by the clock.
	if _, err := Renew(ctx, tx, key, uuid.New(), 2, until); !errors.Is(err, ErrLeaseExpired) {
		t.Fatalf("at the expiry instant: %v", err)
	}
	// The observer records unknown (only possible at or after the lease end).
	if _, err := Ingest(ctx, tx, key, evidence(Unknown, until), until); err != nil {
		t.Fatal(err)
	}
	if _, err := Renew(ctx, tx, key, uuid.New(), 2, until.Add(time.Second)); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("after unknown: %v", err)
	}
	var status Status
	var renewals int
	if err := tx.QueryRow(ctx, `SELECT status,lease_renewals FROM cronhub.execution_attempts WHERE id=$1`, key.AttemptID).Scan(&status, &renewals); err != nil || status != Unknown || renewals != 1 {
		t.Fatal(status, renewals, err)
	}
	// A late result still resolves it (history is kept), but renewal never does.
	if _, err := Ingest(ctx, tx, key, evidence(Succeeded, until.Add(time.Minute)), until.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := Renew(ctx, tx, key, uuid.New(), 2, until.Add(time.Minute)); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("after the late result: %v", err)
	}
}

func TestRenewalRequiresARunningAttempt(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	ref, ids := fixture(t, tx, governance.Central)
	id, _, err := RecordOnlineTick(ctx, tx, Request{Revision: ref, ScheduledFor: tick}, tick)
	if err != nil {
		t.Fatal(err)
	}
	key := Address{ScopeID: ref.ScopeID, RevisionID: ref.RevisionID, ExecutionID: id, RunnerID: ids[0], Environment: "test"}
	if err := tx.QueryRow(ctx, `SELECT t.id,a.id FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id
        WHERE t.execution_id=$1 AND t.runner_id=$2`, id, ids[0]).Scan(&key.TargetID, &key.AttemptID); err != nil {
		t.Fatal(err)
	}
	if _, err := Renew(ctx, tx, key, uuid.New(), 1, tick); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("queued: %v", err)
	}
	if _, err := Ingest(ctx, tx, key, Event{SourceID: uuid.New(), Status: Claimed, At: tick, LeaseUntil: tick.Add(LeaseTerm)}, tick); err != nil {
		t.Fatal(err)
	}
	if _, err := Renew(ctx, tx, key, uuid.New(), 1, tick.Add(time.Second)); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("claimed but not started: %v", err)
	}
	if _, err := Ingest(ctx, tx, key, evidence(Running, tick.Add(time.Second)), tick.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := Ingest(ctx, tx, key, evidence(CancelRequested, tick.Add(2*time.Second)), tick.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := Renew(ctx, tx, key, uuid.New(), 1, tick.Add(3*time.Second)); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("cancel requested: %v", err)
	}
}

// Two runners (two attempts of the same job on different runners) have independent fences and leases:
// one runner's renewals never extend, and one runner's number never fences, the other.
func TestRenewalFencesAreIndependentPerAttempt(t *testing.T) {
	ctx := t.Context()
	tx := transaction(t, connect(t))
	ref, ids := fixture(t, tx, governance.Central)
	id, _, err := RecordOnlineTick(ctx, tx, Request{Revision: ref, ScheduledFor: tick}, tick)
	if err != nil {
		t.Fatal(err)
	}
	var keys [2]Address
	for i := range keys {
		keys[i] = Address{ScopeID: ref.ScopeID, RevisionID: ref.RevisionID, ExecutionID: id, RunnerID: ids[i], Environment: "test"}
		if err := tx.QueryRow(ctx, `SELECT t.id,a.id FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id
            WHERE t.execution_id=$1 AND t.runner_id=$2`, id, ids[i]).Scan(&keys[i].TargetID, &keys[i].AttemptID); err != nil {
			t.Fatal(err)
		}
		if _, err := Ingest(ctx, tx, keys[i], Event{SourceID: uuid.New(), Status: Claimed, At: tick, LeaseUntil: tick.Add(LeaseTerm)}, tick); err != nil {
			t.Fatal(err)
		}
		if _, err := Ingest(ctx, tx, keys[i], evidence(Running, tick.Add(time.Second)), tick.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	at := tick.Add(30 * time.Second)
	if _, err := Renew(ctx, tx, keys[0], uuid.New(), 1, at); err != nil {
		t.Fatal(err)
	}
	if got := leaseOf(t, tx, keys[1]); !got.Equal(tick.Add(LeaseTerm)) {
		t.Fatalf("the other runner's lease moved to %s", got)
	}
	// The second runner is still at renewal 0, so it cannot present runner one's number, and its own number 1 works.
	if _, err := Renew(ctx, tx, keys[1], uuid.New(), 2, at); !errors.Is(err, ErrRenewalOrder) {
		t.Fatalf("stale fence: %v", err)
	}
	if _, err := Renew(ctx, tx, keys[1], uuid.New(), 1, at); err != nil {
		t.Fatal(err)
	}
	// The first runner lets its lease run out: the second keeps going, the first is lost.
	late := tick.Add(30*time.Second + LeaseTerm)
	if _, err := Renew(ctx, tx, keys[0], uuid.New(), 2, late); !errors.Is(err, ErrLeaseExpired) {
		t.Fatalf("expired runner: %v", err)
	}
	if _, err := Renew(ctx, tx, keys[1], uuid.New(), 2, late.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
}

// Concurrent renewers of one attempt (a duplicated or stale process) are serialized on the attempt row: with the
// same fence number exactly one wins, with the same event both get the one answer.
func TestRenewalRaceOnOneAttempt(t *testing.T) {
	ctx := t.Context()
	c1, c2 := connect(t), connect(t)
	tx := transaction(t, c1)
	key, ref, _ := runningAttempt(t, tx)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeFixture(t, c1, ref) })
	now := tick.Add(30 * time.Second)
	race := func(sources [2]uuid.UUID) (res [2]error, until [2]time.Time) {
		done := make(chan int, 2)
		for i, conn := range []*pgx.Conn{c1, c2} {
			go func() {
				res[i] = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
					var err error
					until[i], err = Renew(ctx, tx, key, sources[i], 1, now)
					return err
				})
				done <- i
			}()
		}
		<-done
		<-done
		return res, until
	}
	res, _ := race([2]uuid.UUID{uuid.New(), uuid.New()})
	wins := 0
	for _, err := range res {
		switch {
		case err == nil:
			wins++
		case !errors.Is(err, ErrRenewalOrder):
			t.Fatalf("loser: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d renewers won the same fence number: %v", wins, res)
	}
	var renewals, rows int
	if err := c1.QueryRow(ctx, `SELECT a.lease_renewals,(SELECT count(*) FROM cronhub.attempt_lease_renewals WHERE attempt_id=a.id)
        FROM cronhub.execution_attempts a WHERE a.id=$1`, key.AttemptID).Scan(&renewals, &rows); err != nil || renewals != 1 || rows != 1 {
		t.Fatal(renewals, rows, err)
	}
	same := uuid.New()
	// Replaying the recorded number with the same event is safe from both connections at once; number 2 is new for it.
	if _, err := c1.Exec(ctx, `UPDATE cronhub.execution_attempts SET lease_renewals=0 WHERE id=$1`, key.AttemptID); err != nil {
		t.Fatal(err)
	}
	if _, err := c1.Exec(ctx, `DELETE FROM cronhub.attempt_lease_renewals WHERE attempt_id=$1`, key.AttemptID); err != nil {
		t.Fatal(err)
	}
	res, until := race([2]uuid.UUID{same, same})
	if res[0] != nil || res[1] != nil || !until[0].Equal(until[1]) {
		t.Fatalf("same event raced: %v %v", res, until)
	}
}
