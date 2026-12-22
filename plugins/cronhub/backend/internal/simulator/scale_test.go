package simulator

import (
	"fmt"
	"testing"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
)

const scaleRevision = "scale-v1"

// Every ten runners include one offline owner, one expired owner, one
// unassigned runner and one owner that acknowledges its first run late.
func scaleFixture(count int) ([]Runner, []Revision, []Assignment) {
	runners := make([]Runner, count)
	ids := make([]string, count)
	assignments := make([]Assignment, 0, count)
	for i := range runners {
		ids[i] = fmt.Sprintf("runner-%04d", i)
		runners[i] = Runner{ID: ids[i], Online: i%10 != 0}
		assignment := grant(ids[i], scaleRevision)
		switch i % 10 {
		case 1:
			assignment.ValidUntil = epoch
		case 2:
			continue
		case 3:
			runners[i].Replies = []Reply{{Delay: 20 * time.Second}}
		}
		assignments = append(assignments, assignment)
	}
	revisions := []Revision{schedule(scaleRevision, governance.Central, ids...)}
	return runners, revisions, assignments
}

func TestCentralFanOutAtScale(t *testing.T) {
	for _, count := range []int{100, 1_000} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			runners, revisions, assignments := scaleFixture(count)
			s := setup(t, runners, revisions, assignments)
			first := central(t, s)
			for range 10 {
				if replay := central(t, s); replay != first {
					t.Fatalf("duplicate tick created execution %d, want %d", replay, first)
				}
			}
			checkScaleSnapshot(t, s, first, epoch, runners, false, 1)
			requireOK(t, s.Advance(epoch.Add(10*time.Second)))
			pending, _ := s.Snapshot(first)
			for i := 3; i < count; i += 10 {
				index, ok := findTarget(pending, runners[i].ID)
				if !ok || pending.Targets[index].State != Unknown {
					t.Fatalf("late runner %s did not become unknown", runners[i].ID)
				}
			}
			nextTime := epoch.Add(time.Minute)
			requireOK(t, s.Advance(nextTime))
			settled, _ := s.Snapshot(first)
			for _, target := range settled.Targets {
				if target.State != Offline && target.State != Succeeded {
					t.Fatalf("first tick target %s retained state %s", target.RunnerID, target.State)
				}
			}
			next := central(t, s)
			if next != first+1 || central(t, s) != next {
				t.Fatalf("next tick must create one execution after %d, got %d", first, next)
			}
			checkScaleSnapshot(t, s, next, nextTime, runners, true, 2)
			if _, ok := s.Snapshot(next + 1); ok {
				t.Fatal("unexpected additional execution")
			}
		})
	}
}

func checkScaleSnapshot(t *testing.T, s *Simulator, id int, at time.Time, runners []Runner, settled bool, starts int) {
	t.Helper()
	execution, ok := s.Snapshot(id)
	if want := len(runners) * 8 / 10; !ok || len(execution.Targets) != want || !execution.ScheduledFor.Equal(at) {
		t.Fatalf("tick at %v has %d targets, want %d at that time", at, len(execution.Targets), want)
	}
	position := 0
	for i, runner := range runners {
		wantStarts, wantState, wantAttempts := starts, Succeeded, 1
		switch i % 10 {
		case 0:
			wantStarts, wantState, wantAttempts = 0, Offline, 0
		case 1, 2:
			if got := s.Starts(runner.ID); got != 0 {
				t.Fatalf("expired or unassigned runner %s started %d times", runner.ID, got)
			}
			continue
		case 3:
			if !settled {
				wantState = Running
			}
		}
		target := execution.Targets[position]
		position++
		if target.RunnerID != runner.ID || target.RevisionID != scaleRevision || target.State != wantState || len(target.Attempts) != wantAttempts {
			t.Fatalf("runner %s target = %+v, want revision %s, state %s, and %d attempts", runner.ID, target, scaleRevision, wantState, wantAttempts)
		}
		if got := s.Starts(runner.ID); got != wantStarts {
			t.Fatalf("runner %s started %d times, want %d", runner.ID, got, wantStarts)
		}
	}
}

// This measures one fixture setup, a tick and ten replays in one process.
func BenchmarkCentralFanOutBurst(b *testing.B) {
	for _, count := range []int{100, 1_000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			runners, revisions, assignments := scaleFixture(count)
			b.ReportAllocs()
			for b.Loop() {
				s, err := New(epoch, 10*time.Second, runners, revisions, assignments)
				if err != nil {
					b.Fatal(err)
				}
				first, err := s.TickCentral()
				if err != nil || first == 0 {
					b.Fatalf("initial tick: execution %d, error %v", first, err)
				}
				for range 10 {
					if id, err := s.TickCentral(); err != nil || id != first {
						b.Fatalf("replayed tick: execution %d, error %v", id, err)
					}
				}
			}
		})
	}
}
