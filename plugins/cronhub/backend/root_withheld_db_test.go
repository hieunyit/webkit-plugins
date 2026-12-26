package backend

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/jackc/pgx/v5"
)

// runner_root_withheld (managed-scripts.md 4.3, owner decision F1 2026-12-25): a warning, one per runner, while an
// enabled binding does not offer root and an active root job (a root script, or a root catalog entry the runner names
// in profile.root_withheld_tasks) targets it, Central or Local.

var withheldCaps = append(append([]string{}, scriptCaps...), rootWithheldCapability)

// withheldProfile is the heartbeat of a runner that tells why it withholds root.
func withheldProfile(reason string, entries ...taskRef) *runnerProfile {
	no, yes := false, true
	return &runnerProfile{Accounts: []string{"backup"}, Root: &no, Launcher: &yes, Interpreters: []string{"bash"}, ManagedScripts: &yes,
		RootWithheld: reason, RootWithheldTasks: entries}
}

// offeredProfile is the heartbeat of a runner that offers root.
func offeredProfile() *runnerProfile {
	yes := true
	return &runnerProfile{Accounts: []string{"backup"}, Root: &yes, Launcher: &yes, Interpreters: []string{"bash"}, ManagedScripts: &yes}
}

// legacyProfile is the heartbeat of a runner before root_withheld/1: root false says only that root is not offered.
func legacyProfile(launcher bool) *runnerProfile {
	no := false
	return &runnerProfile{Accounts: []string{"backup"}, Root: &no, Launcher: &launcher, Interpreters: []string{"bash"}}
}

type withheldFixture struct {
	*scriptHarness
	script testScript
}

func newWithheldFixture(t *testing.T) *withheldFixture {
	h := newScriptHarness(t)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	return &withheldFixture{h, h.script("watch", "bash", "echo hi\n", nil)}
}

// rootJob publishes a root script job (a target must offer root while it is created) on the runners.
func (f *withheldFixture) rootJob(slug string, mode governance.Mode, runners ...*longRunner) (uuid.UUID, uuid.UUID) {
	f.t.Helper()
	ids := make([]uuid.UUID, len(runners))
	for i, r := range runners {
		ids[i] = r.id
	}
	return f.scriptJob(slug, mode, f.script.version, "root", nil, ids...)
}

// rootRunner binds a runner that offers root, with the capabilities given.
func (f *withheldFixture) rootRunner(name string, caps []string) *longRunner {
	return f.scriptRunner(name, caps, offeredProfile())
}

// pass derives the incidents twice from the same state, with the full derivation (CH12, the oracle) in a transaction
// that is rolled back and the incremental one committed, and fails when they disagree.
func (f *withheldFixture) pass() incidentStats {
	f.t.Helper()
	ctx := context.Background()
	dump := func(tx pgx.Tx) string {
		rows, err := incidentDump(ctx, tx)
		if err != nil {
			f.t.Fatal(err)
		}
		return strings.Join(rows, "\n")
	}
	var now time.Time
	if err := f.db.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		f.t.Fatal(err)
	}
	var oracle incidentStats
	var oracleDump string
	errRollback := context.Canceled
	err := f.p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		if oracle, err = reconcileIncidentsFull(ctx, tx, now); err != nil {
			return err
		}
		oracleDump = dump(tx)
		return errRollback
	})
	if err != errRollback {
		f.t.Fatalf("oracle: %v", err)
	}
	var st incidentStats
	var incrDump string
	if err := f.p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		if st, err = reconcileIncidents(ctx, tx, now, nil); err != nil {
			return err
		}
		incrDump = dump(tx)
		return nil
	}); err != nil {
		f.t.Fatal(err)
	}
	if st.Opened != oracle.Opened || st.Resolved != oracle.Resolved || st.Refreshed != oracle.Refreshed || incrDump != oracleDump {
		f.t.Fatalf("incremental %+v and full %+v differ\nincremental:\n%s\nfull:\n%s", st, oracle, incrDump, oracleDump)
	}
	return st
}

// open lists the open runner_root_withheld incidents as "runner|severity|subject type|subject is the runner|cause".
func (f *withheldFixture) open() map[string]string {
	f.t.Helper()
	rows, err := f.db.Query(context.Background(), `SELECT subject_label, severity||'|'||subject_type||'|'||(subject_key=runner_id::text)::text||'|'||coalesce(detail->>'cause','')
 FROM cronhub.incidents WHERE kind='runner_root_withheld' AND status='open' ORDER BY 1`)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, rest string
		if err := rows.Scan(&name, &rest); err != nil {
			f.t.Fatal(err)
		}
		out[name] = rest
	}
	return out
}

func (f *withheldFixture) expect(want map[string]string) {
	f.t.Helper()
	got := f.open()
	if len(got) != len(want) {
		f.t.Fatalf("open incidents %v, want %v", got, want)
	}
	for name, rest := range want {
		if got[name] != rest {
			f.t.Fatalf("open incidents %v, want %v", got, want)
		}
	}
}

func TestRunnerRootWithheldIncidentForEveryCause(t *testing.T) {
	f := newWithheldFixture(t)
	deny := f.rootRunner("deny", withheldCaps)
	dir := f.rootRunner("dir", withheldCaps)
	memory := f.rootRunner("memory", withheldCaps)
	f.rootJob("deny-job", governance.Manual, deny)
	f.rootJob("dir-job", governance.Local, dir) // a Local schedule counts like a Central one
	f.rootJob("memory-job", governance.Central, memory)
	if st := f.pass(); st.Opened != 0 {
		t.Fatalf("a runner that offers root raised %d", st.Opened)
	}
	f.beat(deny, withheldProfile("deny_root"))
	f.beat(dir, withheldProfile("root_dir_refused"))
	f.beat(memory, withheldProfile("memory_cap_unknown"))
	if st := f.pass(); st.Opened != 3 {
		t.Fatalf("opened %d, want 3 (open %v)", st.Opened, f.open())
	}
	f.expect(map[string]string{
		"deny":   "warning|runner|true|deny_root",
		"dir":    "warning|runner|true|root_dir_refused",
		"memory": "warning|runner|true|memory_cap_unknown",
	})
	if st := f.pass(); st.Opened != 0 || st.Resolved != 0 || st.Refreshed != 0 {
		t.Fatalf("a second pass over the same state changed things: %+v", st)
	}
	// The cause changes while the condition holds: the same incident is refreshed, not reopened.
	f.beat(deny, withheldProfile("memory_cap_unknown"))
	if st := f.pass(); st.Opened != 0 || st.Resolved != 0 || st.Refreshed != 1 {
		t.Fatalf("a new cause: %+v", st)
	}
	if got := f.open()["deny"]; got != "warning|runner|true|memory_cap_unknown" {
		t.Fatalf("cause after the change: %s", got)
	}
	// The condition clears when root is offered again, one runner at a time, and a later episode opens a new incident.
	f.beat(deny, offeredProfile())
	if st := f.pass(); st.Resolved != 1 || len(f.open()) != 2 {
		t.Fatalf("resolved %d, open %v", st.Resolved, f.open())
	}
	f.beat(deny, withheldProfile("deny_root"))
	if st := f.pass(); st.Opened != 1 {
		t.Fatalf("a new episode opened %d", st.Opened)
	}
	var auto int
	f.scalar(`SELECT count(*) FROM cronhub.incidents WHERE kind='runner_root_withheld' AND status='resolved' AND resolution='auto'`, &auto)
	if auto != 1 {
		t.Fatalf("auto-resolved incidents: %d", auto)
	}
}

// A root catalog job is seen through profile.root_withheld_tasks: a withheld entry is no longer in the catalog.
func TestRunnerRootWithheldIncidentForRootCatalogJobs(t *testing.T) {
	f := newWithheldFixture(t)
	other := taskRef{"other", "1", "standard", "1"}
	mk := func(name string, caps []string) *longRunner {
		r := f.bind(name, caps...)
		beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true}, {taskRef: other}}, append(append([]string{}, caps...), catalogRootCapability), offeredProfile())
		return r
	}
	named := mk("names-it", withheldCaps)
	elsewhere := mk("names-another", withheldCaps)
	legacy := mk("legacy", scriptCaps)
	f.job("check", nil, named.id, elsewhere.id, legacy.id)
	if st := f.pass(); st.Opened != 0 {
		t.Fatalf("offered: %d", st.Opened)
	}
	// Root is withheld: the root entry leaves the catalog and is named in the profile; the entry the other runner names
	// is not the job's, so that runner has nothing to withhold.
	beatCatalog(t, named, tasksOf(other), append(append([]string{}, withheldCaps...), catalogRootCapability), withheldProfile("deny_root", systemCheck))
	beatCatalog(t, elsewhere, tasksOf(other), append(append([]string{}, withheldCaps...), catalogRootCapability), withheldProfile("deny_root", taskRef{"unrelated", "1", "standard", "1"}))
	// A runner before root_withheld/1 loses the entry without saying why: the rule cannot see a catalog entry.
	beatCatalog(t, legacy, tasksOf(other), append(append([]string{}, scriptCaps...), catalogRootCapability), legacyProfile(true))
	if st := f.pass(); st.Opened != 1 {
		t.Fatalf("opened %d (open %v)", st.Opened, f.open())
	}
	f.expect(map[string]string{"names-it": "warning|runner|true|deny_root"})
}

// What does not raise the incident.
func TestRunnerRootWithheldIncidentNeedsARootJobAndAnEnabledRunner(t *testing.T) {
	f := newWithheldFixture(t)
	s := f.script
	none := f.rootRunner("no-root-job", withheldCaps) // only a non-root script and a catalog job
	archived := f.rootRunner("archived-job", withheldCaps)
	disabled := f.rootRunner("disabled", withheldCaps)
	revoked := f.rootRunner("revoked", withheldCaps)
	offered := f.rootRunner("offered", withheldCaps)
	f.scriptJob("plain", governance.Manual, s.version, "backup", nil, none.id)
	f.job("catalog-job", nil, none.id)
	archivedJob, _ := f.rootJob("archived", governance.Manual, archived)
	f.rootJob("on-disabled", governance.Manual, disabled)
	f.rootJob("on-revoked", governance.Manual, revoked)
	f.rootJob("on-offered", governance.Manual, offered)
	f.beat(none, withheldProfile("deny_root"))
	f.beat(archived, withheldProfile("deny_root"))
	f.beat(disabled, withheldProfile("deny_root"))
	f.beat(revoked, withheldProfile("deny_root"))
	f.exec(`UPDATE cronhub.jobs SET archived_by=$2,archived_at=now(),archive_reason='gone' WHERE id=$1`, archivedJob, uuid.New())
	f.exec(`UPDATE cronhub.runner_bindings SET disabled_at=now() WHERE runner_id=$1`, disabled.id)
	f.exec(`UPDATE cronhub.runner_bindings SET revoked_at=now() WHERE runner_id=$1`, revoked.id)
	// The revoked runner opens runner_reenroll_required; none of them opens this kind.
	if st := f.pass(); st.Opened != 1 || len(f.open()) != 0 {
		t.Fatalf("opened %d: %v", st.Opened, f.open())
	}
	// A draft root revision that is not published does not count either: the active revision is the published one.
	d := f.scriptDraft("draft", governance.Manual, s.version, "root", nil, offered.id)
	f.must("create_job", nil, "", d, 200)
	f.beat(offered, withheldProfile("deny_root"))
	if st := f.pass(); st.Opened != 1 || len(f.open()) != 1 || f.open()["offered"] == "" {
		t.Fatalf("opened %d: %v", st.Opened, f.open())
	}
	// A runner that says root is offered and a reason in one heartbeat contradicts itself: the reason does not count.
	liar := offeredProfile()
	liar.RootWithheld = "deny_root"
	f.beat(offered, liar)
	if st := f.pass(); st.Resolved != 1 || len(f.open()) != 0 {
		t.Fatalf("a profile that offers root and withholds it: %+v %v", st, f.open())
	}
}

// A runner before root_withheld/1 (no capability) is judged by profile.root false, for root script jobs only, and not
// when the launcher is down (runner_launcher_unavailable says that). The cause is not_reported.
func TestRunnerRootWithheldIncidentOldRunnerFallback(t *testing.T) {
	f := newWithheldFixture(t)
	old := f.rootRunner("old", scriptCaps)
	oldDown := f.rootRunner("old-launcher-down", scriptCaps)
	oldSilent := f.rootRunner("old-no-profile", scriptCaps)
	current := f.rootRunner("current-no-reason", withheldCaps)
	for _, r := range []*longRunner{old, oldDown, oldSilent, current} {
		f.rootJob("job-"+r.id.String()[:8], governance.Manual, r)
	}
	f.beat(old, legacyProfile(true))
	f.beat(oldDown, legacyProfile(false))
	f.beat(oldSilent, nil)               // no profile at all: root is not said to be false
	f.beat(current, legacyProfile(true)) // says root_withheld/1 and sends no reason: root_off (G1), see the test of that name
	// The runner whose launcher is down opens runner_launcher_unavailable instead.
	if st := f.pass(); st.Opened != 3 {
		t.Fatalf("opened %d: %v", st.Opened, f.open())
	}
	f.expect(map[string]string{"old": "warning|runner|true|not_reported", "current-no-reason": "warning|runner|true|root_off"})
	// A runner with the capability that reports a reason while launcher is false is not counted either: #43 owns it.
	both := f.rootRunner("current-launcher-down", withheldCaps)
	f.rootJob("job-both", governance.Manual, both)
	bothProfile := withheldProfile("deny_root")
	no := false
	bothProfile.Launcher = &no
	f.beat(both, bothProfile)
	if st := f.pass(); st.Opened != 1 { // runner_launcher_unavailable only
		t.Fatalf("a runner with launcher false opened %d", st.Opened)
	}
	f.expect(map[string]string{"old": "warning|runner|true|not_reported", "current-no-reason": "warning|runner|true|root_off"})
	// The same runner upgrades and starts to say why: the incident follows the reported cause.
	old.cap = withheldCaps
	f.beat(old, withheldProfile("root_dir_refused"))
	if st := f.pass(); st.Opened != 0 || st.Refreshed != 1 {
		t.Fatalf("upgrade: %+v", st)
	}
	f.expect(map[string]string{"old": "warning|runner|true|root_dir_refused", "current-no-reason": "warning|runner|true|root_off"})
	// Its launcher goes down: runner_launcher_unavailable takes over and this one clears.
	f.beat(old, legacyProfile(false))
	if st := f.pass(); st.Resolved != 1 || st.Opened != 1 || len(f.open()) != 1 {
		t.Fatalf("launcher down: %+v %v", st, f.open())
	}
}

// Owner decision G1 2026-12-25: a runner with root_withheld/1 that turned root off (profile.root false) and names no
// reason raises runner_root_withheld with cause root_off while an active root SCRIPT job targets it. A root script
// revision exists only because the target once advertised root true, so root false is a withdrawal. Launcher false is
// left to runner_launcher_unavailable, a reported reason keeps its own cause, and the rule cannot see catalog entries.
func TestRunnerRootWithheldIncidentRootOffCause(t *testing.T) {
	f := newWithheldFixture(t)
	off := f.rootRunner("root-off", withheldCaps)
	offDown := f.rootRunner("root-off-launcher-down", withheldCaps)
	member := f.rootRunner("with-member", withheldCaps)
	catalogOnly := f.bind("catalog-only", withheldCaps...)
	old := f.rootRunner("old", scriptCaps)
	beatCatalog(t, catalogOnly, []heartbeatTask{{taskRef: systemCheck, Root: true}}, append(append([]string{}, withheldCaps...), catalogRootCapability), offeredProfile())
	for _, r := range []*longRunner{off, offDown, member, old} {
		f.rootJob("job-"+r.id.String()[:8], governance.Manual, r)
	}
	f.job("check", nil, catalogOnly.id) // a root catalog job only: no script revision targets catalog-only
	f.beat(off, legacyProfile(true))
	f.beat(offDown, legacyProfile(false))
	f.beat(member, withheldProfile("deny_root"))
	f.beat(old, legacyProfile(true))
	// The catalog-only runner turns root off and, being current but silent, names nothing: the entry just leaves the
	// catalog. Nothing can show that it was withheld, so it does not fire (the cost is a missed incident, never a false one).
	beatCatalog(t, catalogOnly, nil, append(append([]string{}, withheldCaps...), catalogRootCapability), legacyProfile(true))
	// offDown opens runner_launcher_unavailable instead, which is not counted here.
	if st := f.pass(); st.Opened != 4 { // root-off, with-member, old, and runner_launcher_unavailable
		t.Fatalf("opened %d: %v", st.Opened, f.open())
	}
	f.expect(map[string]string{
		"root-off":    "warning|runner|true|root_off",
		"with-member": "warning|runner|true|deny_root",
		"old":         "warning|runner|true|not_reported",
	})
	// The same runner then reports a reason: the incident follows it and does not double.
	f.beat(off, withheldProfile("root_dir_refused"))
	if st := f.pass(); st.Opened != 0 || st.Refreshed != 1 {
		t.Fatalf("a reason replaces root_off: %+v", st)
	}
	f.expect(map[string]string{
		"root-off":    "warning|runner|true|root_dir_refused",
		"with-member": "warning|runner|true|deny_root",
		"old":         "warning|runner|true|not_reported",
	})
	// Root is offered again: it resolves.
	f.beat(off, offeredProfile())
	if st := f.pass(); st.Resolved != 1 {
		t.Fatalf("offered again: %+v", st)
	}
}

// The reason is stored only from a heartbeat that carries root_withheld/1, through the real route: a heartbeat that
// stepped down (no capability) leaves nothing stale, and the incident falls back to profile.root false.
func TestRunnerRootWithheldIsStrippedWithoutTheCapability(t *testing.T) {
	f := newWithheldFixture(t)
	r := f.rootRunner("steps-down", withheldCaps)
	f.rootJob("job", governance.Manual, r)
	f.beat(r, withheldProfile("deny_root", systemCheck))
	stored := func() map[string]any {
		var raw []byte
		f.scalar(`SELECT profile FROM cronhub.runner_bindings WHERE runner_id=$1`, &raw, r.id)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if p := stored(); p["root_withheld"] != "deny_root" || p["root_withheld_tasks"] == nil {
		t.Fatalf("stored with the capability: %v", p)
	}
	f.pass()
	f.expect(map[string]string{"steps-down": "warning|runner|true|deny_root"})
	r.cap = scriptCaps
	f.beat(r, withheldProfile("deny_root", systemCheck)) // the member is sent (a buggy or mixed runner) but the capability is not
	if p := stored(); p["root_withheld"] != nil || p["root_withheld_tasks"] != nil || p["root"] != false {
		t.Fatalf("stored without the capability: %v", p)
	}
	if st := f.pass(); st.Refreshed != 1 || st.Opened != 0 || st.Resolved != 0 {
		t.Fatalf("fallback: %+v", st)
	}
	f.expect(map[string]string{"steps-down": "warning|runner|true|not_reported"})
	// The strictly validated member: an unknown reason is a 422 on the heartbeat.
	m := r.base()
	m.Capabilities, m.Profile = withheldCaps, withheldProfile("because")
	if code, _ := r.send("heartbeat", m); code != 422 {
		t.Fatalf("unknown reason: %d", code)
	}
}

// runner_root_withheld is a warning like runner_launcher_unavailable: announced while it is open, and not suppressed-proof
// (only root_new_digest, attempt_failed, attempt_unknown and local_offline_expired are): acknowledged or manually
// resolved before its turn, it is not announced.
func TestRunnerRootWithheldFollowsTheWarningNotificationRules(t *testing.T) {
	insert := func(c *criticalFixture) uuid.UUID {
		id := uuid.New()
		c.exec(`INSERT INTO cronhub.incidents(id,scope_id,kind,severity,subject_type,subject_key,runner_id,subject_label,status,first_seen_at,last_seen_at)
 VALUES($1,$2,'runner_root_withheld','warning','runner',$3,$4,'db-1','open',$5,$5)`, id, c.scope, c.r.id.String(), c.r.id, c.now)
		return id
	}
	c := newCriticalFixture(t)
	insert(c)
	c.announce()
	c.announce()
	if got := c.sentKind("runner_root_withheld"); got != 1 {
		t.Fatalf("an open incident was announced %d times", got)
	}
	for name, set := range map[string]string{
		"acknowledged": `status='acknowledged',acknowledged_at=$2,acknowledged_by=$3,version=version+1`,
		"resolved":     `status='resolved',resolved_at=$2,resolution='manual',resolved_by=$3,version=version+1`,
	} {
		t.Run(name, func(t *testing.T) {
			c := newCriticalFixture(t)
			id := insert(c)
			c.exec(`UPDATE cronhub.incidents SET `+set+` WHERE id=$1 AND $3::uuid IS NOT NULL`, id, c.now, uuid.New())
			c.announce()
			if got := c.sentKind("runner_root_withheld"); got != 0 {
				t.Fatalf("%s before its turn: %d notifications, want 0", name, got)
			}
		})
	}
	if rootNewDigestKind == "runner_root_withheld" || !strings.Contains(announceableSQL, "n.kind='root_new_digest'") || strings.Contains(announceableSQL, "runner_root_withheld") {
		t.Fatal("the announce rule must not single this kind out")
	}
}

// Migration 00031: the kind is accepted after Up and refused after Down (which removes its rows), and Up applies again.
func TestMigration00031UpAndDown(t *testing.T) {
	s := newSchemaFixture(t)
	raw, err := os.ReadFile("migrations/00031_runner_root_withheld.sql")
	if err != nil {
		t.Fatal(err)
	}
	upPart, down, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	up := strings.TrimPrefix(upPart, "-- +goose Up")
	insertIncident := `INSERT INTO cronhub.incidents(id,scope_id,kind,severity,subject_type,subject_key,subject_label,status,first_seen_at,last_seen_at)
 VALUES(gen_random_uuid(),$1,'runner_root_withheld','warning','runner','r','r','open',now(),now())`
	insertState := `INSERT INTO cronhub.incident_notify_state(scope_id,kind,last_sent_at) VALUES($1,'runner_root_withheld',now())`
	s.accept(t, insertIncident, s.scope)
	s.accept(t, insertState, s.scope)
	s.exec(t, down)
	s.reject(t, "23514", "incidents_kind_check", insertIncident, s.scope)
	s.reject(t, "23514", "incident_notify_state_kind_check", insertState, s.scope)
	var n int
	if err := s.conn.QueryRow(t.Context(), `SELECT count(*) FROM cronhub.incidents WHERE kind='runner_root_withheld'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows of the new kind after Down: %d %v", n, err)
	}
	s.accept(t, `INSERT INTO cronhub.incidents(id,scope_id,kind,severity,subject_type,subject_key,subject_label,status,first_seen_at,last_seen_at)
 VALUES(gen_random_uuid(),$1,'runner_launcher_unavailable','warning','runner','r','r','open',now(),now())`, s.scope)
	s.exec(t, up)
	s.accept(t, insertIncident, s.scope)
}
