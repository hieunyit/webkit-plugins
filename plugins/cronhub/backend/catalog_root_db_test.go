package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// Root catalog entries (managed-scripts.md 4.3, T1, T13): the heartbeat marks the catalog entries that run as root,
// the revision reads and the approve and publish audit name the targets that would run a catalog revision as root,
// and a Central or Local start of such an entry keeps its first start and opens root_new_digest like a root script.

// tasksOf is a heartbeat catalog of references without root marks (what every runner before the flag sends).
func tasksOf(refs ...taskRef) []heartbeatTask {
	out := make([]heartbeatTask, len(refs))
	for i, r := range refs {
		out[i] = heartbeatTask{taskRef: r}
	}
	return out
}

var systemCheck = taskRef{"system-check", "1", "standard", "1"}

const systemCheckCodeRef = "catalog:system-check@1/standard@1"

// beatCatalog sends a heartbeat with the given catalog, capabilities and profile.
func beatCatalog(t *testing.T, r *longRunner, tasks []heartbeatTask, caps []string, profile *runnerProfile) {
	t.Helper()
	m := r.base()
	m.Tasks, m.Capabilities, m.Profile = tasks, caps, profile
	if code, body := r.send("heartbeat", m); code != 204 {
		t.Fatalf("heartbeat: %d %v", code, body)
	}
	r.cap = caps
}

func rootProfile() *runnerProfile {
	root, launcher := true, true
	return &runnerProfile{Root: &root, Launcher: &launcher}
}

func TestCatalogRootFlagIsStored(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("db-1", longRunCapability)
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true}, {taskRef: taskRef{"other", "1", "standard", "1"}}},
		[]string{longRunCapability, catalogRootCapability}, rootProfile())
	var stored string
	h.scalar(`SELECT catalog::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &stored, r.id)
	// Only true is stored: the other entry is exactly what a runner before the flag sent.
	want := `[{"root": true, "task_id": "system-check", "policy_id": "standard", "task_version": "1", "policy_version": "1"}, {"task_id": "other", "policy_id": "standard", "task_version": "1", "policy_version": "1"}]`
	if stored != want {
		t.Fatalf("stored catalog %s", stored)
	}
	// One reference is root or not, never both.
	m := r.base()
	m.Tasks = []heartbeatTask{{taskRef: systemCheck, Root: true}, {taskRef: systemCheck}}
	if code, body := r.send("heartbeat", m); code != 422 || !bytes.Contains(body["errors"], []byte("/tasks/1")) {
		t.Fatalf("duplicate reference with another root mark: %d %v", code, body)
	}
	// A heartbeat without the marks (an older runner, or a runner that stepped down) clears them.
	beatCatalog(t, r, tasksOf(systemCheck), []string{longRunCapability}, nil)
	h.scalar(`SELECT catalog::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &stored, r.id)
	if bytes.Contains([]byte(stored), []byte("root")) {
		t.Fatalf("stale root mark: %s", stored)
	}
	// The catalog list carries root.
	h.exec(`UPDATE cronhub.runner_bindings SET catalog=$2 WHERE runner_id=$1`, r.id, `[{"task_id":"system-check","task_version":"1","policy_id":"standard","policy_version":"1","root":true},{"task_id":"other","task_version":"1","policy_id":"standard","policy_version":"1"}]`)
	var spec listSpec
	for _, s := range listSpecs {
		if s.path == "catalog" {
			spec = s
		}
	}
	rows, err := h.db.Query(context.Background(), `SELECT `+spec.payload+` FROM `+spec.from+` WHERE b.runner_id=$1 ORDER BY ref.task_id`, r.id)
	if err != nil {
		t.Fatal(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowTo[map[string]any])
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0]["task_id"] != "other" || items[0]["root"] != false || items[1]["root"] != true {
		t.Fatalf("catalog list %v", items)
	}
}

func revisionRead(t *testing.T, h *longRunHarness, job, rev uuid.UUID) map[string]any {
	t.Helper()
	var data []byte
	if err := h.db.QueryRow(context.Background(), jobRevisionDetail, h.scope, job, rev).Scan(&data); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func ids(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, s := range list {
		out = append(out, s.(string))
	}
	slices.Sort(out)
	return out
}

func auditFor(h *longRunHarness, action string) []module.AuditEntry {
	var out []module.AuditEntry
	for _, e := range h.p.deps.Audit.(*testControlAudit).entries {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

// Three targets of one catalog job: root (marks the entry, catalog_root/1), plain (catalog_root/1, no mark) and old
// (opted in to root, but a runner before the flag: no capability, no mark). Only root gets the badge, the audit field,
// the first start and the incident; old is listed as unreported.
func TestCatalogRootTargetsFirstStartAndIncident(t *testing.T) {
	h := newLongRunHarness(t)
	root := h.bind("root", longRunCapability)
	plain := h.bind("plain", longRunCapability)
	old := h.bind("old", longRunCapability)
	beatCatalog(t, root, []heartbeatTask{{taskRef: systemCheck, Root: true}}, []string{longRunCapability, catalogRootCapability}, rootProfile())
	beatCatalog(t, plain, tasksOf(systemCheck), []string{longRunCapability, catalogRootCapability}, rootProfile())
	beatCatalog(t, old, tasksOf(systemCheck), []string{longRunCapability}, rootProfile())

	job, rev := h.job("check", nil, root.id, plain.id, old.id)
	body := revisionRead(t, h, job, rev)
	if got := ids(body["root_target_ids"]); !slices.Equal(got, []string{root.id.String()}) {
		t.Fatalf("root_target_ids %v", body["root_target_ids"])
	}
	if got := ids(body["root_unreported_target_ids"]); !slices.Equal(got, []string{old.id.String()}) {
		t.Fatalf("root_unreported_target_ids %v", body["root_unreported_target_ids"])
	}
	for _, action := range []string{"cronhub.approve", "cronhub.publish"} {
		entries := auditFor(h, action)
		if len(entries) != 1 || !slices.Equal(entries[0].Changes["root_target_ids"].([]string), []string{root.id.String()}) {
			t.Fatalf("%s audit: %+v", action, entries)
		}
	}

	startAll := func() {
		t.Helper()
		h.run(job)
		for _, r := range []*longRunner{root, plain, old} {
			offered, _ := r.claim()
			if offered == nil {
				t.Fatalf("%s: nothing offered", r.id)
			}
			r.start(*offered)
			starts := auditFor(h, "cronhub.machine_start")
			last := starts[len(starts)-1].Changes
			if r == root && (last["run_as"] != runAsRoot || last["code_ref"] != systemCheckCodeRef) {
				t.Fatalf("root machine_start audit %v", last)
			}
			if r != root && (last["run_as"] != nil || last["code_ref"] != nil) {
				t.Fatalf("non-root machine_start audit %v", last)
			}
			m := *offered
			m.Event, m.Status = uuid.New(), "succeeded"
			if code, body := r.send("result", m); code != 204 {
				t.Fatalf("result: %d %v", code, body)
			}
		}
	}
	startAll()
	startAll() // a repeat of the key keeps the first row
	type firstStart struct {
		runner        uuid.UUID
		codeRef, as   string
		digest        []byte
		attemptExists bool
	}
	rows, err := h.db.Query(context.Background(), `SELECT f.runner_id,f.code_ref,f.run_as,f.effective_args_digest,
 EXISTS(SELECT FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE a.id=f.attempt_id AND t.runner_id=f.runner_id)
 FROM cronhub.root_first_starts f`)
	if err != nil {
		t.Fatal(err)
	}
	var got []firstStart
	for rows.Next() {
		var f firstStart
		if err := rows.Scan(&f.runner, &f.codeRef, &f.as, &f.digest, &f.attemptExists); err != nil {
			t.Fatal(err)
		}
		got = append(got, f)
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	empty := sha256.Sum256([]byte("{}"))
	if len(got) != 1 || got[0].runner != root.id || got[0].codeRef != systemCheckCodeRef || got[0].as != runAsRoot ||
		!bytes.Equal(got[0].digest, empty[:]) || !got[0].attemptExists {
		t.Fatalf("root first starts %+v", got)
	}

	// The incident pass opens one critical root_new_digest for the root target only.
	err = h.p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) error {
		var now time.Time
		if err := tx.QueryRow(context.Background(), `SELECT clock_timestamp()`).Scan(&now); err != nil {
			return err
		}
		_, err := reconcileIncidents(context.Background(), tx, now, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	var runner uuid.UUID
	var key string
	h.scalar(`SELECT count(*) FROM cronhub.incidents WHERE kind='root_new_digest'`, &n)
	if n != 1 {
		t.Fatalf("%d root_new_digest incidents, want 1", n)
	}
	h.scalar(`SELECT runner_id FROM cronhub.incidents WHERE kind='root_new_digest' AND severity='critical' AND status='open'`, &runner)
	h.scalar(`SELECT subject_key FROM cronhub.incidents WHERE kind='root_new_digest'`, &key)
	if runner != root.id || key != "root:"+root.id.String()+":"+systemCheckCodeRef+":"+hexDigest(empty[:]) {
		t.Fatalf("incident runner %s key %s", runner, key)
	}

	// A new task version is new code to the center: a second key.
	h.exec(`UPDATE cronhub.runner_bindings SET catalog=$2 WHERE runner_id=$1`, root.id, `[{"task_id":"system-check","task_version":"2","policy_id":"standard","policy_version":"1","root":true}]`)
	var codeRef *string
	h.scalar(`SELECT CASE WHEN `+catalogRootSQL+` THEN `+catalogCodeRefSQL+` END FROM cronhub.job_revisions r JOIN cronhub.runner_bindings b ON b.runner_id=$2 WHERE r.id=$1`, &codeRef, rev, root.id)
	if codeRef != nil {
		t.Fatalf("version 1 of the revision is root on a runner that marks only version 2: %v", *codeRef)
	}
}

// A script revision has no root target lists (its run_as says it), and a catalog revision on a target that marks
// nothing has none, but names it as unreported when it opted in to root without catalog_root/1.
func TestCatalogRootTargetsAreNullForScriptsAndEmptyWithoutMarks(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("noop", "bash", "exit 0\n", nil)
	r := h.scriptRunner("runner", scriptCaps, scriptProfile(true, "backup"))
	job, rev := h.scriptJob("noop", "manual", s.version, "root", nil, r.id)
	body := revisionRead(t, h.longRunHarness, job, rev)
	if v, ok := body["root_target_ids"]; !ok || v != nil || body["root_unreported_target_ids"] != nil {
		t.Fatalf("script revision %v", body)
	}
	for _, action := range []string{"cronhub.approve", "cronhub.publish"} {
		for _, e := range auditFor(h.longRunHarness, action) {
			if _, has := e.Changes["root_target_ids"]; has {
				t.Fatalf("%s audit of a script revision carries root_target_ids: %v", action, e.Changes)
			}
		}
	}
	job2, rev2 := h.job("plain", nil, r.id)
	body = revisionRead(t, h.longRunHarness, job2, rev2)
	if l, ok := body["root_target_ids"].([]any); !ok || len(l) != 0 {
		t.Fatalf("catalog revision without marks: %v", body["root_target_ids"])
	}
	// This runner opted in to root but does not send catalog_root/1: its catalog marks cannot be trusted.
	if got := ids(body["root_unreported_target_ids"]); !slices.Equal(got, []string{r.id.String()}) {
		t.Fatalf("root_unreported_target_ids %v", body["root_unreported_target_ids"])
	}
	entries := auditFor(h.longRunHarness, "cronhub.publish")
	if last := entries[len(entries)-1].Changes["root_target_ids"]; last == nil || len(last.([]string)) != 0 {
		t.Fatalf("catalog publish audit records an empty list: %v", last)
	}
}

// The notification rule of root_new_digest (#36) holds for a catalog root start: announced even when acknowledged
// before the announcement. The row is written by recordRootCatalogStart itself, from the binding's catalog.
func TestCatalogRootNewDigestIsNotifiedLikeAScript(t *testing.T) {
	c := newCriticalFixture(t)
	record := func() {
		t.Helper()
		attempt := c.attempt(c.scope, c.j, c.r, "succeeded", c.at(-time.Second))
		if err := c.p.deps.Tx.WithTx(c.t.Context(), func(tx pgx.Tx) error {
			return recordRootCatalogStart(c.t.Context(), tx, c.r.id, attempt, c.j.rev, c.now, "")
		}); err != nil {
			t.Fatal(err)
		}
		c.tick(0)
	}
	// Not marked: nothing is kept and nothing opens.
	c.exec(`UPDATE cronhub.runner_bindings SET catalog='[{"task_id":"demo","task_version":"1","policy_id":"std","policy_version":"1"}]' WHERE runner_id=$1`, c.r.id)
	record()
	if open := c.incidents(c.scope, `AND kind='root_new_digest'`); len(open) != 0 {
		t.Fatalf("a non-root catalog start opened %+v", open)
	}
	c.exec(`UPDATE cronhub.runner_bindings SET catalog='[{"task_id":"demo","task_version":"1","policy_id":"std","policy_version":"1","root":true}]' WHERE runner_id=$1`, c.r.id)
	record()
	in := c.only(c.scope, "root_new_digest", "open")
	if in.Severity != "critical" {
		t.Fatalf("incident %+v", in)
	}
	c.exec(`UPDATE cronhub.incidents SET status='acknowledged',acknowledged_at=$2,acknowledged_by=$3,version=version+1 WHERE id=$1`, in.ID, c.now, uuid.New())
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 1 {
		t.Fatalf("acknowledged catalog root_new_digest sent %d notifications, want 1", got)
	}
	var codeRef string
	if err := c.pool.QueryRow(t.Context(), `SELECT code_ref FROM cronhub.root_first_starts`).Scan(&codeRef); err != nil || codeRef != "catalog:demo@1/std@1" {
		t.Fatalf("code_ref %q %v", codeRef, err)
	}
}

// A Local tick of a root catalog entry is known at its report (section 4.3): the report keeps the first start and
// its audit names the entry, exactly like a Local root script.
func TestCatalogRootLocalReport(t *testing.T) {
	h := newScriptHarness(t)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	r := h.scriptRunner("local", scriptCaps, scriptProfile(true, "backup"))
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true}}, append(slices.Clone(scriptCaps), catalogRootCapability), scriptProfile(true, "backup"))
	draft := h.settings
	draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.Schedule, draft.Timezone, draft.OfflineTTLSeconds, draft.Reason =
		"test", "local-check", "local", []uuid.UUID{r.id}, "* * * * *", "UTC", ptr(3600), "local catalog"
	res, _ := h.call("create_job", uuid.Nil, uuid.Nil, "", draft, 200)
	job, rev := res.ID, *res.Revision
	h.approveAndPublish(job, rev)

	sync := func(holdings []localHolding) []map[string]json.RawMessage {
		t.Helper()
		m := r.base()
		m.Holdings = holdings
		code, body := r.send("local_sync", m)
		if code != 200 {
			t.Fatalf("sync: %d %v", code, body)
		}
		var grants []map[string]json.RawMessage
		_ = json.Unmarshal(body["grants"], &grants)
		return grants
	}
	grants := sync(nil)
	if len(grants) != 1 {
		t.Fatalf("grants: %v", grants)
	}
	var digest string
	_ = json.Unmarshal(grants[0]["digest"], &digest)
	if grants = sync([]localHolding{{Job: job, Revision: rev, Digest: digest, Status: "active"}}); string(grants[0]["state"]) != `"run"` {
		t.Fatalf("after holding: %v", grants)
	}
	h.exec(`UPDATE cronhub.schedule_assignments SET effective_from=now()-interval '10 minutes' WHERE job_id=$1 AND stopped_at IS NULL`, job)
	var tick time.Time
	h.scalar(`SELECT date_trunc('minute',clock_timestamp())-interval '1 minute'`, &tick)
	started := tick.Add(time.Second)
	m := r.base()
	m.Job, m.Revision, m.Event, m.ScheduledFor, m.StartedAt, m.FinishedAt, m.Status = job, rev, uuid.New(), &tick, &started, &started, "succeeded"
	if code, body := r.send("local_report", m); code != 200 {
		t.Fatalf("report: %d %v", code, body)
	}
	var codeRef string
	h.scalar(`SELECT code_ref FROM cronhub.root_first_starts WHERE runner_id=$1`, &codeRef, r.id)
	if codeRef != systemCheckCodeRef {
		t.Fatalf("code_ref %s", codeRef)
	}
	if a := h.p.deps.Audit.(*testControlAudit).last(); a.Action != "cronhub.machine_local_report" || a.Changes["run_as"] != runAsRoot || a.Changes["code_ref"] != systemCheckCodeRef {
		t.Fatalf("local report audit: %+v", a)
	}
}

// A root mark without catalog_root/1 is not stored: the runner does not claim to mark every root entry, so the target
// is listed as unreported (when it opted in to root) and never also as a root target, and its start records nothing.
func TestCatalogRootMarkWithoutCapabilityIsIgnored(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("mixed", longRunCapability)
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true}}, []string{longRunCapability}, rootProfile())
	var stored string
	h.scalar(`SELECT catalog::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &stored, r.id)
	if bytes.Contains([]byte(stored), []byte("root")) {
		t.Fatalf("a mark without catalog_root/1 was stored: %s", stored)
	}
	job, rev := h.job("mixed", nil, r.id)
	body := revisionRead(t, h, job, rev)
	if got := ids(body["root_target_ids"]); len(got) != 0 {
		t.Fatalf("root_target_ids %v", got)
	}
	if got := ids(body["root_unreported_target_ids"]); !slices.Equal(got, []string{r.id.String()}) {
		t.Fatalf("root_unreported_target_ids %v", got)
	}
	h.run(job)
	offered, _ := r.claim()
	if offered == nil {
		t.Fatal("nothing offered")
	}
	r.start(*offered)
	var n int
	h.scalar(`SELECT count(*) FROM cronhub.root_first_starts`, &n)
	if n != 0 {
		t.Fatalf("%d first starts from an ignored mark", n)
	}
}
