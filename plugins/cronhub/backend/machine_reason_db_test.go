package backend

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// The result and Local report field reason, the runner_launcher_unavailable incident, the job_id of the claim reply and
// migration 00026 (PRs R3 and R4, docs/architecture/managed-scripts.md 4.4 and 4.5).

// Without a reason a message marshals to exactly what it did before the field existed (omitempty), so the fingerprint of
// a replayed old body is unchanged; with one, the reason is part of what the fingerprint covers.
func TestMachineReasonFingerprint(t *testing.T) {
	m := machineMessage{Runner: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Scope: uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		Protocol: 1, Env: "test", Event: uuid.MustParse("33333333-3333-3333-3333-333333333333"), Status: ledger.Failed, Log: "x"}
	plain, _ := json.Marshal(m)
	if strings.Contains(string(plain), "reason") {
		t.Fatalf("an empty reason is marshalled: %s", plain)
	}
	m.Reason = reasonKillSwitch
	with, _ := json.Marshal(m)
	if sha256.Sum256(plain) == sha256.Sum256(with) || !strings.Contains(string(with), `"reason":"kill_switch"`) {
		t.Fatalf("the fingerprint does not cover reason: %s", with)
	}
}

// Every row of the validation table: where a reason may go, which value, and with which status.
func TestMachineReasonValidation(t *testing.T) {
	for _, c := range []struct {
		op, status, reason string
		ok                 bool
	}{
		{"result", "failed", "kill_switch", true},
		{"result", "policy_denied", "kill_switch", true},
		{"result", "policy_denied", "launcher_unavailable", true},
		{"local_report", "failed", "kill_switch", true},
		{"local_report", "policy_denied", "kill_switch", true},
		{"local_report", "policy_denied", "launcher_unavailable", true},
		{"result", "policy_denied", "config_refused", true},
		{"local_report", "policy_denied", "config_refused", true},
		{"local_report", "skipped_overlap", "draining", true},
		{"local_report", "missed", "draining", true},
		{"result", "failed", "", true},
		{"heartbeat", "", "", true},
		{"result", "skipped_overlap", "draining", false},
		{"result", "failed", "draining", false},
		{"result", "succeeded", "kill_switch", false},
		{"result", "failed", "launcher_unavailable", false},
		{"local_report", "succeeded", "draining", false},
		{"local_report", "skipped_overlap", "kill_switch", false},
		{"local_report", "failed", "launcher_unavailable", false},
		{"result", "failed", "config_refused", false},
		{"result", "succeeded", "config_refused", false},
		{"result", "skipped_overlap", "config_refused", false},
		{"local_report", "failed", "config_refused", false},
		{"local_report", "missed", "config_refused", false},
		{"heartbeat", "", "config_refused", false},
		{"result", "failed", "oom", false},
		{"heartbeat", "", "kill_switch", false},
		{"claim", "", "draining", false},
		{"start", "", "kill_switch", false},
		{"local_sync", "", "draining", false},
	} {
		errs := reasonErrors(machineMessage{Status: ledger.Status(c.status), Reason: c.reason}, c.op)
		if (len(errs) == 0) != c.ok {
			t.Errorf("%s %s %q: ok=%v, errors %v", c.op, c.status, c.reason, c.ok, errs)
		}
		for _, e := range errs {
			if e.Pointer != "/reason" {
				t.Errorf("%s %s %q: pointer %s", c.op, c.status, c.reason, e.Pointer)
			}
		}
	}
}

func (h *longRunHarness) reasonOf(attempt uuid.UUID) *string {
	h.t.Helper()
	var r *string
	h.scalar(`SELECT (SELECT reason FROM cronhub.attempt_results WHERE attempt_id=$1)`, &r, attempt)
	return r
}

// A Central result stores its reason, shows it on the execution detail, refuses the wrong combinations with 422
// /reason, and treats a replay as a duplicate and the same event with another reason as a conflict.
func TestResultReasonStoredReadAndReplayed(t *testing.T) {
	h := newScriptHarness(t)
	r := h.scriptRunner("r", scriptCaps, scriptProfile(false, "backup"))
	job, _ := h.job("reasoned", nil, r.id)
	next := func() *machineMessage {
		t.Helper()
		h.run(job)
		m, _ := r.claim()
		if m == nil {
			t.Fatal("nothing offered")
		}
		return m
	}
	body := func(m machineMessage, status, reason string) machineMessage {
		m.Event, m.Status, m.Reason = uuid.New(), ledger.Status(status), reason
		return m
	}

	// failed + kill_switch: the run started and was killed.
	a := next()
	r.start(*a)
	for _, bad := range []struct{ status, reason string }{{"failed", "draining"}, {"succeeded", "kill_switch"}, {"failed", "launcher_unavailable"}, {"failed", "config_refused"}, {"succeeded", "config_refused"}, {"failed", "oom"}} {
		if code, out := r.send("result", body(*a, bad.status, bad.reason)); code != 422 || pointers(decodeRaw(t, out))[0] != "/reason" {
			t.Fatalf("%v: %d %v", bad, code, out)
		}
	}
	if code, out := r.send("heartbeat", func() machineMessage { m := r.base(); m.Reason = reasonKillSwitch; return m }()); code != 422 {
		t.Fatalf("a reason on a heartbeat: %d %v", code, out)
	}
	if got := h.reasonOf(a.Attempt); got != nil {
		t.Fatalf("a refused result stored %v", *got)
	}
	killed := body(*a, "failed", reasonKillSwitch)
	if code, out := r.send("result", killed); code != 204 {
		t.Fatalf("failed + kill_switch: %d %v", code, out)
	}
	if got := h.reasonOf(a.Attempt); got == nil || *got != reasonKillSwitch {
		t.Fatalf("stored reason %v", got)
	}
	if code, out := r.send("result", killed); code != 204 {
		t.Fatalf("a replay of the same body: %d %v", code, out)
	}
	other := killed
	other.Reason = ""
	if code, _ := r.send("result", other); code != 409 {
		t.Fatalf("the same event without the reason: %d, want 409", code)
	}
	var detail []byte
	var v int64
	if err := h.db.QueryRow(context.Background(), detailExecutionSQL, h.scope, a.Execution).Scan(&detail, &v); err != nil {
		t.Fatal(err)
	}
	var d struct {
		Targets []struct {
			Attempts []struct {
				Reason *string `json:"reason"`
			} `json:"attempts"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(detail, &d); err != nil || len(d.Targets) != 1 || len(d.Targets[0].Attempts) != 1 || d.Targets[0].Attempts[0].Reason == nil || *d.Targets[0].Attempts[0].Reason != reasonKillSwitch {
		t.Fatalf("detail attempts: %s (%v)", detail, err)
	}

	// policy_denied + launcher_unavailable: nothing started.
	b := next()
	if code, out := r.send("result", body(*b, "policy_denied", reasonLauncherUnavailable)); code != 204 {
		t.Fatalf("policy_denied + launcher_unavailable: %d %v", code, out)
	}
	if got := h.reasonOf(b.Attempt); got == nil || *got != reasonLauncherUnavailable {
		t.Fatalf("stored reason %v", got)
	}

	// policy_denied + config_refused: the host checks refused the account, catalog entry or root directory.
	b2 := next()
	if code, out := r.send("result", body(*b2, "policy_denied", reasonConfigRefused)); code != 204 {
		t.Fatalf("policy_denied + config_refused: %d %v", code, out)
	}
	if got := h.reasonOf(b2.Attempt); got == nil || *got != reasonConfigRefused {
		t.Fatalf("stored reason %v", got)
	}

	// A result without a reason keeps NULL, and the detail says null.
	c := next()
	r.start(*c)
	r.finish(c, "succeeded")
	if got := h.reasonOf(c.Attempt); got != nil {
		t.Fatalf("reason %v without one sent", *got)
	}
}

func decodeRaw(t *testing.T, in map[string]json.RawMessage) map[string]any {
	t.Helper()
	data, _ := json.Marshal(in)
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A Local report stores its reason: draining with skipped_overlap, launcher_unavailable with policy_denied, kill_switch
// with failed; draining with another status is 422 /reason; a replay is a duplicate and another reason a conflict.
func TestLocalReportReasonStoredAndReplayed(t *testing.T) {
	h := newLocalHarness(t)
	h.ownQueue("skip", 1)
	tick := func(minutesAgo int) time.Time {
		return time.Now().UTC().Truncate(time.Minute).Add(-time.Duration(minutesAgo) * time.Minute)
	}
	reasonAt := func(tk time.Time) *string {
		t.Helper()
		var s *string
		if err := h.db.QueryRow(context.Background(), `SELECT ar.reason FROM cronhub.attempt_results ar JOIN cronhub.execution_attempts a ON a.id=ar.attempt_id
 JOIN cronhub.execution_targets t ON t.id=a.target_id JOIN cronhub.job_executions e ON e.id=t.execution_id WHERE e.job_id=$1 AND e.scheduled_for_utc=$2`, h.job, tk).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	started := func(tk time.Time) map[string]any {
		return map[string]any{"started_at": tk.Add(time.Second), "finished_at": tk.Add(2 * time.Second), "exit_code": 1}
	}
	with := func(extra map[string]any, reason string) map[string]any {
		out := map[string]any{"reason": reason}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	// Refused: nothing is written.
	t0 := tick(8)
	for _, bad := range []struct{ status, reason string }{{"succeeded", "draining"}, {"skipped_overlap", "kill_switch"}, {"failed", "launcher_unavailable"}, {"failed", "config_refused"}, {"missed", "config_refused"}, {"missed", "oom"}} {
		extra := with(nil, bad.reason)
		if bad.status == "succeeded" || bad.status == "failed" {
			extra = with(started(t0), bad.reason)
		}
		code, out := h.report(uuid.New(), t0, bad.status, extra)
		if code != 422 || pointers(out)[0] != "/reason" {
			t.Fatalf("%v: %d %v", bad, code, out)
		}
	}
	if n := h.count(`SELECT count(*) FROM cronhub.attempt_results`); n != 0 {
		t.Fatalf("a refused report stored %d results", n)
	}

	// skipped_overlap + draining, with a replay and a conflict.
	t1, e1 := tick(7), uuid.New()
	if code, out := h.report(e1, t1, "skipped_overlap", with(nil, reasonDraining)); code != 200 || out["status"] != "recorded" {
		t.Fatalf("draining: %d %v", code, out)
	}
	if got := reasonAt(t1); got == nil || *got != reasonDraining {
		t.Fatalf("stored %v", got)
	}
	if code, out := h.report(e1, t1, "skipped_overlap", with(nil, reasonDraining)); code != 200 || out["status"] != "duplicate" {
		t.Fatalf("replay: %d %v", code, out)
	}
	if code, out := h.report(e1, t1, "skipped_overlap", nil); code != 409 || h.code(out) != "local_report_refused" {
		t.Fatalf("the same event without the reason: %d %v", code, out)
	}
	// missed + draining is allowed too.
	if code, out := h.report(uuid.New(), tick(6), "missed", with(nil, reasonDraining)); code != 200 {
		t.Fatalf("missed + draining: %d %v", code, out)
	}

	// policy_denied + launcher_unavailable.
	t2 := tick(5)
	if code, out := h.report(uuid.New(), t2, "policy_denied", with(nil, reasonLauncherUnavailable)); code != 200 {
		t.Fatalf("launcher_unavailable: %d %v", code, out)
	}
	if got := reasonAt(t2); got == nil || *got != reasonLauncherUnavailable {
		t.Fatalf("stored %v", got)
	}

	// policy_denied + config_refused.
	t2b := tick(9)
	if code, out := h.report(uuid.New(), t2b, "policy_denied", with(nil, reasonConfigRefused)); code != 200 {
		t.Fatalf("config_refused: %d %v", code, out)
	}
	if got := reasonAt(t2b); got == nil || *got != reasonConfigRefused {
		t.Fatalf("stored %v", got)
	}

	// failed + kill_switch for a run that started.
	t3 := tick(4)
	if code, out := h.report(uuid.New(), t3, "failed", with(started(t3), reasonKillSwitch)); code != 200 {
		t.Fatalf("kill_switch: %d %v", code, out)
	}
	if got := reasonAt(t3); got == nil || *got != reasonKillSwitch {
		t.Fatalf("stored %v", got)
	}

	// No reason, no value.
	t4 := tick(3)
	if code, out := h.report(uuid.New(), t4, "skipped_overlap", nil); code != 200 {
		t.Fatalf("plain: %d %v", code, out)
	}
	if got := reasonAt(t4); got != nil {
		t.Fatalf("reason %v without one sent", *got)
	}
}

// The claim reply carries job_id for a runner that advertises managed_script/1 (catalog and script claims alike) and
// keeps exactly the older shape for any other runner.
func TestClaimJobIDForManagedScriptRunners(t *testing.T) {
	h := newScriptHarness(t)
	capable := h.scriptRunner("capable", scriptCaps, scriptProfile(false, "backup"))
	plain := h.bind("plain", longRunCapability, slotsCapability)
	jobID := func(body map[string]json.RawMessage) (uuid.UUID, bool) {
		t.Helper()
		raw, ok := body["job_id"]
		if !ok {
			return uuid.Nil, false
		}
		var id uuid.UUID
		if err := json.Unmarshal(raw, &id); err != nil {
			t.Fatal(err)
		}
		return id, true
	}

	catalogJob, _ := h.job("catalog-claim", nil, capable.id, plain.id)
	h.run(catalogJob)
	m, body := capable.claim()
	if m == nil {
		t.Fatal("catalog attempt not offered to the managed_script/1 runner")
	}
	if id, ok := jobID(body); !ok || id != catalogJob {
		t.Fatalf("catalog claim job_id = %v %v, want %s", id, ok, catalogJob)
	}
	capable.finish(m, "policy_denied")
	m, body = plain.claim()
	if m == nil {
		t.Fatal("catalog attempt not offered to the plain runner")
	}
	if _, ok := jobID(body); ok {
		t.Fatalf("a runner without managed_script/1 got job_id: %v", keysOf(body))
	}
	for _, k := range keysOf(body) {
		switch k {
		case "protocol_version", "runner_id", "scope_id", "environment", "execution_id", "target_id", "attempt_id", "revision_id",
			"task_id", "task_version", "policy_id", "policy_version", "expires_at", "max_run_seconds", "ceiling_remaining_seconds":
		default:
			t.Fatalf("the older claim shape gained %q", k)
		}
	}

	s := h.script("claimed", "bash", "echo hi\n", nil)
	scriptJob, _ := h.scriptJob("script-claim", governance.Manual, s.version, "backup", nil, capable.id)
	if code, out := h.runWith(scriptJob, nil); code != 200 {
		t.Fatalf("run: %d %v", code, out)
	}
	m, body = capable.claim()
	if m == nil {
		t.Fatal("script attempt not offered")
	}
	if id, ok := jobID(body); !ok || id != scriptJob {
		t.Fatalf("script claim job_id = %v %v, want %s", id, ok, scriptJob)
	}
	if _, ok := body["scheduled_for"]; ok {
		t.Fatalf("a Manual run has no tick: %v", keysOf(body))
	}
	capable.finish(m, "policy_denied")

	// A scheduled tick carries its minute.
	tickJob, _ := h.scriptJob("script-tick", governance.Central, s.version, "backup", nil, capable.id)
	h.exec(`UPDATE cronhub.job_publications SET published_at=date_trunc('minute',now())-interval '1 minute' WHERE job_id=$1`, tickJob)
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=date_trunc('minute',now())-interval '1 minute' WHERE job_id=$1`, tickJob)
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	var tick time.Time
	h.scalar(`SELECT scheduled_for_utc FROM cronhub.job_executions WHERE job_id=$1`, &tick, tickJob)
	m, body = capable.claim()
	if m == nil {
		t.Fatal("tick attempt not offered")
	}
	var got time.Time
	if err := json.Unmarshal(body["scheduled_for"], &got); err != nil || !got.Equal(tick) {
		t.Fatalf("scheduled_for = %s (%v), want %s", body["scheduled_for"], err, tick)
	}
}

// A runner whose launcher works but that does not run managed scripts (allow_root with a uid 0 catalog entry, or
// deny-scripts on) advertises task_launcher/1 only: its catalog claims still carry job_id, which the launcher's
// allow_root.job_ids check needs (security review of R3/R4, P1-1).
func TestClaimJobIDForTaskLauncherOnlyRunner(t *testing.T) {
	h := newScriptHarness(t)
	rootOnly := h.bind("root-only", longRunCapability, slotsCapability, taskLauncherCapability)
	job, _ := h.job("root-catalog", nil, rootOnly.id)
	h.run(job)
	m, body := rootOnly.claim()
	if m == nil {
		t.Fatal("catalog attempt not offered to the task_launcher/1 runner")
	}
	var id uuid.UUID
	if raw, ok := body["job_id"]; !ok || json.Unmarshal(raw, &id) != nil || id != job {
		t.Fatalf("job_id = %s, want %s (keys %v)", body["job_id"], job, keysOf(body))
	}
	if _, ok := body["task_kind"]; ok {
		t.Fatalf("a catalog claim has no script fields: %v", keysOf(body))
	}
}

// runner_launcher_unavailable: warning, one per runner, while launcher is false and the runner is a target of the
// active revision of a live script job; not for launcher true, a catalog-only target or an archived job; resolved by a
// heartbeat with launcher true.
func TestRunnerLauncherUnavailableIncident(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("watch", "bash", "echo hi\n", nil)
	profile := func(launcher bool) *runnerProfile {
		p := scriptProfile(false, "backup")
		p.Launcher = &launcher
		return p
	}
	down := h.scriptRunner("launcher-down", scriptCaps, profile(true))
	up := h.scriptRunner("launcher-up", scriptCaps, profile(true))
	catalogOnly := h.scriptRunner("catalog-only", scriptCaps, profile(true))
	archived := h.scriptRunner("archived-job", scriptCaps, profile(true))
	h.scriptJob("on-down", governance.Manual, s.version, "backup", nil, down.id)
	h.scriptJob("on-up", governance.Manual, s.version, "backup", nil, up.id)
	h.job("catalog-job", nil, catalogOnly.id)
	archivedJob, _ := h.scriptJob("archived", governance.Manual, s.version, "backup", nil, archived.id)
	h.exec(`UPDATE cronhub.jobs SET archived_by=$2,archived_at=now(),archive_reason='gone' WHERE id=$1`, archivedJob, uuid.New())
	for _, r := range []*longRunner{down, catalogOnly, archived} {
		h.beat(r, profile(false))
	}
	h.beat(up, profile(true))

	pass := func() incidentStats {
		t.Helper()
		var st incidentStats
		err := h.p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) error {
			var now time.Time
			if err := tx.QueryRow(context.Background(), `SELECT clock_timestamp()`).Scan(&now); err != nil {
				return err
			}
			var err error
			st, err = reconcileIncidents(context.Background(), tx, now, nil)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	open := func() []string {
		t.Helper()
		rows, err := h.db.Query(context.Background(), `SELECT subject_label||'|'||severity||'|'||subject_type||'|'||(subject_key=runner_id::text)::text FROM cronhub.incidents WHERE kind='runner_launcher_unavailable' AND status='open' ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	if st := pass(); st.Opened != 1 {
		t.Fatalf("opened %d, want 1", st.Opened)
	}
	if got := open(); len(got) != 1 || got[0] != "launcher-down|warning|runner|true" {
		t.Fatalf("open incidents: %v", got)
	}
	if st := pass(); st.Opened != 0 || st.Resolved != 0 {
		t.Fatalf("a second pass changed things: %+v", st)
	}
	// A heartbeat without a profile (an older runner) clears launcher: false, like launcher true.
	h.beat(down, profile(true))
	if st := pass(); st.Resolved != 1 {
		t.Fatalf("resolved %d, want 1", st.Resolved)
	}
	if got := open(); len(got) != 0 {
		t.Fatalf("still open: %v", got)
	}
	h.beat(down, profile(false))
	if st := pass(); st.Opened != 1 {
		t.Fatalf("a new episode opened %d", st.Opened)
	}
	h.beat(down, nil)
	if st := pass(); st.Resolved != 1 {
		t.Fatalf("an emptied profile resolved %d", st.Resolved)
	}
}

// runner_launcher_unavailable for catalog targets (runner-privilege.md 2.5, Q6): stateless rule on capability names.
// catalog_launcher/1 (model launcher) without task_launcher/1 (launcher reachable), on an enabled binding that targets
// the active revision of a live catalog job, raises one warning. No profile member is involved.
func TestRunnerLauncherUnavailableCatalogIncident(t *testing.T) {
	h := newScriptHarness(t)
	with := func(extra ...string) []string { return append(slices.Clone(scriptCaps), extra...) }
	catalogJob := func(r *longRunner) uuid.UUID {
		id, _ := h.job("job-"+r.id.String()[:8], nil, r.id)
		return id
	}
	healthy := h.scriptRunner("healthy", with(catalogLauncherCapability, taskLauncherCapability), nil)
	lost := h.scriptRunner("lost", with(catalogLauncherCapability, taskLauncherCapability), nil)
	old := h.scriptRunner("old", scriptCaps, nil)
	inproc := h.scriptRunner("in-process", with(taskLauncherCapability), nil)
	archived := h.scriptRunner("archived", with(catalogLauncherCapability), nil)
	disabled := h.scriptRunner("disabled", with(catalogLauncherCapability), nil)
	scriptOnly := h.scriptRunner("script-only", with(catalogLauncherCapability), scriptProfile(false, "backup"))
	for _, r := range []*longRunner{healthy, lost, old, inproc, disabled} {
		catalogJob(r)
	}
	h.exec(`UPDATE cronhub.jobs SET archived_by=$2,archived_at=now(),archive_reason='gone' WHERE id=$1`, catalogJob(archived), uuid.New())
	h.exec(`UPDATE cronhub.runner_bindings SET disabled_at=now() WHERE runner_id=$1`, disabled.id)
	s := h.script("watch", "bash", "echo hi\n", nil)
	h.scriptJob("on-script", governance.Manual, s.version, "backup", nil, scriptOnly.id)

	// The capability is stored as sent.
	var stored []string
	if err := h.db.QueryRow(context.Background(), `SELECT capabilities FROM cronhub.runner_bindings WHERE runner_id=$1`, lost.id).Scan(&stored); err != nil || !slices.Contains(stored, "catalog_launcher/1") {
		t.Fatalf("stored capabilities %v, %v", stored, err)
	}
	// Only "lost" drops task_launcher/1 and keeps catalog_launcher/1.
	lost.cap = with(catalogLauncherCapability)
	h.beat(lost, nil)

	pass := func() incidentStats {
		t.Helper()
		var st incidentStats
		err := h.p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) error {
			var now time.Time
			if err := tx.QueryRow(context.Background(), `SELECT clock_timestamp()`).Scan(&now); err != nil {
				return err
			}
			var err error
			st, err = reconcileIncidents(context.Background(), tx, now, nil)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	open := func() []string {
		t.Helper()
		rows, err := h.db.Query(context.Background(), `SELECT subject_label||'|'||severity||'|'||subject_type||'|'||(subject_key=runner_id::text)::text FROM cronhub.incidents WHERE kind='runner_launcher_unavailable' AND status='open' ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	if st := pass(); st.Opened != 1 {
		t.Fatalf("opened %d, want 1 (open: %v)", st.Opened, open())
	}
	if got := open(); len(got) != 1 || got[0] != "lost|warning|runner|true" {
		t.Fatalf("open incidents: %v", got)
	}
	if st := pass(); st.Opened != 0 || st.Resolved != 0 {
		t.Fatalf("a second pass changed things: %+v", st)
	}
	lost.cap = with(catalogLauncherCapability, taskLauncherCapability)
	h.beat(lost, nil)
	if st := pass(); st.Resolved != 1 || len(open()) != 0 {
		t.Fatalf("resolved %d, open %v", st.Resolved, open())
	}
	// A new episode opens again.
	lost.cap = with(catalogLauncherCapability)
	h.beat(lost, nil)
	if st := pass(); st.Opened != 1 {
		t.Fatalf("a new episode opened %d", st.Opened)
	}
}

// Migration 00026: the new kind is accepted and then refused again after Down (which removes its rows), the reason
// column and its CHECK come and go, and Up applies again.
func TestMigration00026UpAndDown(t *testing.T) {
	f := newSchemaFixture(t)
	raw, err := os.ReadFile("migrations/00026_runner_launcher_unavailable.sql")
	if err != nil {
		t.Fatal(err)
	}
	upPart, down, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	up := strings.TrimPrefix(upPart, "-- +goose Up")
	insertIncident := `INSERT INTO cronhub.incidents(id,scope_id,kind,severity,subject_type,subject_key,subject_label,status,first_seen_at,last_seen_at)
 VALUES(gen_random_uuid(),$1,'runner_launcher_unavailable','warning','runner','r','r','open',now(),now())`
	insertState := `INSERT INTO cronhub.incident_notify_state(scope_id,kind,last_sent_at) VALUES($1,'runner_launcher_unavailable',now())`
	f.accept(t, insertIncident, f.scope)
	f.accept(t, insertState, f.scope)
	var validated bool
	if err := f.conn.QueryRow(t.Context(), `SELECT convalidated FROM pg_constraint WHERE conname='attempt_results_reason_check'`).Scan(&validated); err != nil || validated {
		t.Fatalf("attempt_results_reason_check must exist NOT VALID: %v %v", validated, err)
	}

	f.exec(t, insertIncident, f.scope)
	f.exec(t, down)
	f.reject(t, "23514", "incidents_kind_check", insertIncident, f.scope)
	f.reject(t, "23514", "incident_notify_state_kind_check", insertState, f.scope)
	var n int
	if err := f.conn.QueryRow(t.Context(), `SELECT count(*) FROM cronhub.incidents WHERE kind='runner_launcher_unavailable'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows of the new kind after Down: %d %v", n, err)
	}
	if err := f.conn.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns WHERE table_schema='cronhub' AND table_name='attempt_results' AND column_name='reason'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("reason column after Down: %d %v", n, err)
	}
	f.exec(t, up)
	f.accept(t, insertIncident, f.scope)
}

// Migration 00030: attempt_results.reason accepts config_refused after Up and refuses it after Down (which clears the
// reason of the rows that carry it and keeps the rest), and Up applies again. The CHECK stays NOT VALID like 00026's.
func TestMigration00030UpAndDown(t *testing.T) {
	f := newSchemaFixture(t)
	raw, err := os.ReadFile("migrations/00030_attempt_results_config_refused.sql")
	if err != nil {
		t.Fatal(err)
	}
	upPart, down, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	up := strings.TrimPrefix(upPart, "-- +goose Up")
	// The ledger chain behind an attempt is not the subject here: foreign keys are not enforced on this connection, so a
	// result can hang on a made-up attempt and only its CHECKs are exercised.
	f.exec(t, `SET session_replication_role = replica`)
	t.Cleanup(func() { _, _ = f.conn.Exec(context.Background(), `SET session_replication_role = DEFAULT`) })
	insert := func(reason string) string {
		return `INSERT INTO cronhub.attempt_results(attempt_id,source_id,status,fingerprint,exit_code,output,truncated,reason)
 VALUES('44444444-4444-4444-4444-444444444444',gen_random_uuid(),'policy_denied','\x00',NULL,'',false,` + reason + `)`
	}
	f.accept(t, insert("'config_refused'"))
	f.exec(t, `DELETE FROM cronhub.attempt_results`)
	for _, ok := range []string{"'kill_switch'", "'draining'", "'launcher_unavailable'", "NULL"} {
		f.accept(t, insert(ok))
		f.exec(t, `DELETE FROM cronhub.attempt_results`)
	}
	f.reject(t, "23514", "attempt_results_reason_check", insert("'oom'"))
	var validated bool
	if err := f.conn.QueryRow(t.Context(), `SELECT convalidated FROM pg_constraint WHERE conname='attempt_results_reason_check'`).Scan(&validated); err != nil || validated {
		t.Fatalf("attempt_results_reason_check must stay NOT VALID: %v %v", validated, err)
	}

	f.exec(t, insert("'config_refused'"))
	f.exec(t, down)
	var reason *string
	if err := f.conn.QueryRow(t.Context(), `SELECT reason FROM cronhub.attempt_results`).Scan(&reason); err != nil || reason != nil {
		t.Fatalf("a row carrying config_refused after Down: %v %v", reason, err)
	}
	f.exec(t, `DELETE FROM cronhub.attempt_results`)
	f.reject(t, "23514", "attempt_results_reason_check", insert("'config_refused'"))
	f.accept(t, insert("'launcher_unavailable'"))
	f.exec(t, up)
	f.exec(t, `DELETE FROM cronhub.attempt_results`)
	f.accept(t, insert("'config_refused'"))
}
