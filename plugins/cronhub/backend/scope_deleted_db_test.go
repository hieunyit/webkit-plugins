package backend

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

func scopeDeletedEventFor(id uuid.UUID) module.Event {
	data, _ := json.Marshal(map[string]string{"module": "iam", "kind": "group", "id": id.String()})
	return module.Event{ID: uuid.New(), Type: scopeDeletedEvent, Source: "iam", Data: data}
}

type jobPause struct {
	version int64
	at      *time.Time
	by      *uuid.UUID
	reason  *string
}

func (h *longRunHarness) pauseOf(job uuid.UUID) (p jobPause) {
	h.t.Helper()
	if err := h.db.QueryRow(h.t.Context(), `SELECT version,pause_requested_at,pause_requested_by,pause_reason FROM cronhub.jobs WHERE id=$1`, job).
		Scan(&p.version, &p.at, &p.by, &p.reason); err != nil {
		h.t.Fatal(err)
	}
	return p
}

// Deleting the group: the workspace disappears from Get and List, every job of it is paused once (a second delivery
// changes nothing and audits nothing), a queued run is not offered and then cancelled, and the scheduler records no
// tick. History stays.
func TestScopeDeletedPausesJobsAndHidesWorkspace(t *testing.T) {
	h := newLongRunHarness(t)
	audit := &testControlAudit{}
	h.p.deps.Audit = audit
	insertGroup(t, h.db, h.scope, "workspace")
	provider := &cronhubGroupScopeProvider{p: h.p}

	r := h.slotRunnerWith("r", 3)
	scheduled := h.overlapJob("scheduled", "central", "parallel", ptr(8), r.id)
	manual, _ := h.job("manual", ptr(3600), r.id)
	h.run(manual) // a queued attempt that has not been claimed
	h.wantStatuses(manual, r.id, "queued")
	audit.entries = nil // the setup above audited its own writes

	// Before the deletion the workspace is visible.
	if info, err := provider.Get(t.Context(), h.scope); err != nil || info.Name != "workspace" {
		t.Fatalf("Get before deletion = %+v, %v", info, err)
	}
	if list, err := provider.List(t.Context(), "workspace", 10); err != nil || len(list) != 1 {
		t.Fatalf("List before deletion = %v, %v", list, err)
	}
	// An unrelated group's deletion pauses nothing.
	if err := h.p.onScopeDeleted(t.Context(), scopeDeletedEventFor(uuid.New())); err != nil {
		t.Fatal(err)
	}
	if p := h.pauseOf(scheduled); p.at != nil || len(audit.entries) != 0 {
		t.Fatalf("another group's deletion paused a job or wrote audit: %+v, %d entries", p, len(audit.entries))
	}
	before := h.pauseOf(manual).version

	deleteGroup(t, h.db, h.scope)
	for range 2 { // at-least-once: the second delivery is a no-op
		if err := h.p.onScopeDeleted(t.Context(), scopeDeletedEventFor(h.scope)); err != nil {
			t.Fatal(err)
		}
	}

	for _, job := range []uuid.UUID{scheduled, manual} {
		p := h.pauseOf(job)
		if p.at == nil || p.by == nil || *p.by != uuid.Nil || p.reason == nil || *p.reason != scopeDeletedReason {
			t.Fatalf("job %s not paused by the system: %+v", job, p)
		}
	}
	if after := h.pauseOf(manual).version; after != before+1 {
		t.Fatalf("version %d -> %d: two deliveries must bump it once", before, after)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("%d audit entries, want 1 (the second delivery paused nothing)", len(audit.entries))
	}
	if e := audit.entries[0]; e.Action != scopeDeletedAction || e.TargetID != h.scope || e.Scope == nil || e.Scope.ID != h.scope ||
		e.Scope.Kind != cronhubScopeKind || e.Changes["paused_jobs"] != int64(2) {
		t.Fatalf("audit entry = %+v", e)
	}

	// Hidden everywhere the scope provider answers.
	if _, err := provider.Get(t.Context(), h.scope); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("Get after deletion = %v, want ErrNotFound (the runners still exist)", err)
	}
	if list, err := provider.List(t.Context(), "workspace", 10); err != nil || len(list) != 0 {
		t.Fatalf("List after deletion = %v, %v", list, err)
	}
	if list, err := provider.search(t.Context(), "", 10, []uuid.UUID{h.scope}); err != nil || len(list) != 0 {
		t.Fatalf("search by id after deletion = %v, %v", list, err)
	}

	// Nothing is dispatched: no offer of the queued run, no tick of the schedule; the queued run is cancelled.
	if m := r.offered(); m != nil {
		t.Fatal("a queued attempt of a deleted workspace was offered")
	}
	b := h.skewBoundary(scheduled)
	h.pinAt(b.Add(-time.Second))
	h.dispatchNow()
	h.dispatchNow()
	if n, _ := h.ticks(scheduled); n != 0 {
		t.Fatalf("%d ticks recorded for a paused job", n)
	}
	h.wantStatuses(manual, r.id, "cancelled")
	if m := r.offered(); m != nil {
		t.Fatal("an attempt was offered after dispatch")
	}

	// The data is kept: the jobs, the execution and the attempt rows are still there.
	var jobs, attempts int
	h.scalar(`SELECT count(*) FROM cronhub.jobs WHERE scope_id=$1`, &jobs, h.scope)
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1`, &attempts, h.scope)
	if jobs != 2 || attempts != 1 {
		t.Fatalf("kept %d jobs and %d attempts, want 2 and 1", jobs, attempts)
	}
	h.noDuplicates()
}

// A job already paused by a person keeps its own pause (who, when, why); an archived job is left alone.
func TestScopeDeletedKeepsExistingPauseAndArchive(t *testing.T) {
	h := newLongRunHarness(t)
	audit := &testControlAudit{}
	h.p.deps.Audit = audit
	r := h.bind("r")
	paused, _ := h.job("paused", ptr(3600), r.id)
	h.call("pause", paused, uuid.Nil, h.version("jobs", paused), changeRequest{Reason: "by a person"}, 200)
	archived, _ := h.job("archived", ptr(3600), r.id)
	h.exec(`UPDATE cronhub.jobs SET archived_by=$2,archived_at=now(),archive_reason='old' WHERE id=$1`, archived, h.actor.ID)
	was, wasArchived := h.pauseOf(paused), h.pauseOf(archived)
	audit.entries = nil // the setup above audited its own writes

	if err := h.p.onScopeDeleted(t.Context(), scopeDeletedEventFor(h.scope)); err != nil {
		t.Fatal(err)
	}
	if got := h.pauseOf(paused); got.version != was.version || *got.by != h.actor.ID || *got.reason != "by a person" {
		t.Fatalf("a person's pause was overwritten: %+v -> %+v", was, got)
	}
	if got := h.pauseOf(archived); got.version != wasArchived.version || got.at != nil {
		t.Fatalf("an archived job was paused: %+v", got)
	}
	if len(audit.entries) != 0 {
		t.Fatalf("%d audit entries for a deletion that paused nothing", len(audit.entries))
	}
}
