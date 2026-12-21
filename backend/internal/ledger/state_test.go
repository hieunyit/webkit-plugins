package ledger

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

var tick = time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC)

func evidence(status Status, at time.Time) Event {
	e := Event{SourceID: uuid.New(), Status: status, At: at}
	if status == Claimed {
		e.LeaseUntil = at.Add(time.Minute)
	}
	return e
}

func TestTransitions(t *testing.T) {
	all := []Status{Queued, Claimed, Running, CancelRequested, Unknown, Succeeded, Failed, TimedOut, Cancelled, PolicyDenied, Missed, SkippedMaintenance, SkippedOverlap, "invalid"}
	legal := map[Status][]Status{
		Queued:          {Claimed, Cancelled, PolicyDenied, Missed, SkippedMaintenance, SkippedOverlap},
		Claimed:         {Running, Cancelled, PolicyDenied, Unknown},
		Running:         {CancelRequested, Unknown, Succeeded, Failed, TimedOut, Cancelled},
		CancelRequested: {Unknown, Succeeded, Failed, TimedOut, Cancelled},
		Unknown:         {Succeeded, Failed, TimedOut, Cancelled},
	}
	for _, from := range all {
		a := Attempt{Status: from, Version: 1}
		if from == Claimed || from == Running || from == CancelRequested || from == Unknown {
			a.ClaimedAt = tick.Add(-time.Minute)
			a.LeaseUntil = tick
		}
		if from == Running || from == CancelRequested || from == Unknown {
			a.StartedAt = tick.Add(-time.Second)
		}
		for _, to := range all {
			at := tick
			if to == Running {
				at = tick.Add(-time.Microsecond)
			}
			b, err := a.Apply(evidence(to, at), tick)
			if slices.Contains(legal[from], to) {
				if err != nil || b.Status != to || b.Version != 2 {
					t.Errorf("%s -> %s: %v, %v", from, to, b, err)
				}
			} else if !errors.Is(err, ErrTransition) || b != a {
				t.Errorf("allowed %s -> %s: %v", from, to, err)
			}
		}
	}
}

func TestEvidenceChronology(t *testing.T) {
	advance := func(a Attempt, status Status, at, now time.Time) Attempt {
		t.Helper()
		got, err := a.Apply(evidence(status, at), now)
		if err != nil {
			t.Fatalf("%s -> %s: %v", a.Status, status, err)
		}
		return got
	}
	reject := func(a Attempt, status Status, at, now time.Time) {
		t.Helper()
		got, err := a.Apply(evidence(status, at), now)
		if !errors.Is(err, ErrTransition) || got != a {
			t.Fatalf("accepted %s -> %s at %v observed %v: %v", a.Status, status, at, now, err)
		}
	}
	queued := Attempt{Status: Queued}
	early, late := tick.Add(-time.Second), tick.Add(time.Hour)
	reject(queued, Claimed, tick, early)
	claimed := advance(queued, Claimed, tick, tick)
	reject(claimed, Running, early, tick)
	reject(claimed, Running, claimed.LeaseUntil, late)
	reject(claimed, Running, late, late)
	unknown := advance(claimed, Unknown, claimed.LeaseUntil, late)
	for _, result := range []Status{Succeeded, Failed, TimedOut} {
		reject(unknown, result, tick, late)
	}
	reject(unknown, PolicyDenied, early, late)
	advance(unknown, PolicyDenied, tick, late)
	running := advance(claimed, Running, tick.Add(time.Second), late)
	reject(running, CancelRequested, tick, late)
	reject(running, Succeeded, late, claimed.LeaseUntil)
	unknown = advance(running, Unknown, claimed.LeaseUntil, late)
	reject(unknown, Failed, tick, late)
	advance(unknown, TimedOut, claimed.LeaseUntil.Add(time.Second), late)
}

func TestUnknownAfterLease(t *testing.T) {
	a := Attempt{Status: Queued, Version: 1}
	for _, status := range []Status{Claimed, Running, CancelRequested} {
		var err error
		a, err = a.Apply(evidence(status, tick), tick)
		if err != nil {
			t.Fatal(err)
		}
	}
	expiry := a.LeaseUntil
	for _, at := range []time.Time{expiry.Add(-time.Microsecond), expiry.Add(time.Minute)} {
		if _, err := a.Apply(evidence(Unknown, at), expiry); !errors.Is(err, ErrTransition) {
			t.Fatal(err)
		}
	}
	a, err := a.Apply(evidence(Unknown, expiry), expiry)
	if err != nil || !a.FinishedAt.IsZero() || a.LeaseUntil.IsZero() {
		t.Fatalf("unknown: %+v %v", a, err)
	}
	for _, status := range []Status{Queued, Claimed, Running, PolicyDenied} {
		if _, err := a.Apply(evidence(status, expiry), expiry); !errors.Is(err, ErrTransition) {
			t.Fatal(err)
		}
	}
	if _, err := a.Apply(evidence(Failed, tick.Add(-time.Second)), expiry); !errors.Is(err, ErrTransition) {
		t.Fatal(err)
	}
	result := tick.Add(30 * time.Second)
	a, err = a.Apply(evidence(Succeeded, result), expiry.Add(time.Hour))
	if err != nil || !a.FinishedAt.Equal(result) || !a.LeaseUntil.IsZero() {
		t.Fatalf("late result: %+v %v", a, err)
	}
}

func TestSummary(t *testing.T) {
	for _, tc := range []struct {
		statuses []Status
		want     string
	}{
		{nil, ""}, {[]Status{"typo"}, ""},
		{[]Status{Succeeded, Succeeded}, "succeeded"},
		{[]Status{SkippedMaintenance, SkippedOverlap}, "skipped"},
		{[]Status{PolicyDenied}, "policy_denied"},
		{[]Status{Cancelled}, "cancelled"},
		{[]Status{Failed, TimedOut, Missed}, "failed"},
		{[]Status{Succeeded, Failed}, "partial"},
		{[]Status{Succeeded, Claimed}, "pending"},
		{[]Status{CancelRequested, Queued}, "running"},
		{[]Status{Queued, Running, Unknown, Succeeded, Failed}, "unknown"},
	} {
		result, err := Summarize(tc.statuses)
		slices.Reverse(tc.statuses)
		reversed, _ := Summarize(tc.statuses)
		if result != reversed || result.Status != tc.want || (tc.want == "") != (err != nil) {
			t.Fatal(tc, result, err)
		}
		if tc.want == "unknown" && (result.Unknown != 1 || result.Pending != 1 || result.Running != 1 || result.Total != 5) {
			t.Fatal(result)
		}
	}
}
