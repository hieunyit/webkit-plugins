package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// --- test doubles ---

// permAuthz answers cronhub:read per (user, scope) from the actor in the context, like the host's Authz.
type permAuthz struct {
	mu    sync.Mutex
	grant map[uuid.UUID]map[uuid.UUID]bool // user -> scope -> allowed
}

func (a *permAuthz) allow(user, scope uuid.UUID, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.grant == nil {
		a.grant = map[uuid.UUID]map[uuid.UUID]bool{}
	}
	if a.grant[user] == nil {
		a.grant[user] = map[uuid.UUID]bool{}
	}
	a.grant[user][scope] = ok
}

func (a *permAuthz) Check(ctx context.Context, perm string, scope *module.ScopeRef) error {
	actor, ok := module.ActorFrom(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	if !ok || scope == nil || perm != cronhubReadPermission || !a.grant[actor.ID][scope.ID] {
		return &module.PermissionError{Permission: perm}
	}
	return nil
}

func (a *permAuthz) ScopeFilter(ctx context.Context, perm, _ string) (module.ScopeSet, error) {
	actor, _ := module.ActorFrom(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	var out module.ScopeSet
	for id, ok := range a.grant[actor.ID] {
		if ok && perm == cronhubReadPermission {
			out.IDs = append(out.IDs, id)
		}
	}
	return out, nil
}

type sentNotification struct {
	n  module.Notification
	tx bool
}

// recNotifier records what core_api.notify_send would queue and models its two refusals: 22023 for a recipient that is
// not an active user, and 54000 once more than limit sends happened in the current window (newMinute starts the next
// one). A refused send queues nothing.
type recNotifier struct {
	mu       sync.Mutex
	sent     []sentNotification
	fail     error
	inactive map[uuid.UUID]bool
	limit    int // 0: unlimited
	window   int
	refused  int // 54000 answers so far
	attempts map[uuid.UUID]int
}

func (r *recNotifier) newMinute() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.window = 0
}

func (r *recNotifier) Send(ctx context.Context, tx pgx.Tx, n module.Notification) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail != nil {
		return r.fail
	}
	if r.attempts == nil {
		r.attempts = map[uuid.UUID]int{}
	}
	r.attempts[n.UserID]++
	// Like the real function the refusal is raised by the database inside the caller's transaction, which aborts it
	// until the savepoint is rolled back: a caller without a savepoint fails on its next statement.
	raise := func(code string) error {
		if tx == nil {
			return &pgconn.PgError{Code: code}
		}
		_, err := tx.Exec(ctx, fmt.Sprintf("DO $$ BEGIN RAISE EXCEPTION 'core_api.notify_send refused' USING ERRCODE = '%s'; END $$", code))
		return err
	}
	if r.inactive[n.UserID] {
		return raise("22023")
	}
	if r.limit > 0 && r.window >= r.limit {
		r.refused++
		return raise("54000")
	}
	r.window++
	r.sent = append(r.sent, sentNotification{n: n, tx: tx != nil})
	return nil
}

func (r *recNotifier) to(user uuid.UUID) []module.Notification {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []module.Notification
	for _, s := range r.sent {
		if s.n.UserID == user {
			out = append(out, s.n)
		}
	}
	return out
}

type testMemberships struct{ members map[uuid.UUID][]uuid.UUID }

func (m testMemberships) MembersPage(_ context.Context, group uuid.UUID, _ module.PageRequest) (module.Page[module.GroupMembership], error) {
	var page module.Page[module.GroupMembership]
	for _, u := range m.members[group] {
		page.Items = append(page.Items, module.GroupMembership{GroupID: group, UserID: u})
	}
	return page, nil
}
func (testMemberships) UserGroupsPage(context.Context, uuid.UUID, module.PageRequest) (module.Page[module.GroupMembership], error) {
	return module.Page[module.GroupMembership]{}, nil
}
func (testMemberships) HasMember(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}

type testUsers struct{ module.DirectoryUsers }
type testGroups struct{ module.DirectoryGroups }

// --- fixture ---

type incidentFixture struct {
	t        *testing.T
	pool     *pgxpool.Pool
	p        *Plugin
	now      time.Time
	notifier *recNotifier
	authz    *permAuthz
	members  map[uuid.UUID][]uuid.UUID
	audit    *testControlAudit
}

var incidentEpoch = time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)

func newIncidentFixture(t *testing.T) *incidentFixture {
	t.Helper()
	dsn := testdb.Reset(t)
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &incidentFixture{t: t, pool: pool, now: incidentEpoch, notifier: &recNotifier{}, authz: &permAuthz{},
		members: map[uuid.UUID][]uuid.UUID{}, audit: &testControlAudit{}}
	caps := module.NewCapabilitySet(func(name string) bool { return name == "notify" || name == module.CapGroupMembers })
	f.p = &Plugin{}
	if err := f.p.Init(t.Context(), module.Deps{
		DB: pool, Tx: testControlTx{pool}, Authz: f.authz, Audit: f.audit, Notify: f.notifier, Capabilities: caps,
		Directory: module.Directory{Users: testUsers{}, Groups: testGroups{}, Memberships: testMemberships{members: f.members}},
		Clock:     module.ClockFunc(func() time.Time { return f.now }),
		Pages:     pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef")),
		Human: module.HumanFunc(func(ctx context.Context, _ pgx.Tx, i module.HumanIntent) (module.HumanRef, error) {
			a, _ := module.ActorFrom(ctx)
			return module.HumanRef{UserID: a.ID, SessionID: a.SessionID}, nil
		}),
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *incidentFixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.t.Context(), q, args...); err != nil {
		f.t.Fatalf("%v\n%s", err, q)
	}
}

func (f *incidentFixture) at(d time.Duration) time.Time { return f.now.Add(d) }

// advance moves the fake clock and runs one derivation pass.
func (f *incidentFixture) tick(d time.Duration) incidentStats {
	f.t.Helper()
	f.now = f.now.Add(d)
	var stats incidentStats
	err := f.p.deps.Tx.WithTx(f.t.Context(), func(tx pgx.Tx) (err error) {
		stats, err = reconcileIncidents(f.t.Context(), tx, f.now, nil)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return stats
}

type fxRunner struct {
	id   uuid.UUID
	name string
}

func (f *incidentFixture) runner(scope uuid.UUID, name string, seen *time.Time) fxRunner {
	f.t.Helper()
	ensureGroup(f.t, f.pool, scope)
	id := uuid.New()
	f.exec(`INSERT INTO cronhub.runners(id,scope_id,name,env,last_seen_at) VALUES($1,$2,$3,'test',$4)`, id, scope, name, seen)
	f.exec(`INSERT INTO cronhub.runner_bindings(runner_id,generation) VALUES($1,1)`, id)
	return fxRunner{id, name}
}

type fxJob struct{ id, rev uuid.UUID }

func (f *incidentFixture) job(scope uuid.UUID, slug string, r fxRunner) fxJob {
	f.t.Helper()
	ensureGroup(f.t, f.pool, scope)
	job, rev := uuid.New(), uuid.New()
	author, reviewer, at := uuid.New(), uuid.New(), f.at(-48*time.Hour)
	f.exec(`INSERT INTO cronhub.jobs(id,scope_id,env,slug,created_by,created_at,create_reason) VALUES($1,$2,'test',$3,$4,$5,'seed')`, job, scope, slug, author, at)
	f.exec(`INSERT INTO cronhub.job_revisions(id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,mode,target_mode,target_ids,created_by,created_at,create_reason)
 VALUES($1,$2,1,'demo','1','std','1','manual','pinned',$3,$4,$5,'seed')`, rev, job, []uuid.UUID{r.id}, author, at)
	f.exec(`INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,$4,'seed')`, job, rev, author, at)
	f.exec(`INSERT INTO cronhub.job_approvals VALUES($1,$2,$3,'approve',$4,$5,'seed')`, job, rev, author, reviewer, at)
	f.exec(`INSERT INTO cronhub.job_publications VALUES($1,$2,'approve',$3,$4,'seed')`, job, rev, reviewer, at)
	f.exec(`UPDATE cronhub.jobs SET active_revision_id=$1 WHERE id=$2`, rev, job)
	return fxJob{job, rev}
}

// attempt records one execution of j on r that ended with status at the given time (unknown stays unfinished).
func (f *incidentFixture) attempt(scope uuid.UUID, j fxJob, r fxRunner, status string, finished time.Time) uuid.UUID {
	f.t.Helper()
	return f.attemptMirrored(scope, j, r, status, finished, true)
}

// attemptMirrored is attempt, optionally without feeding the incident state: what a replica of the previous build does.
func (f *incidentFixture) attemptMirrored(scope uuid.UUID, j fxJob, r fxRunner, status string, finished time.Time, mirror bool) uuid.UUID {
	f.t.Helper()
	execution, target, attempt := uuid.New(), uuid.New(), uuid.New()
	f.exec(`INSERT INTO cronhub.job_executions(id,scope_id,env,job_id,revision_id,trigger_kind,actor_id,idempotency_key,created_at) VALUES($1,$2,'test',$3,$4,'manual',$5,$6,$7)`,
		execution, scope, j.id, j.rev, uuid.New(), uuid.New(), finished.Add(-time.Minute))
	f.exec(`INSERT INTO cronhub.execution_targets VALUES($1,$2,$3,$4,$5,$6,'test',$7)`, target, execution, j.id, r.id, r.name, scope, j.rev)
	if status == "unknown" {
		f.exec(`INSERT INTO cronhub.execution_attempts(id,target_id,runner_id,attempt_no,status,lease_until) VALUES($1,$2,$3,1,'unknown',$4)`, attempt, target, r.id, finished.Add(time.Hour))
	} else {
		f.exec(`INSERT INTO cronhub.execution_attempts(id,target_id,runner_id,attempt_no,status,finished_at) VALUES($1,$2,$3,1,$4,$5)`, attempt, target, r.id, status, finished)
		if mirror {
			f.mirror(attempt)
		}
	}
	return attempt
}

// mirror does what the result path does in the transaction that finishes an attempt: it feeds the incident state.
func (f *incidentFixture) mirror(attempt uuid.UUID) {
	f.t.Helper()
	if err := f.p.deps.Tx.WithTx(f.t.Context(), func(tx pgx.Tx) error { return ledger.MirrorFinished(f.t.Context(), tx, attempt) }); err != nil {
		f.t.Fatal(err)
	}
}

type incidentRow struct {
	ID                            uuid.UUID
	Kind, Severity, Status, Label string
	Occurrences, Version          int64
	Resolution                    *string
	FirstSeen, LastSeen           time.Time
	Notified                      *time.Time
}

func (f *incidentFixture) incidents(scope uuid.UUID, where string, args ...any) []incidentRow {
	f.t.Helper()
	rows, err := f.pool.Query(f.t.Context(), `SELECT id,kind,severity,status,subject_label,occurrences,version,resolution,first_seen_at,last_seen_at,notified_at
 FROM cronhub.incidents WHERE scope_id=$1 `+where+` ORDER BY first_seen_at,subject_label,id`, append([]any{scope}, args...)...)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []incidentRow
	for rows.Next() {
		var r incidentRow
		if err := rows.Scan(&r.ID, &r.Kind, &r.Severity, &r.Status, &r.Label, &r.Occurrences, &r.Version, &r.Resolution, &r.FirstSeen, &r.LastSeen, &r.Notified); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// pendingRound is the number of incidents of the running notification round of (scope, kind); 0 when none runs.
func (f *incidentFixture) pendingRound(scope uuid.UUID, kind string) int {
	f.t.Helper()
	var n int
	err := f.pool.QueryRow(f.t.Context(), `SELECT coalesce((SELECT pending_count FROM cronhub.incident_notify_state WHERE scope_id=$1 AND kind=$2),0)`, scope, kind).Scan(&n)
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *incidentFixture) only(scope uuid.UUID, kind, status string) incidentRow {
	f.t.Helper()
	rows := f.incidents(scope, `AND kind=$2 AND status=$3`, kind, status)
	if len(rows) != 1 {
		f.t.Fatalf("%s/%s incidents = %d, want 1: %+v", kind, status, len(rows), rows)
	}
	return rows[0]
}

// --- derivation ---

func TestIncidentFailureLifecycleWithFakeClock(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	r := f.runner(scope, "runner-1", ptr(f.at(0)))
	j := f.job(scope, "nightly", r)

	if s := f.tick(0); s.Opened+s.Refreshed+s.Resolved+s.Repaired != 0 {
		t.Fatalf("empty database changed %+v", s)
	}
	f.attempt(scope, j, r, "failed", f.at(-10*time.Minute))
	if s := f.tick(time.Minute); s.Opened != 1 {
		t.Fatalf("first pass = %+v, want one incident opened", s)
	}
	in := f.only(scope, "attempt_failed", "open")
	if in.Severity != "critical" || in.Label != "nightly" || in.Occurrences != 1 || in.Version != 1 || !in.FirstSeen.Equal(incidentEpoch.Add(-10*time.Minute)) {
		t.Fatalf("incident = %+v", in)
	}

	// The same condition on later passes is deduplicated and rewrites nothing: no new row, no last_seen move, no version.
	if s := f.tick(time.Minute); s.Opened != 0 || s.Refreshed != 0 {
		t.Fatalf("repeat pass = %+v", s)
	}
	again := f.only(scope, "attempt_failed", "open")
	if again.ID != in.ID || again.Version != 1 || again.Occurrences != 1 || !again.LastSeen.Equal(in.LastSeen) {
		t.Fatalf("after repeat: %+v (was %+v)", again, in)
	}

	// A new failing attempt is counted once, however many passes see it, and it is what moves last_seen_at.
	f.attempt(scope, j, r, "timed_out", f.at(-30*time.Second))
	f.tick(time.Minute)
	f.tick(time.Minute)
	if got := f.only(scope, "attempt_failed", "open"); got.ID != in.ID || got.Occurrences != 2 || !got.LastSeen.After(in.LastSeen) {
		t.Fatalf("occurrences = %d, want 2 (%+v)", got.Occurrences, got)
	}

	// A later success clears it by itself, and the version moves with the lifecycle.
	f.attempt(scope, j, r, "succeeded", f.at(0))
	if s := f.tick(time.Minute); s.Resolved != 1 {
		t.Fatalf("pass after success = %+v", s)
	}
	done := f.only(scope, "attempt_failed", "resolved")
	if done.ID != in.ID || done.Resolution == nil || *done.Resolution != "auto" || done.Version != 2 {
		t.Fatalf("resolved incident = %+v", done)
	}
	if f.tick(time.Minute); len(f.incidents(scope, `AND kind='attempt_failed' AND status<>'resolved'`)) != 0 {
		t.Fatal("a resolved incident came back with no new failure")
	}

	// A new failure opens a new incident; the old one keeps its own history.
	f.attempt(scope, j, r, "failed", f.at(-10*time.Second))
	f.tick(time.Minute)
	all := f.incidents(scope, `AND kind='attempt_failed'`)
	if len(all) != 2 || all[1].Status != "open" || all[1].ID == in.ID || all[1].Occurrences != 1 {
		t.Fatalf("after reopening: %+v", all)
	}

	// With no further event the failure ages out of the 24 hour window by itself.
	if s := f.tick(25 * time.Hour); s.Resolved != 1 {
		t.Fatalf("aged-out pass = %+v", s)
	}
}

func TestIncidentKindsAreDerivedAndClear(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	online := f.runner(scope, "online", ptr(f.at(0)))
	silent := f.runner(scope, "silent", ptr(f.at(-10*time.Minute)))
	never := f.runner(scope, "never-seen", nil)
	revoked := f.runner(scope, "revoked", ptr(f.at(0)))
	j := f.job(scope, "targets-revoked", revoked)
	f.exec(`UPDATE cronhub.runner_bindings SET revoked_at=$2 WHERE runner_id=$1`, revoked.id, f.at(-time.Hour))
	jm := f.job(scope, "misses", online)
	f.attempt(scope, jm, online, "missed", f.at(-2*time.Minute))
	ju := f.job(scope, "unsure", online)
	f.attempt(scope, ju, online, "unknown", f.at(-2*time.Minute))
	// Local ownership: an expired window and a pause nobody confirmed.
	jl := f.job(scope, "local-expired", online)
	f.exec(`INSERT INTO cronhub.schedule_assignments(job_id,revision_id,runner_id,effective_from,valid_until) VALUES($1,$2,$3,$4,$5)`, jl.id, jl.rev, online.id, f.at(-3*time.Hour), f.at(-time.Hour))
	jp := f.job(scope, "pause-pending", online)
	f.exec(`INSERT INTO cronhub.schedule_assignments(job_id,revision_id,runner_id,effective_from,valid_until) VALUES($1,$2,$3,$4,$5)`, jp.id, jp.rev, online.id, f.at(-3*time.Hour), f.at(2*time.Hour))
	f.exec(`UPDATE cronhub.jobs SET pause_requested_by=$2,pause_requested_at=$3,pause_reason='test' WHERE id=$1`, jp.id, uuid.New(), f.at(-10*time.Minute))
	_ = j
	_ = never

	f.tick(0)
	want := map[string]string{
		"runner_offline": "silent", "runner_reenroll_required": "revoked", "tick_missed": "misses",
		"attempt_unknown": "unsure", "local_offline_expired": "local-expired / online", "pause_unacknowledged": "pause-pending / online",
	}
	rows := f.incidents(scope, `AND status='open'`)
	got := map[string]string{}
	for _, r := range rows {
		got[r.Kind] = r.Label
	}
	if len(rows) != len(want) {
		t.Fatalf("incidents = %+v, want %d kinds", rows, len(want))
	}
	for kind, label := range want {
		if got[kind] != label {
			t.Errorf("%s subject = %q, want %q", kind, got[kind], label)
		}
	}
	if sev := f.only(scope, "attempt_unknown", "open").Severity; sev != "critical" {
		t.Errorf("unknown severity = %s", sev)
	}
	if sev := f.only(scope, "runner_offline", "open").Severity; sev != "warning" {
		t.Errorf("offline severity = %s", sev)
	}

	// Every condition clears on its own.
	f.exec(`UPDATE cronhub.runners SET last_seen_at=$2 WHERE id=$1`, silent.id, f.at(time.Minute))
	f.exec(`UPDATE cronhub.runner_bindings SET revoked_at=NULL WHERE runner_id=$1`, revoked.id)
	f.exec(`UPDATE cronhub.execution_attempts SET status='cancelled',lease_until=NULL,finished_at=$1 WHERE status='unknown'`, f.at(time.Minute))
	f.attempt(scope, jm, online, "succeeded", f.at(time.Minute)) // a later success ends the episode (a finished attempt never changes)
	f.exec(`UPDATE cronhub.schedule_assignments SET valid_until=$2 WHERE job_id=$1`, jl.id, f.at(5*time.Hour))
	f.exec(`UPDATE cronhub.schedule_assignments SET pause_acked_at=$2 WHERE job_id=$1`, jp.id, f.at(time.Minute))
	f.tick(2 * time.Minute)
	if open := f.incidents(scope, `AND status<>'resolved'`); len(open) != 0 {
		t.Fatalf("conditions cleared but incidents remain: %+v", open)
	}
}

func TestManualResolveHoldsUntilANewFailure(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	r := f.runner(scope, "runner-1", ptr(f.at(1000*time.Hour)))
	j := f.job(scope, "nightly", r)
	f.attempt(scope, j, r, "failed", f.at(-time.Minute))
	f.tick(time.Minute)
	in := f.only(scope, "attempt_failed", "open")
	f.exec(`UPDATE cronhub.incidents SET status='resolved',resolved_at=$2,resolution='manual',resolved_by=$3,version=version+1 WHERE id=$1`, in.ID, f.at(0), uuid.New())

	f.tick(time.Minute)
	f.tick(time.Minute)
	if rows := f.incidents(scope, `AND status<>'resolved'`); len(rows) != 0 {
		t.Fatalf("a manually resolved failure reopened without a new event: %+v", rows)
	}
	f.attempt(scope, j, r, "failed", f.at(30*time.Second))
	f.tick(time.Minute)
	if got := f.only(scope, "attempt_failed", "open"); got.ID == in.ID {
		t.Fatal("expected a new incident")
	}

	// A persistent state condition reopens once the hold has passed.
	silent := f.runner(scope, "silent", ptr(f.at(-time.Hour)))
	f.tick(time.Minute)
	off := f.only(scope, "runner_offline", "open")
	f.exec(`UPDATE cronhub.incidents SET status='resolved',resolved_at=$2,resolution='manual',resolved_by=$3,version=version+1 WHERE id=$1`, off.ID, f.at(0), uuid.New())
	f.tick(time.Minute)
	if len(f.incidents(scope, `AND kind='runner_offline' AND status<>'resolved'`)) != 0 {
		t.Fatal("offline runner reopened inside the hold")
	}
	f.tick(manualResolveHold)
	if got := f.only(scope, "runner_offline", "open"); got.ID == off.ID || got.Label != silent.name {
		t.Fatalf("after the hold: %+v", got)
	}
}

// attempt_failed and tick_missed are derived independently: failed -> missed -> failed never flaps one into the other.
func TestIncidentFailedAndMissedDoNotFlap(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	r := f.runner(scope, "runner-1", ptr(f.at(1000*time.Hour)))
	j := f.job(scope, "nightly", r)
	f.attempt(scope, j, r, "failed", f.at(-30*time.Minute))
	f.tick(0)
	f.attempt(scope, j, r, "missed", f.at(-20*time.Minute))
	f.tick(time.Minute)
	f.attempt(scope, j, r, "failed", f.at(-10*time.Minute))
	f.tick(time.Minute)
	f.tick(time.Minute)
	failed, missed := f.only(scope, "attempt_failed", "open"), f.only(scope, "tick_missed", "open")
	if failed.Occurrences != 2 || missed.Occurrences != 1 || failed.Version != 1 || missed.Version != 1 {
		t.Fatalf("failed=%+v missed=%+v", failed, missed)
	}
	if all := f.incidents(scope, ""); len(all) != 2 {
		t.Fatalf("records flapped: %+v", all)
	}
	// A success clears both episodes of that (job, runner).
	f.attempt(scope, j, r, "succeeded", f.at(2*time.Minute))
	if s := f.tick(3 * time.Minute); s.Resolved != 2 {
		t.Fatalf("pass after success = %+v", s)
	}
}

// After a manual resolution the old events are not counted again, and only a newer event reopens the incident.
func TestIncidentReopenAfterManualResolveCountsOnlyNewEvents(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	r := f.runner(scope, "runner-1", ptr(f.at(1000*time.Hour)))
	j := f.job(scope, "nightly", r)
	for _, ago := range []time.Duration{-30 * time.Minute, -20 * time.Minute, -10 * time.Minute} {
		f.attempt(scope, j, r, "failed", f.at(ago))
	}
	f.tick(0)
	in := f.only(scope, "attempt_failed", "open")
	if in.Occurrences != 3 {
		t.Fatalf("occurrences = %d, want 3", in.Occurrences)
	}
	f.exec(`UPDATE cronhub.incidents SET status='resolved',resolved_at=$2,resolution='manual',resolved_by=$3,version=version+1 WHERE id=$1`, in.ID, f.at(0), uuid.New())
	f.tick(manualResolveHold + time.Minute) // the hold is over; the same three failures are still in the window
	f.tick(time.Minute)
	if rows := f.incidents(scope, `AND status<>'resolved'`); len(rows) != 0 {
		t.Fatalf("re-announced without a new event: %+v", rows)
	}
	f.attempt(scope, j, r, "failed", f.at(-30*time.Second))
	f.tick(time.Minute)
	if got := f.only(scope, "attempt_failed", "open"); got.ID == in.ID || got.Occurrences != 1 {
		t.Fatalf("new incident = %+v, want a new record counting only the new failure", got)
	}
}

func TestIncidentUnknownAttemptsAreCounted(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	r1 := f.runner(scope, "runner-1", ptr(f.at(1000*time.Hour)))
	r2 := f.runner(scope, "runner-2", ptr(f.at(1000*time.Hour)))
	j := f.job(scope, "nightly", r1)
	f.attempt(scope, j, r1, "unknown", f.at(0))
	f.tick(0)
	if got := f.only(scope, "attempt_unknown", "open"); got.Occurrences != 1 {
		t.Fatalf("occurrences = %d", got.Occurrences)
	}
	f.attempt(scope, j, r2, "unknown", f.at(0))
	if s := f.tick(time.Minute); s.Refreshed != 1 {
		t.Fatalf("stats = %+v", s)
	}
	if got := f.only(scope, "attempt_unknown", "open"); got.Occurrences != 2 {
		t.Fatalf("occurrences = %d, want 2", got.Occurrences)
	}
	if s := f.tick(time.Minute); s.Refreshed != 0 {
		t.Fatalf("an unchanged unknown rewrote the row: %+v", s)
	}
}

// --- reads, scopes and revoked users ---

func (f *incidentFixture) get(user uuid.UUID, handler http.HandlerFunc, path string, q url.Values, pathID string) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest(http.MethodGet, path+"?"+q.Encode(), nil).WithContext(module.WithActor(f.t.Context(), module.Actor{SubjectType: "user", ID: user}))
	if pathID != "" {
		r.SetPathValue("id", pathID)
	}
	w := httptest.NewRecorder()
	handler(w, r)
	return w
}

func TestIncidentReadsAreScopedAndRevocable(t *testing.T) {
	f := newIncidentFixture(t)
	scopeA, scopeB := uuid.New(), uuid.New()
	userA, userB, revoked := uuid.New(), uuid.New(), uuid.New()
	f.authz.allow(userA, scopeA, true)
	f.authz.allow(userB, scopeB, true)
	f.authz.allow(revoked, scopeA, true)
	for _, s := range []struct {
		scope uuid.UUID
		slug  string
	}{{scopeA, "alpha"}, {scopeB, "beta"}} {
		r := f.runner(s.scope, "runner-"+s.slug, ptr(f.at(0)))
		j := f.job(s.scope, s.slug, r)
		f.attempt(s.scope, j, r, "failed", f.at(-time.Minute))
		f.runner(s.scope, "silent-"+s.slug, ptr(f.at(-time.Hour)))
	}
	f.tick(time.Minute)
	incA := f.incidents(scopeA, "")
	incB := f.incidents(scopeB, "")
	if len(incA) != 2 || len(incB) != 2 {
		t.Fatalf("incidents A=%d B=%d, want 2 each", len(incA), len(incB))
	}

	list := func(user, scope uuid.UUID, kv ...string) *httptest.ResponseRecorder {
		q := url.Values{"scope_id": {scope.String()}}
		for i := 0; i+1 < len(kv); i += 2 {
			q.Set(kv[i], kv[i+1])
		}
		return f.get(user, f.p.listHandler(listSpecFor("incidents")), "/", q, "")
	}
	ids := func(w *httptest.ResponseRecorder) []string {
		t.Helper()
		if w.Code != http.StatusOK {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		var page pageResponse
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range page.Items {
			if it["scope_id"] != it["scope_id"].(string) || it["scope_id"] == "" {
				t.Fatalf("bad item %v", it)
			}
			out = append(out, it["id"].(string))
		}
		return out
	}
	gotA := ids(list(userA, scopeA))
	for _, in := range incB {
		if slices.Contains(gotA, in.ID.String()) {
			t.Fatalf("scope A list leaked incident %s of scope B", in.ID)
		}
	}
	if len(gotA) != 2 {
		t.Fatalf("scope A list = %v", gotA)
	}
	// userA cannot read scope B at all, whatever the filters say.
	if w := list(userA, scopeB); w.Code != http.StatusForbidden {
		t.Fatalf("cross-scope list = %d, want 403", w.Code)
	}
	// Filters narrow inside the scope and never widen it.
	if got := ids(list(userA, scopeA, "kind", "runner_offline")); len(got) != 1 {
		t.Fatalf("kind filter = %v", got)
	}
	if got := ids(list(userA, scopeA, "severity", "critical", "status", "open,acknowledged")); len(got) != 1 {
		t.Fatalf("severity filter = %v", got)
	}
	if w := list(userA, scopeA, "kind", "nonsense"); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad kind = %d, want 422", w.Code)
	}
	// Keyset pagination walks every row once.
	var walked []string
	token := ""
	for i := 0; i < 5; i++ {
		kv := []string{"page_size", "1"}
		if token != "" {
			kv = append(kv, "page_token", token)
		}
		w := list(userA, scopeA, kv...)
		walked = append(walked, ids(w)...)
		var page pageResponse
		_ = json.Unmarshal(w.Body.Bytes(), &page)
		if token = page.NextPageToken; token == "" {
			break
		}
	}
	if len(walked) != 2 || walked[0] == walked[1] {
		t.Fatalf("paged walk = %v", walked)
	}

	// Detail: own scope with ETag "v<n>" and a 304 round trip; another scope's id is a 404, not a 403.
	detail := f.p.detailHandler("incident", incidentDetailSQL, true)
	w := f.get(userA, detail, "/", url.Values{"scope_id": {scopeA.String()}}, incA[0].ID.String())
	if w.Code != http.StatusOK || w.Header().Get("ETag") != `"v1"` {
		t.Fatalf("detail = %d etag %q: %s", w.Code, w.Header().Get("ETag"), w.Body.String())
	}
	if w := f.get(userA, detail, "/", url.Values{"scope_id": {scopeA.String()}}, incB[0].ID.String()); w.Code != http.StatusNotFound {
		t.Fatalf("foreign incident id = %d, want 404", w.Code)
	}
	if w := f.get(userA, detail, "/", url.Values{"scope_id": {scopeB.String()}}, incB[0].ID.String()); w.Code != http.StatusForbidden {
		t.Fatalf("foreign scope detail = %d, want 403", w.Code)
	}

	// The detail never answers 304: last_seen_at and occurrences advance without moving the version.
	if w := f.get(userA, detail, "/", url.Values{"scope_id": {scopeA.String()}}, incA[0].ID.String()); w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("detail cache-control = %q", w.Header().Get("Cache-Control"))
	}
	{
		q := url.Values{"scope_id": {scopeA.String()}}
		req := httptest.NewRequest(http.MethodGet, "/?"+q.Encode(), nil)
		req.Header.Set("If-None-Match", `"v1"`)
		req.SetPathValue("id", incA[0].ID.String())
		req = req.WithContext(module.WithActor(req.Context(), module.Actor{SubjectType: "user", ID: userA}))
		w := httptest.NewRecorder()
		detail(w, req)
		if w.Code != http.StatusOK || w.Header().Get("ETag") != `"v1"` {
			t.Fatalf("conditional detail = %d etag %q, want 200 \"v1\"", w.Code, w.Header().Get("ETag"))
		}
	}

	// Overview counts only its own scope.
	ov := f.get(userA, f.p.overview, "/", url.Values{"scope_id": {scopeA.String()}}, "")
	var overview struct {
		Incidents struct{ OpenCritical, OpenWarning int64 } `json:"-"`
		Raw       json.RawMessage                           `json:"-"`
	}
	_ = overview
	var o map[string]any
	if err := json.Unmarshal(ov.Body.Bytes(), &o); err != nil || ov.Code != 200 {
		t.Fatalf("overview %d %v %s", ov.Code, err, ov.Body.String())
	}
	inc := o["incidents"].(map[string]any)
	if inc["open_critical"].(float64) != 1 || inc["open_warning"].(float64) != 1 || len(o["latest_incidents"].([]any)) != 2 {
		t.Fatalf("overview incidents = %v", o)
	}
	rn := o["runners"].(map[string]any)
	if rn["online"].(float64) != 1 || rn["offline"].(float64) != 1 {
		t.Fatalf("overview runners = %v", rn)
	}
	if len(o["recent_failures"].([]any)) != 1 {
		t.Fatalf("overview failures = %v", o["recent_failures"])
	}

	// A user whose permission was revoked sees nothing: list, detail, overview and the MCP tools all refuse.
	f.authz.allow(revoked, scopeA, false)
	if w := list(revoked, scopeA); w.Code != http.StatusForbidden || bytes.Contains(w.Body.Bytes(), []byte(incA[0].ID.String())) {
		t.Fatalf("revoked list = %d %s", w.Code, w.Body.String())
	}
	if w := f.get(revoked, detail, "/", url.Values{"scope_id": {scopeA.String()}}, incA[0].ID.String()); w.Code != http.StatusForbidden {
		t.Fatalf("revoked detail = %d", w.Code)
	}
	if w := f.get(revoked, f.p.overview, "/", url.Values{"scope_id": {scopeA.String()}}, ""); w.Code != http.StatusForbidden {
		t.Fatalf("revoked overview = %d", w.Code)
	}
}

// A page boundary does not move while the incident job refreshes incidents: page 2 is still complete after a tick.
func TestIncidentListPagesStayStableAcrossPasses(t *testing.T) {
	f := newIncidentFixture(t)
	scope, user := uuid.New(), uuid.New()
	f.authz.allow(user, scope, true)
	r := f.runner(scope, "runner-1", ptr(f.at(1000*time.Hour)))
	var jobs []fxJob
	for i := 0; i < 5; i++ {
		j := f.job(scope, fmt.Sprintf("job-%d", i), r)
		jobs = append(jobs, j)
		f.attempt(scope, j, r, "failed", f.at(-time.Duration(60-i)*time.Minute))
	}
	f.tick(0)
	list := func(token string) (ids []string, next string) {
		q := url.Values{"scope_id": {scope.String()}, "page_size": {"2"}}
		if token != "" {
			q.Set("page_token", token)
		}
		w := f.get(user, f.p.listHandler(listSpecFor("incidents")), "/", q, "")
		var page pageResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatalf("list = %d %s", w.Code, w.Body.String())
		}
		for _, it := range page.Items {
			ids = append(ids, it["id"].(string))
		}
		return ids, page.NextPageToken
	}
	page1, token := list("")
	if len(page1) != 2 || token == "" {
		t.Fatalf("page 1 = %v token %q", page1, token)
	}
	// The minute job runs between the two requests and a failure arrives for an incident of each page.
	f.attempt(scope, jobs[0], r, "failed", f.at(-time.Minute))
	f.attempt(scope, jobs[4], r, "failed", f.at(-time.Minute))
	f.tick(time.Minute)
	f.tick(time.Minute)
	seen := append([]string(nil), page1...)
	for token != "" {
		var ids []string
		ids, token = list(token)
		seen = append(seen, ids...)
	}
	uniq := map[string]bool{}
	for _, id := range seen {
		uniq[id] = true
	}
	if len(seen) != 5 || len(uniq) != 5 {
		t.Fatalf("walk across a pass = %d rows, %d distinct: %v", len(seen), len(uniq), seen)
	}
}

func TestIncidentMCPToolsAreScopedAndReadOnly(t *testing.T) {
	f := newIncidentFixture(t)
	scopeA, scopeB := uuid.New(), uuid.New()
	user, revoked := uuid.New(), uuid.New()
	f.authz.allow(user, scopeA, true)
	f.authz.allow(revoked, scopeA, true)
	for _, scope := range []uuid.UUID{scopeA, scopeB} {
		f.runner(scope, "silent-"+scope.String()[:4], ptr(f.at(-time.Hour)))
	}
	f.tick(0)
	incB := f.incidents(scopeB, "")[0]
	var list, get module.MCPTool
	for _, tool := range f.p.MCPTools() {
		if !tool.ReadOnly || tool.Permission != cronhubReadPermission {
			t.Fatalf("tool %s must be read-only with cronhub:read", tool.Name)
		}
		switch tool.Name {
		case "list_incidents":
			list = tool
		case "get_incident":
			get = tool
		}
	}
	ctx := module.WithActor(t.Context(), module.Actor{SubjectType: "user", ID: user})
	args := func(kv ...string) json.RawMessage {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		b, _ := json.Marshal(m)
		return b
	}
	out, err := list.Call(ctx, args("scope_id", scopeA.String()))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(out)
	if !bytes.Contains(data, []byte("silent-")) || bytes.Contains(data, []byte(incB.ID.String())) || bytes.Contains(data, []byte(scopeB.String())) {
		t.Fatalf("list_incidents = %s", data)
	}
	if _, err := list.Call(ctx, args("scope_id", scopeB.String())); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("cross-scope list err = %v", err)
	}
	if _, err := get.Call(ctx, args("scope_id", scopeB.String(), "incident_id", incB.ID.String())); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("cross-scope get err = %v", err)
	}
	// An id of another scope asked through an authorized scope is "not found", not a hint that it exists.
	if _, err := get.Call(ctx, args("scope_id", scopeA.String(), "incident_id", incB.ID.String())); err == nil || errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("foreign incident through own scope err = %v, want not found", err)
	}
	own := f.incidents(scopeA, "")[0]
	if out, err := get.Call(ctx, args("scope_id", scopeA.String(), "incident_id", own.ID.String())); err != nil {
		t.Fatal(err)
	} else if data, _ := json.Marshal(out); !bytes.Contains(data, []byte(`"runner_offline"`)) {
		t.Fatalf("get_incident = %s", data)
	}
	for _, raw := range []string{`{}`, `{"scope_id":"` + scopeA.String() + `","status":"nope"}`, `{"scope_id":"` + scopeA.String() + `","limit":51}`,
		`{"scope_id":"` + scopeA.String() + `","scope_id":"` + scopeA.String() + `"}`, `{"scope_id":"` + scopeA.String() + `","x":1}`, `{"scope_id":"` + scopeA.String() + `"} {}`} {
		if err := list.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("list_incidents accepted %s", raw)
		}
	}
	if err := get.Validate(args("scope_id", scopeA.String())); err == nil {
		t.Error("get_incident accepted a call without incident_id")
	}
	// Revoked: nothing, even for the same scope id.
	f.authz.allow(revoked, scopeA, false)
	rctx := module.WithActor(t.Context(), module.Actor{SubjectType: "user", ID: revoked})
	if _, err := list.Call(rctx, args("scope_id", scopeA.String())); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("revoked list err = %v", err)
	}
	if _, err := get.Call(rctx, args("scope_id", scopeA.String(), "incident_id", own.ID.String())); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("revoked get err = %v", err)
	}
}

// --- notifications ---

func TestIncidentNotificationsRespectPermissionAtSendTime(t *testing.T) {
	f := newIncidentFixture(t)
	scopeA, scopeB := uuid.New(), uuid.New()
	reader, revoked, outsider, otherScopeUser := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f.members[scopeA] = []uuid.UUID{reader, revoked, outsider}
	f.members[scopeB] = []uuid.UUID{otherScopeUser}
	f.authz.allow(reader, scopeA, true)
	f.authz.allow(revoked, scopeA, true)
	f.authz.allow(otherScopeUser, scopeB, true)
	// outsider is a member of the group but holds no cronhub role.
	f.runner(scopeA, "silent-a", ptr(f.at(-time.Hour)))
	f.runner(scopeB, "silent-b", ptr(f.at(-time.Hour)))
	f.tick(0)

	// The role of one member is revoked after the incident opened and before the message is sent.
	f.authz.allow(revoked, scopeA, false)
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	if got := f.notifier.to(reader); len(got) != 1 || got[0].Type != incidentNotificationType {
		t.Fatalf("reader notifications = %+v", got)
	}
	for name, u := range map[string]uuid.UUID{"revoked": revoked, "outsider": outsider} {
		if got := f.notifier.to(u); len(got) != 0 {
			t.Errorf("%s was notified: %+v", name, got)
		}
	}
	if got := f.notifier.to(otherScopeUser); len(got) != 1 || got[0].Data["scope_id"] != scopeB.String() {
		t.Fatalf("scope B member notifications = %+v", got)
	}
	if got := f.notifier.to(reader)[0]; got.Data["scope_id"] != scopeA.String() || got.Data["count"] != 1 {
		t.Fatalf("scope A notification names the wrong data: %+v", got)
	}
	for _, s := range f.notifier.sent {
		if !s.tx {
			t.Fatal("a notification was sent outside the transaction that marks it sent")
		}
	}
	// Nothing is announced twice.
	before := len(f.notifier.sent)
	if err := f.p.announceIncidents(t.Context(), f.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(f.notifier.sent) != before {
		t.Fatalf("incidents were announced twice: %d -> %d", before, len(f.notifier.sent))
	}
}

func TestIncidentNotificationStormIsOneMessagePerScopeAndKind(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	ensureGroup(t, f.pool, scope)
	u1, u2 := uuid.New(), uuid.New()
	f.members[scope] = []uuid.UUID{u1, u2}
	f.authz.allow(u1, scope, true)
	f.authz.allow(u2, scope, true)
	storm := func(prefix string, n int) {
		f.exec(`INSERT INTO cronhub.runners(id,scope_id,name,env,last_seen_at) SELECT gen_random_uuid(),$1,$2||g,'test',$3 FROM generate_series(1,$4) g`, scope, prefix, f.at(-time.Hour), n)
		f.exec(`INSERT INTO cronhub.runner_bindings(runner_id,generation) SELECT r.id,1 FROM cronhub.runners r WHERE r.name LIKE $1||'%'`, prefix)
	}
	storm("a-", 1000)
	if s := f.tick(0); s.Opened != 1000 {
		t.Fatalf("storm opened %d incidents, want 1000", s.Opened)
	}
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	if len(f.notifier.sent) != 2 {
		t.Fatalf("1000 runners offline sent %d notifications, want one per recipient (2)", len(f.notifier.sent))
	}
	n := f.notifier.to(u1)[0]
	if n.Data["count"] != 1000 || n.Data["kind"] != "runner_offline" {
		t.Fatalf("storm notification = %+v", n)
	}
	// 200 more go offline inside the interval: nothing is sent yet, the incidents wait for the next message.
	f.now = f.now.Add(2 * time.Minute)
	storm("b-", 200)
	f.tick(0)
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	if len(f.notifier.sent) != 2 {
		t.Fatalf("notification inside the rate limit: %d sent", len(f.notifier.sent))
	}
	f.now = f.now.Add(incidentNotifyInterval)
	f.tick(0)
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	if len(f.notifier.sent) != 4 {
		t.Fatalf("after the interval %d notifications, want 4", len(f.notifier.sent))
	}
	if n := f.notifier.to(u2)[1]; n.Data["count"] != 200 {
		t.Fatalf("second message counts %v, want the 200 new incidents only", n.Data["count"])
	}
}

func TestIncidentNotificationSkipsClosedIncidentsAndFailureRollsBack(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	u := uuid.New()
	f.members[scope] = []uuid.UUID{u}
	f.authz.allow(u, scope, true)
	r := f.runner(scope, "silent", ptr(f.at(-time.Hour)))
	f.tick(0)
	// Acknowledged before its turn: no message.
	f.exec(`UPDATE cronhub.incidents SET status='acknowledged',acknowledged_at=$1,acknowledged_by=$2,version=version+1`, f.now, uuid.New())
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil || len(f.notifier.sent) != 0 {
		t.Fatalf("acknowledged incident announced: err=%v sent=%d", err, len(f.notifier.sent))
	}
	f.exec(`UPDATE cronhub.runners SET last_seen_at=$2 WHERE id=$1`, r.id, f.at(time.Minute))
	f.tick(2 * time.Minute)

	// A failing sender rolls the delivery back: the round stays pending, nothing is recorded as sent, and the next pass
	// delivers it once.
	f.exec(`UPDATE cronhub.runners SET last_seen_at=$2 WHERE id=$1`, r.id, f.at(-time.Hour))
	f.tick(manualResolveHold + time.Minute)
	f.notifier.fail = errors.New("outbox down")
	if err := f.p.announceIncidents(t.Context(), f.now); err == nil {
		t.Fatal("a failed send was reported as success")
	}
	if len(f.notifier.sent) != 0 || f.pendingRound(scope, "runner_offline") != 1 {
		t.Fatalf("failed send: sent=%d pending=%d", len(f.notifier.sent), f.pendingRound(scope, "runner_offline"))
	}
	f.notifier.fail = nil
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil || len(f.notifier.sent) != 1 || f.pendingRound(scope, "runner_offline") != 0 {
		t.Fatalf("retry: err=%v sent=%d", err, len(f.notifier.sent))
	}
}

// readers adds n workspace members who may read the scope and returns them.
func (f *incidentFixture) readers(scope uuid.UUID, n int) []uuid.UUID {
	users := make([]uuid.UUID, n)
	for i := range users {
		users[i] = uuid.New()
		f.authz.allow(users[i], scope, true)
	}
	f.members[scope] = append(f.members[scope], users...)
	return users
}

func (f *incidentFixture) onceEach(users []uuid.UUID) {
	f.t.Helper()
	for _, u := range users {
		if got := len(f.notifier.to(u)); got != 1 {
			f.t.Fatalf("user %s got %d notifications, want exactly 1", u, got)
		}
	}
}

func TestIncidentNotificationSkipsInactiveRecipients(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	users := f.readers(scope, 3)
	f.notifier.inactive = map[uuid.UUID]bool{users[1]: true} // deactivated after joining the group
	f.runner(scope, "silent", ptr(f.at(-time.Hour)))
	f.tick(0)
	// core_api.notify_send raises 22023 for the inactive member; that must not abort the others or the group.
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
		t.Fatalf("an inactive member failed the announcement: %v", err)
	}
	if len(f.notifier.to(users[0])) != 1 || len(f.notifier.to(users[2])) != 1 || len(f.notifier.to(users[1])) != 0 {
		t.Fatalf("sent = %+v", f.notifier.sent)
	}
	if rows := f.incidents(scope, `AND notified_at IS NULL`); len(rows) != 0 || f.pendingRound(scope, "runner_offline") != 0 {
		t.Fatalf("group not closed: unannounced=%+v pending=%d", rows, f.pendingRound(scope, "runner_offline"))
	}
	// Nothing repeats on the next passes (no resend, no retry of the inactive member).
	f.now = f.now.Add(2 * incidentNotifyInterval)
	f.notifier.newMinute()
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil || len(f.notifier.sent) != 2 || f.notifier.attempts[users[1]] != 1 {
		t.Fatalf("second pass: err=%v sent=%d attempts=%d", err, len(f.notifier.sent), f.notifier.attempts[users[1]])
	}
}

func TestIncidentNotificationRoundSplitsOverPassesWithoutDuplicates(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	users := f.readers(scope, 130) // more than the core's default 120 sends per minute
	f.notifier.limit = 120
	f.notifier.inactive = map[uuid.UUID]bool{users[7]: true, users[100]: true}
	f.runner(scope, "silent", ptr(f.at(-time.Hour)))
	f.tick(0)
	passes := 0
	for f.pendingRound(scope, "runner_offline") > 0 || passes == 0 {
		if passes++; passes > 6 {
			t.Fatal("the round never finished")
		}
		f.notifier.newMinute()
		if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
			t.Fatalf("pass %d: %v", passes, err)
		}
		if f.notifier.window > incidentSendsPerPass {
			t.Fatalf("pass %d sent %d, more than %d", passes, f.notifier.window, incidentSendsPerPass)
		}
	}
	if f.notifier.refused != 0 {
		t.Fatalf("the core refused %d sends: the pass cap must stay below the limit", f.notifier.refused)
	}
	var rest []uuid.UUID
	for i, u := range users {
		if i != 7 && i != 100 {
			rest = append(rest, u)
		}
	}
	f.onceEach(rest)
	if got := len(f.notifier.sent); got != 128 {
		t.Fatalf("sent %d, want 128 (130 readers, 2 inactive)", got)
	}
	// The same incidents are never announced again, and the next round respects the interval.
	f.notifier.newMinute()
	if err := f.p.announceIncidents(t.Context(), f.now.Add(time.Hour)); err != nil || len(f.notifier.sent) != 128 {
		t.Fatalf("after the round: err=%v sent=%d", err, len(f.notifier.sent))
	}
}

func TestIncidentNotificationStopsCleanlyOnTheCoreRateLimit(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	users := f.readers(scope, 70)
	f.notifier.limit = 25 // a host that allows far fewer than the pass cap
	f.runner(scope, "silent", ptr(f.at(-time.Hour)))
	f.tick(0)
	for pass := 1; f.pendingRound(scope, "runner_offline") > 0 || pass == 1; pass++ {
		if pass > 6 {
			t.Fatal("the round never finished")
		}
		f.notifier.newMinute()
		if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
			t.Fatalf("pass %d: the rate limit was reported as an error: %v", pass, err)
		}
		if pass == 1 && (f.notifier.refused != 1 || len(f.notifier.sent) != 25) {
			t.Fatalf("first pass: refused=%d sent=%d, want a clean stop after 25", f.notifier.refused, len(f.notifier.sent))
		}
	}
	f.onceEach(users)
	if rows := f.incidents(scope, `AND notified_at IS NULL`); len(rows) != 0 {
		t.Fatalf("incident left unannounced: %+v", rows)
	}
}

// Groups that are still cooling down must not use up the 200 groups one pass looks at.
func TestIncidentCoolingGroupsDoNotStarveOthers(t *testing.T) {
	f := newIncidentFixture(t)
	for i := 0; i < 210; i++ {
		scope := uuid.New()
		f.exec(`INSERT INTO cronhub.incident_notify_state(scope_id,kind,last_sent_at) VALUES($1,'runner_offline',$2)`, scope, f.now)
		f.exec(`INSERT INTO cronhub.incidents(id,scope_id,kind,severity,subject_type,subject_key,subject_label,status,first_seen_at,last_seen_at)
 VALUES(gen_random_uuid(),$1,'runner_offline','warning','runner',$2,'x','open',$3,$3)`, scope, uuid.NewString(), f.at(-time.Hour))
	}
	scope := uuid.New()
	u := f.readers(scope, 1)[0]
	f.runner(scope, "late", ptr(f.at(-time.Hour)))
	f.tick(0)
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	if len(f.notifier.to(u)) != 1 {
		t.Fatalf("a group behind 210 cooling groups was not announced: %+v", f.notifier.sent)
	}
}

func TestIncidentsStayInAppWithoutNotifyApprovals(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	u := uuid.New()
	f.members[scope] = []uuid.UUID{u}
	f.authz.allow(u, scope, true)
	f.runner(scope, "silent", ptr(f.at(-time.Hour)))
	f.tick(0)
	for name, caps := range map[string]module.CapabilitySet{
		"no notify":  module.NewCapabilitySet(func(n string) bool { return n == module.CapGroupMembers }),
		"no members": module.NewCapabilitySet(func(n string) bool { return n == "notify" }),
		"nothing":    {},
	} {
		f.p.deps.Capabilities = caps
		if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	f.p.deps.Capabilities = module.NewCapabilitySet(func(n string) bool { return n == "notify" || n == module.CapGroupMembers })
	f.p.deps.Notify = nil
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	if len(f.notifier.sent) != 0 || len(f.incidents(scope, `AND status='open' AND notified_at IS NULL`)) != 1 {
		t.Fatal("incident state changed without a way to notify")
	}
}

// --- human lifecycle ---

func TestIncidentAcknowledgeAndResolveHTTP(t *testing.T) {
	f := newIncidentFixture(t)
	scope, other := uuid.New(), uuid.New()
	f.runner(scope, "silent", ptr(f.at(-time.Hour)))
	f.runner(other, "silent-other", ptr(f.at(-time.Hour)))
	f.tick(0)
	in := f.only(scope, "runner_offline", "open")
	foreign := f.incidents(other, "")[0]
	actor := module.Actor{SubjectType: "user", ID: uuid.New(), SessionID: uuid.New()}
	op := func(name string) operation {
		for _, o := range operations {
			if o.op == name {
				return o
			}
		}
		t.Fatalf("no operation %s", name)
		return operation{}
	}
	post := func(name string, scope, id uuid.UUID, ifMatch string, key uuid.UUID, reason string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"reason": reason})
		r := httptest.NewRequest(http.MethodPost, "/?scope_id="+scope.String(), bytes.NewReader(body)).WithContext(module.WithActor(t.Context(), actor))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key.String())
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		r.SetPathValue("id", id.String())
		w := httptest.NewRecorder()
		f.p.humanChange(op(name))(w, r)
		return w
	}
	ack := "acknowledge_incident"
	if w := post(ack, scope, in.ID, "", uuid.New(), "seen"); w.Code != 428 {
		t.Fatalf("no If-Match = %d, want 428", w.Code)
	}
	if w := post(ack, scope, in.ID, `"v9"`, uuid.New(), "seen"); w.Code != 412 {
		t.Fatalf("stale If-Match = %d, want 412", w.Code)
	}
	if w := post(ack, scope, foreign.ID, `"v1"`, uuid.New(), "seen"); w.Code != 404 {
		t.Fatalf("incident of another scope = %d, want 404", w.Code)
	}
	f.audit.fail = true
	if w := post(ack, scope, in.ID, `"v1"`, uuid.New(), "seen"); w.Code != 503 {
		t.Fatalf("audit failure = %d, want 503", w.Code)
	}
	f.audit.fail = false
	if got := f.only(scope, "runner_offline", "open"); got.Version != 1 {
		t.Fatal("a failed audit must roll the acknowledgement back")
	}
	key := uuid.New()
	w := post(ack, scope, in.ID, `"v1"`, key, "seen")
	if w.Code != 200 || w.Header().Get("ETag") != `"v2"` {
		t.Fatalf("acknowledge = %d etag %q %s", w.Code, w.Header().Get("ETag"), w.Body.String())
	}
	if replay := post(ack, scope, in.ID, `"v1"`, key, "seen"); replay.Code != 200 || replay.Body.String() != w.Body.String() {
		t.Fatalf("replay = %d %s", replay.Code, replay.Body.String())
	}
	if w := post(ack, scope, in.ID, `"v2"`, uuid.New(), "again"); w.Code != 409 {
		t.Fatalf("acknowledging twice = %d, want 409", w.Code)
	}
	got := f.only(scope, "runner_offline", "acknowledged")
	if got.Version != 2 {
		t.Fatalf("version = %d", got.Version)
	}
	// An acknowledged incident whose condition holds and did not change is left alone; its ETag stays valid.
	f.tick(time.Minute)
	if again := f.only(scope, "runner_offline", "acknowledged"); again.Version != 2 || !again.LastSeen.Equal(got.LastSeen) {
		t.Fatalf("refresh changed the lifecycle version: %+v", again)
	}
	if w := post("resolve_incident", scope, in.ID, `"v2"`, uuid.New(), "fixed by hand"); w.Code != 200 || w.Header().Get("ETag") != `"v3"` {
		t.Fatalf("resolve = %d %s", w.Code, w.Body.String())
	}
	if w := post("resolve_incident", scope, in.ID, `"v3"`, uuid.New(), "again"); w.Code != 409 {
		t.Fatalf("resolving twice = %d, want 409", w.Code)
	}
	done := f.only(scope, "runner_offline", "resolved")
	if done.Resolution == nil || *done.Resolution != "manual" {
		t.Fatalf("resolution = %v", done.Resolution)
	}
	var actions []string
	for _, e := range f.audit.entries {
		actions = append(actions, e.Action)
		if e.Scope == nil || e.Scope.ID != scope || e.Reason == "" {
			t.Errorf("audit entry without scope or reason: %+v", e)
		}
	}
	if !slices.Equal(actions, []string{"cronhub.acknowledge_incident", "cronhub.resolve_incident"}) {
		t.Fatalf("audit actions = %v", actions)
	}
	if untouched := f.incidents(other, ""); len(untouched) != 1 || untouched[0].Status != "open" || untouched[0].Version != 1 {
		t.Fatalf("incident of the other scope was touched: %+v", untouched)
	}
}

// --- optional Inventory ---

type trapServices struct{ looked []string }

func (s *trapServices) Lookup(name string) (any, error) {
	s.looked = append(s.looked, name)
	return nil, module.ErrServiceNotFound
}

// Plan lines 110 and 135: CronHub never depends on Inventory, so switching the module on or off changes nothing. Off
// is a host without the services; on is a host that publishes them, and CronHub must not look at either.
func TestIncidentsDoNotDependOnInventory(t *testing.T) {
	manifest, err := module.ParseManifest((&Plugin{}).Manifest())
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Requires) != 0 || len(manifest.RequiresServices) != 0 || len(manifest.Capabilities.PluginRead) != 0 {
		t.Fatalf("manifest depends on another module: requires=%v services=%v plugin_read=%v", manifest.Requires, manifest.RequiresServices, manifest.Capabilities.PluginRead)
	}
	run := func(services module.Services) string {
		f := newIncidentFixture(t)
		f.p.deps.Services = services
		scope, user := uuid.New(), uuid.New()
		f.authz.allow(user, scope, true)
		f.members[scope] = []uuid.UUID{user}
		r := f.runner(scope, "silent", ptr(f.at(-time.Hour)))
		j := f.job(scope, "nightly", r)
		f.attempt(scope, j, r, "failed", f.at(-time.Minute))
		f.tick(0)
		if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
			t.Fatal(err)
		}
		w := f.get(user, f.p.listHandler(listSpecFor("incidents")), "/", url.Values{"scope_id": {scope.String()}}, "")
		o := f.get(user, f.p.overview, "/", url.Values{"scope_id": {scope.String()}}, "")
		if w.Code != 200 || o.Code != 200 {
			t.Fatalf("list %d overview %d without Inventory", w.Code, o.Code)
		}
		var page pageResponse
		_ = json.Unmarshal(w.Body.Bytes(), &page)
		var kinds []string
		for _, it := range page.Items {
			kinds = append(kinds, fmt.Sprint(it["kind"], "/", it["status"]))
		}
		slices.Sort(kinds)
		return fmt.Sprint(kinds, len(f.notifier.sent))
	}
	off := &trapServices{}
	on := &trapServices{}
	if a, b := run(nil), run(on); a != b || len(off.looked)+len(on.looked) != 0 {
		t.Fatalf("Inventory changes behaviour: off=%s on=%s lookups=%v", a, b, on.looked)
	}
	if got := run(off); len(off.looked) != 0 {
		t.Fatalf("CronHub looked up services %v", got)
	}
}

// The pass is a mutex held as a row lock (the plugin's database role cannot call advisory-lock functions): while another
// transaction holds it a second pass does nothing, and it works again once that one ends.
func TestIncidentPassSkipsWhileAnotherPassHoldsTheLock(t *testing.T) {
	f := newIncidentFixture(t)
	ctx := t.Context()
	holder, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var id int16
	if err = holder.QueryRow(ctx, `SELECT id FROM cronhub.incident_pass_lock FOR UPDATE`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	var s incidentStats
	err = f.p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) (err error) {
		s, err = reconcileIncidents(ctx, tx, f.now, nil)
		return err
	})
	if err != nil || s != (incidentStats{}) {
		t.Fatalf("a pass while the lock is held = %+v, %v; want nothing and no error", s, err)
	}
	if err = holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	f.tick(time.Minute)
}

// A workspace whose group was deleted derives no incident: a new condition opens nothing and an open one resolves.
func TestDeletedWorkspaceDerivesNoIncidents(t *testing.T) {
	f := newIncidentFixture(t)
	scope, other := uuid.New(), uuid.New()
	for _, s := range []uuid.UUID{scope, other} {
		f.runner(s, "silent", ptr(f.at(-10*time.Minute)))
	}
	late := f.runner(scope, "late", ptr(f.at(0)))
	j := f.job(scope, "late-job", late)
	f.tick(0)
	if n := len(f.incidents(scope, `AND status='open'`)); n != 1 {
		t.Fatalf("%d open incidents before the deletion, want 1 runner_offline", n)
	}

	if _, err := f.pool.Exec(f.t.Context(), `DELETE FROM core.groups WHERE id=$1`, scope); err != nil {
		t.Fatal(err)
	}
	// Conditions that appear after the deletion (a second runner goes silent, a tick is missed) open nothing.
	f.exec(`UPDATE cronhub.runners SET last_seen_at=$2 WHERE id=$1`, late.id, f.at(-20*time.Minute))
	f.attempt(scope, j, late, "missed", f.at(-2*time.Minute))
	f.tick(time.Minute)
	if rows := f.incidents(scope, `AND status='open'`); len(rows) != 0 {
		t.Fatalf("open incidents of a deleted workspace: %+v", rows)
	}
	if n := len(f.incidents(scope, ``)); n != 1 {
		t.Fatalf("%d incident rows, want only the one resolved by the deletion", n)
	}
	if n := len(f.incidents(other, `AND status='open'`)); n != 1 {
		t.Fatalf("another workspace has %d open incidents, want 1", n)
	}
}
