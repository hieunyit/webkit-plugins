package observations

import (
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestReconcilePositive(t *testing.T) {
	e1 := Entry{Source: SourceUser, Ref: "job-b", Calendar: "0 12 * * 1", TZ: "UTC"}
	e2 := Entry{Source: SourceSystem, Ref: "job-a", Calendar: "* * * * *", TZ: "UTC"}
	e2Upd := Entry{Source: SourceSystem, Ref: "job-a", Calendar: "30 6 15 12 0", TZ: "UTC"}
	e3 := Entry{Source: SourceUser, Ref: "job-c", Calendar: "59 23 31 12 6", TZ: "UTC"}

	prevIn := []Entry{e1, e2}
	nextIn := []Entry{e3, e2Upd}
	prevOrig := slices.Clone(prevIn)
	nextOrig := slices.Clone(nextIn)

	d1, err := Reconcile("s1", "r1", nil, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1, Entries: prevIn})
	if err != nil || !reflect.DeepEqual(d1, Diff{Added: []Entry{e2, e1}}) {
		t.Fatalf("initial got (%+v, %v)", d1, err)
	}
	d2, err := Reconcile("s1", "r1", &Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1, Entries: prevIn}, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 2, Entries: nextIn})
	if err != nil || !reflect.DeepEqual(d2, Diff{Added: []Entry{e3}, Updated: []Entry{e2Upd}, Removed: []Entry{e1}}) {
		t.Fatalf("diff got (%+v, %v)", d2, err)
	}
	d3, err := Reconcile("s1", "r1", &Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 2, Entries: nextIn}, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 2, Entries: []Entry{e2Upd, e3}})
	if err != nil || len(d3.Added)+len(d3.Updated)+len(d3.Removed) != 0 {
		t.Fatalf("reordered same version got (%+v, %v)", d3, err)
	}
	if !slices.Equal(prevIn, prevOrig) || !slices.Equal(nextIn, nextOrig) {
		t.Fatalf("inputs mutated")
	}
}

func TestReconcileNegative(t *testing.T) {
	valid := Entry{Source: SourceUser, Ref: "j1", Calendar: "0 * * * *", TZ: "UTC"}
	prev := &Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 2, Entries: []Entry{valid}}
	cases := []struct {
		name, s, r string
		prev       *Snapshot
		next       Snapshot
		want       error
	}{
		{"empty scope", "", "r1", nil, Snapshot{ScopeID: "", RunnerID: "r1"}, ErrInvalidScope},
		{"next mismatch", "s1", "r1", nil, Snapshot{ScopeID: "s2", RunnerID: "r1"}, ErrInvalidScope},
		{"prev mismatch", "s1", "r1", prev, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 3}, ErrInvalidScope},
		{"lower version", "s1", "r1", prev, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1}, ErrVersionConflict},
		{"same ver diff", "s1", "r1", prev, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 2}, ErrVersionConflict},
		{"dup ref", "s1", "r1", nil, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1, Entries: []Entry{valid, valid}}, ErrDuplicateRef},
		{"bad source", "s1", "r1", nil, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1, Entries: []Entry{{Source: "root", Ref: "j1", Calendar: "* * * * *", TZ: "UTC"}}}, ErrInvalidEntry},
		{"cmd in ref", "s1", "r1", nil, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1, Entries: []Entry{{Source: SourceUser, Ref: "j1;rm -rf /", Calendar: "* * * * *", TZ: "UTC"}}}, ErrInvalidEntry},
		{"bad cal min", "s1", "r1", nil, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1, Entries: []Entry{{Source: SourceUser, Ref: "j1", Calendar: "60 * * * *", TZ: "UTC"}}}, ErrUnsupportedSchedule},
		{"bad cal dow", "s1", "r1", nil, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1, Entries: []Entry{{Source: SourceUser, Ref: "j1", Calendar: "0 0 1 1 8", TZ: "UTC"}}}, ErrUnsupportedSchedule},
		{"bad tz local", "s1", "r1", nil, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1, Entries: []Entry{{Source: SourceUser, Ref: "j1", Calendar: "* * * * *", TZ: "Local"}}}, ErrUnsupportedSchedule},
		{"bad tz name", "s1", "r1", nil, Snapshot{ScopeID: "s1", RunnerID: "r1", Version: 1, Entries: []Entry{{Source: SourceUser, Ref: "j1", Calendar: "* * * * *", TZ: "Invalid/Zone"}}}, ErrUnsupportedSchedule},
	}
	cases[2].prev = &Snapshot{ScopeID: "sX", RunnerID: "r1", Version: 1}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Reconcile(tc.s, tc.r, tc.prev, tc.next); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

func TestUnsupportedObservationDoesNotBecomeRemoval(t *testing.T) {
	valid := Entry{Source: SourceUser, Ref: "periodic", Calendar: "*/10 8-18/2 * JAN,MAR MON-FRI", TZ: "Europe/Paris"}
	prev := &Snapshot{ScopeID: "scope", RunnerID: "runner", Version: 1, Entries: []Entry{valid}}
	next := Snapshot{ScopeID: "scope", RunnerID: "runner", Version: 2, Entries: []Entry{valid}}
	if diff, err := Reconcile("scope", "runner", prev, next); err != nil || len(diff.Removed) != 0 {
		t.Fatalf("supported schedule: diff=%+v err=%v", diff, err)
	}

	next.Entries[0].Calendar = "@reboot"
	if diff, err := Reconcile("scope", "runner", prev, next); !errors.Is(err, ErrUnsupportedSchedule) || len(diff.Removed) != 0 {
		t.Fatalf("unsupported schedule: diff=%+v err=%v", diff, err)
	}

	next.Entries = []Entry{}
	if diff, err := Reconcile("scope", "runner", prev, next); err != nil || len(diff.Removed) != 1 {
		t.Fatalf("actually removed schedule: diff=%+v err=%v", diff, err)
	}
}
