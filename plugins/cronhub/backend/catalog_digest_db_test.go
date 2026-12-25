package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/jackc/pgx/v5"
)

// Executable digest per catalog entry (catalog_digest/1) and what a Local report says it ran (local_run_as/1),
// managed-scripts.md 4.3 follow-ups. Both are advisory and both are read only from a runner that advertises the
// capability.

const (
	digestA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func digestCodeRef(digest string) string { return systemCheckCodeRef + "#sha256:" + digest }

func storedCatalog(t *testing.T, h *longRunHarness, r *longRunner) string {
	t.Helper()
	var stored string
	h.scalar(`SELECT catalog::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &stored, r.id)
	return stored
}

func TestCatalogDigestIsStoredOnlyWithTheCapability(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("digest", longRunCapability)
	withCaps := []string{longRunCapability, catalogRootCapability, catalogDigestCapability}
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestA}}, withCaps, rootProfile())
	if stored := storedCatalog(t, h, r); !strings.Contains(stored, `"sha256": "`+digestA+`"`) || !strings.Contains(stored, `"root": true`) {
		t.Fatalf("stored catalog %s", stored)
	}
	// The same body without catalog_digest/1 (a runner that stepped down, or a forged digest): stripped, root kept.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestA}}, []string{longRunCapability, catalogRootCapability}, rootProfile())
	if stored := storedCatalog(t, h, r); strings.Contains(stored, "sha256") || !strings.Contains(stored, `"root": true`) {
		t.Fatalf("a digest without catalog_digest/1 was stored, or the root mark lost: %s", stored)
	}
	// A heartbeat without digests clears them: a target is digested or not, never stale.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestA}}, withCaps, rootProfile())
	beatCatalog(t, r, tasksOf(systemCheck), withCaps, rootProfile())
	if stored := storedCatalog(t, h, r); strings.Contains(stored, "sha256") {
		t.Fatalf("stale digest: %s", stored)
	}
	// The shape is checked whatever the capability: it ends up inside a code reference.
	for _, bad := range []string{"AAAA", strings.ToUpper(digestA), digestA + "0", digestA[:63] + "#", strings.Repeat("g", 64)} {
		m := r.base()
		m.Tasks, m.Capabilities = []heartbeatTask{{taskRef: systemCheck, Digest: bad}}, withCaps
		if code, body := r.send("heartbeat", m); code != 422 || !bytes.Contains(body["errors"], []byte("/tasks/0/sha256")) {
			t.Fatalf("digest %q: %d %v", bad, code, body)
		}
	}
}

// startRoot runs one Central attempt of the job on r and returns the code_ref of its machine_start audit (nil when the
// start was not recorded as root).
func startRoot(t *testing.T, h *longRunHarness, r *longRunner, job uuid.UUID) any {
	t.Helper()
	h.run(job)
	offered, _ := r.claim()
	if offered == nil {
		t.Fatal("nothing offered")
	}
	r.start(*offered)
	starts := auditFor(h, "cronhub.machine_start")
	last := starts[len(starts)-1].Changes
	m := *offered
	m.Event, m.Status = uuid.New(), "succeeded"
	if code, body := r.send("result", m); code != 204 {
		t.Fatalf("result: %d %v", code, body)
	}
	return last["code_ref"]
}

func firstStartRefs(t *testing.T, h *longRunHarness) []string {
	t.Helper()
	rows, err := h.db.Query(context.Background(), `SELECT code_ref FROM cronhub.root_first_starts ORDER BY code_ref`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var refs []string
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ref)
	}
	return refs
}

func rootNewDigestCount(t *testing.T, h *longRunHarness) int {
	t.Helper()
	err := h.p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) error {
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
	h.scalar(`SELECT count(*) FROM cronhub.incidents WHERE kind='root_new_digest'`, &n)
	return n
}

// The code reference of a root first start carries the digest when the runner advertised one, and is the reference of
// earlier releases when it did not; a changed executable under the same version is a new key and a new incident.
func TestCatalogDigestFoldsIntoTheCodeRefAndRaisesANewIncident(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("digest", longRunCapability)
	full := []string{longRunCapability, catalogRootCapability, catalogDigestCapability}
	job, _ := h.job("check", nil, r.id)

	// No digest (a runner without catalog_digest/1): exactly today's reference.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true}}, []string{longRunCapability, catalogRootCapability}, rootProfile())
	if ref := startRoot(t, h, r, job); ref != systemCheckCodeRef {
		t.Fatalf("code_ref without a digest %v", ref)
	}
	if got := firstStartRefs(t, h); !slices.Equal(got, []string{systemCheckCodeRef}) {
		t.Fatalf("first starts %v", got)
	}
	if n := rootNewDigestCount(t, h); n != 1 {
		t.Fatalf("%d incidents", n)
	}

	// The runner is upgraded: its digest makes a new key, recorded as a silent baseline (the entry was already started
	// as root here): no new incident, and a repeat changes nothing.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestA}}, full, rootProfile())
	if ref := startRoot(t, h, r, job); ref != digestCodeRef(digestA) {
		t.Fatalf("code_ref with a digest %v", ref)
	}
	startRoot(t, h, r, job) // the same binary again: nothing new
	if got := firstStartRefs(t, h); !slices.Equal(got, []string{systemCheckCodeRef, digestCodeRef(digestA)}) {
		t.Fatalf("first starts %v", got)
	}
	if n := rootNewDigestCount(t, h); n != 1 {
		t.Fatalf("%d incidents after the first digest, want the baseline to stay silent", n)
	}
	var silent int
	h.scalar(`SELECT count(*) FROM cronhub.root_first_starts WHERE attempt_id IS NULL`, &silent)
	if silent != 1 {
		t.Fatalf("%d silent baselines", silent)
	}

	// The executable changed under the same task and policy versions: new code to the center.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestB}}, full, rootProfile())
	if ref := startRoot(t, h, r, job); ref != digestCodeRef(digestB) {
		t.Fatalf("code_ref after the binary changed %v", ref)
	}
	if got := firstStartRefs(t, h); len(got) != 3 || !slices.Contains(got, digestCodeRef(digestB)) {
		t.Fatalf("first starts %v", got)
	}
	if n := rootNewDigestCount(t, h); n != 2 {
		t.Fatalf("a changed binary opened %d incidents in all, want 2 (the original and the change)", n)
	}
	var keys []string
	rows, _ := h.db.Query(context.Background(), `SELECT subject_key FROM cronhub.incidents WHERE kind='root_new_digest'`)
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		keys = append(keys, k)
	}
	rows.Close()
	for _, k := range keys {
		if !strings.HasPrefix(k, "root:"+r.id.String()+":catalog:system-check@1/standard@1") {
			t.Fatalf("incident key %q", k)
		}
	}

	// A runner that steps down again goes back to the plain reference, which is already known: no new incident.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestB}}, []string{longRunCapability, catalogRootCapability}, rootProfile())
	if ref := startRoot(t, h, r, job); ref != systemCheckCodeRef {
		t.Fatalf("code_ref after step-down %v", ref)
	}
	if n := rootNewDigestCount(t, h); n != 2 {
		t.Fatalf("%d incidents after a step down", n)
	}
	// ...and back up to the first digest again: known keys, nothing new.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestA}}, full, rootProfile())
	startRoot(t, h, r, job)
	if n := rootNewDigestCount(t, h); n != 2 || len(firstStartRefs(t, h)) != 3 {
		t.Fatalf("%d incidents after a step down and up", n)
	}
}

// A runner that digests from its first start (no earlier bare reference), and an entry first seen with a digest on a
// runner that already started another reference, are new code: the baseline is silent only for a known entry.
func TestCatalogDigestBaselineIsSilentOnlyForAKnownEntry(t *testing.T) {
	h := newLongRunHarness(t)
	known := h.bind("known", longRunCapability)
	fresh := h.bind("fresh", longRunCapability)
	full := []string{longRunCapability, catalogRootCapability, catalogDigestCapability}
	job, _ := h.job("check", nil, known.id, fresh.id)
	beatCatalog(t, known, []heartbeatTask{{taskRef: systemCheck, Root: true}}, []string{longRunCapability, catalogRootCapability}, rootProfile())
	startRoot(t, h, known, job)
	// The new runner never started this entry: its first, digested start alerts.
	beatCatalog(t, fresh, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestA}}, full, rootProfile())
	startRoot(t, h, fresh, job)
	if n := rootNewDigestCount(t, h); n != 2 {
		t.Fatalf("%d incidents, want the bare start and the brand-new runner", n)
	}
	// The known runner upgrades: silent.
	beatCatalog(t, known, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestA}}, full, rootProfile())
	startRoot(t, h, known, job)
	if n := rootNewDigestCount(t, h); n != 2 {
		t.Fatalf("the upgrade of a known entry opened an incident: %d", n)
	}
	var silent int
	h.scalar(`SELECT count(*) FROM cronhub.root_first_starts WHERE attempt_id IS NULL`, &silent)
	if silent != 1 {
		t.Fatalf("%d silent baselines, want 1", silent)
	}
}

// A digested entry that is not root records nothing: the digest is only ever part of a root reference.
func TestCatalogDigestOfANonRootEntryRecordsNothing(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("plain", longRunCapability)
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Digest: digestA}}, []string{longRunCapability, catalogRootCapability, catalogDigestCapability}, rootProfile())
	job, _ := h.job("check", nil, r.id)
	if ref := startRoot(t, h, r, job); ref != nil {
		t.Fatalf("code_ref %v", ref)
	}
	if got := firstStartRefs(t, h); len(got) != 0 {
		t.Fatalf("first starts %v", got)
	}
}

// localCatalog sets up a Local catalog job on runner r, owned and ready to take reports, and returns a function that
// sends the report of one more tick (each call a distinct minute) with the given run_as.
func localCatalog(t *testing.T, h *scriptHarness, r *longRunner) (report func(runAs string, status ledger.Status) (int, map[string]json.RawMessage), job, rev uuid.UUID) {
	t.Helper()
	draft := h.settings
	draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.Schedule, draft.Timezone, draft.OfflineTTLSeconds, draft.Reason =
		"test", "local-check", "local", []uuid.UUID{r.id}, "* * * * *", "UTC", ptr(3600), "local catalog"
	res, _ := h.call("create_job", uuid.Nil, uuid.Nil, "", draft, 200)
	job, rev = res.ID, *res.Revision
	h.approveAndPublish(job, rev)
	sync := func(holdings []localHolding) []map[string]json.RawMessage {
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
	var digest string
	_ = json.Unmarshal(grants[0]["digest"], &digest)
	sync([]localHolding{{Job: job, Revision: rev, Digest: digest, Status: "active"}})
	h.exec(`UPDATE cronhub.schedule_assignments SET effective_from=now()-interval '10 minutes' WHERE job_id=$1 AND stopped_at IS NULL`, job)
	var base time.Time
	h.scalar(`SELECT date_trunc('minute',clock_timestamp())`, &base)
	n := 0
	return func(runAs string, status ledger.Status) (int, map[string]json.RawMessage) {
		n++
		tick := base.Add(-time.Duration(n) * time.Minute)
		started := tick.Add(time.Second)
		m := r.base()
		m.Job, m.Revision, m.Event, m.ScheduledFor, m.StartedAt, m.FinishedAt, m.Status, m.RunAs = job, rev, uuid.New(), &tick, &started, &started, "succeeded", runAs
		if status != "" {
			m.Status = status
		}
		return r.send("local_report", m)
	}, job, rev
}

func localCaps(extra ...string) []string {
	return append(slices.Clone(scriptCaps), extra...)
}

// A Local start is root when the report says root OR the catalog marks the entry at report time (owner decision
// 2026-12-25). The report closes the gap of a mark that disappeared; a report that says catalog never hides a start the
// catalog still marks, and that disagreement is audited.
func TestLocalReportRunAsIsORedWithTheCatalogMark(t *testing.T) {
	h := newScriptHarness(t)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	caps := localCaps(catalogRootCapability, localRunAsCapability)
	r := h.scriptRunner("local", scriptCaps, scriptProfile(true, "backup"))
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestA}}, append(caps, catalogDigestCapability), scriptProfile(true, "backup"))
	report, _, _ := localCatalog(t, h, r)
	refs := func() []string {
		rows, err := h.db.Query(context.Background(), `SELECT code_ref FROM cronhub.root_first_starts WHERE runner_id=$1 ORDER BY code_ref`, r.id)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}
	last := func() map[string]any {
		e := auditFor(h.longRunHarness, "cronhub.machine_local_report")
		return e[len(e)-1].Changes
	}
	mismatches := func() []map[string]any {
		var out []map[string]any
		for _, e := range auditFor(h.longRunHarness, "cronhub.machine_local_run_as_mismatch") {
			out = append(out, e.Changes)
		}
		return out
	}

	// The catalog marks the entry but the report says catalog: still a root start, with the disagreement audited.
	if code, body := report("catalog", ""); code != 200 {
		t.Fatalf("report: %d %v", code, body)
	}
	if got := refs(); !slices.Equal(got, []string{digestCodeRef(digestA)}) || last()["run_as"] != runAsRoot || last()["code_ref"] != digestCodeRef(digestA) {
		t.Fatalf("a marked entry reported as catalog: %v %v", got, last())
	}
	if m := mismatches(); len(m) != 1 || m[0]["run_as"] != runAsCatalog || m[0]["catalog_root"] != true || m[0]["job_id"] == nil {
		t.Fatalf("disagreement audit %v", m)
	}
	// Both agree: root, no disagreement.
	if code, body := report("root", ""); code != 200 || len(mismatches()) != 1 || last()["run_as"] != runAsRoot {
		t.Fatalf("agreement: %d %v %v", code, body, last())
	}

	// The mark disappeared between the start and the report: the report still says root, so the run is recorded.
	beatCatalog(t, r, tasksOf(systemCheck), caps, scriptProfile(true, "backup"))
	if code, body := report("root", ""); code != 200 {
		t.Fatalf("report: %d %v", code, body)
	}
	if got := refs(); !slices.Equal(got, []string{systemCheckCodeRef, digestCodeRef(digestA)}) || last()["code_ref"] != systemCheckCodeRef {
		t.Fatalf("a root run with no mark at report time: %v %v", got, last())
	}
	// Neither says root: not a root start, and no disagreement to record.
	if code, body := report("catalog", ""); code != 200 || len(refs()) != 2 || last()["run_as"] != nil || len(mismatches()) != 1 {
		t.Fatalf("non-root: %d %v %v %v", code, body, refs(), last())
	}
	// Without run_as only the catalog speaks, as before: no mark, nothing; mark back, root.
	if code, body := report("", ""); code != 200 || len(refs()) != 2 || last()["run_as"] != nil {
		t.Fatalf("fallback: %d %v %v", code, body, last())
	}
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true}}, caps, scriptProfile(true, "backup"))
	if code, body := report("", ""); code != 200 || last()["run_as"] != runAsRoot || len(mismatches()) != 1 {
		t.Fatalf("fallback with a mark: %d %v %v", code, body, last())
	}
}

// run_as from a runner that did not advertise local_run_as/1 is ignored (it is not even part of the fingerprint): the
// catalog decides, as before.
func TestLocalReportRunAsWithoutTheCapabilityIsIgnored(t *testing.T) {
	h := newScriptHarness(t)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	r := h.scriptRunner("local", scriptCaps, scriptProfile(true, "backup"))
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true}}, localCaps(catalogRootCapability), scriptProfile(true, "backup"))
	report, _, _ := localCatalog(t, h, r)
	// Marked root, the report claims "catalog": ignored (no capability), the mark decides, and there is nothing to
	// disagree with.
	if code, body := report("catalog", ""); code != 200 || len(auditFor(h.longRunHarness, "cronhub.machine_local_run_as_mismatch")) != 0 {
		t.Fatalf("report: %d %v", code, body)
	}
	if a := h.p.deps.Audit.(*testControlAudit).last(); a.Changes["run_as"] != runAsRoot || a.Changes["code_ref"] != systemCheckCodeRef {
		t.Fatalf("audit %v", a.Changes)
	}
	// Not marked, the report claims "root": ignored.
	beatCatalog(t, r, tasksOf(systemCheck), localCaps(catalogRootCapability), scriptProfile(true, "backup"))
	var before int
	h.scalar(`SELECT count(*) FROM cronhub.root_first_starts`, &before)
	if code, body := report("root", ""); code != 200 {
		t.Fatalf("report: %d %v", code, body)
	}
	var after int
	h.scalar(`SELECT count(*) FROM cronhub.root_first_starts`, &after)
	if before != after || h.p.deps.Audit.(*testControlAudit).last().Changes["run_as"] != nil {
		t.Fatalf("an unauthorised run_as was believed: %d -> %d", before, after)
	}
}

func TestLocalReportRunAsIsValidatedAndNotPartOfTheFingerprint(t *testing.T) {
	h := newScriptHarness(t)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	r := h.scriptRunner("local", scriptCaps, scriptProfile(true, "backup"))
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true}}, localCaps(catalogRootCapability, localRunAsCapability), scriptProfile(true, "backup"))
	report, job, rev := localCatalog(t, h, r)
	if code, body := report("backup", ""); code != 422 || !bytes.Contains(body["errors"], []byte("/run_as")) || !bytes.Contains(body["errors"], []byte("not_in_enum")) {
		t.Fatalf("a foreign account: %d %v", code, body)
	}
	if code, body := report("root", "policy_denied"); code != 422 || !bytes.Contains(body["errors"], []byte("/run_as")) {
		t.Fatalf("run_as on a tick that did not start: %d %v", code, body)
	}
	// Another route does not take the member at all: the answer a server before the field gives, and the one the
	// runner steps down on.
	m := r.base()
	m.RunAs = runAsRoot
	if code, body := r.send("heartbeat", m); code != 422 || !bytes.Contains(body["errors"], []byte("unknown_field")) {
		t.Fatalf("run_as on a heartbeat: %d %v", code, body)
	}
	// The same event with and without run_as is one report: the second is a duplicate, not a conflict.
	tick := time.Now().UTC().Truncate(time.Minute).Add(-30 * time.Minute)
	started := tick.Add(time.Second)
	h.exec(`UPDATE cronhub.schedule_assignments SET effective_from=now()-interval '2 hours' WHERE job_id=$1 AND stopped_at IS NULL`, job)
	m = r.base()
	m.Job, m.Revision, m.Event, m.ScheduledFor, m.StartedAt, m.FinishedAt, m.Status, m.RunAs = job, rev, uuid.New(), &tick, &started, &started, "succeeded", runAsRoot
	if code, body := r.send("local_report", m); code != 200 || string(body["status"]) != `"recorded"` {
		t.Fatalf("first: %d %v", code, body)
	}
	m.RunAs = ""
	if code, body := r.send("local_report", m); code != 200 || string(body["status"]) != `"duplicate"` {
		t.Fatalf("replay without run_as: %d %v", code, body)
	}
}

// Two transactions of one runner that carry different digests of the same entry: the second must see the first's
// digested row, so exactly one is the silent baseline and the other alerts. The binding row serializes them (every
// machine request holds it from its gate to the commit, and recordRootCatalogStart takes it itself); the barrier is the
// database: B is released only once a backend is seen waiting on a lock, and A commits after that.
func TestCatalogDigestBaselineIsSerializedPerRunner(t *testing.T) {
	c := newCriticalFixture(t)
	entry := func(digest string) string {
		d := ""
		if digest != "" {
			d = `,"sha256":"` + digest + `"`
		}
		return `[{"task_id":"demo","task_version":"1","policy_id":"std","policy_version":"1","root":true` + d + `}]`
	}
	record := func(tx pgx.Tx, attempt uuid.UUID) error {
		return recordRootCatalogStart(c.t.Context(), tx, c.r.id, attempt, c.j.rev, c.now, "")
	}
	c.exec(`UPDATE cronhub.runner_bindings SET catalog=$2 WHERE runner_id=$1`, c.r.id, entry(""))
	bare := c.attempt(c.scope, c.j, c.r, "succeeded", c.at(-3*time.Second))
	if err := c.p.deps.Tx.WithTx(c.t.Context(), func(tx pgx.Tx) error { return record(tx, bare) }); err != nil {
		t.Fatal(err)
	}
	aAttempt := c.attempt(c.scope, c.j, c.r, "succeeded", c.at(-2*time.Second))
	bAttempt := c.attempt(c.scope, c.j, c.r, "succeeded", c.at(-time.Second))

	held, release := make(chan struct{}), make(chan struct{})
	errs := make(chan error, 2)
	go func() {
		errs <- c.p.deps.Tx.WithTx(c.t.Context(), func(tx pgx.Tx) error {
			if _, err := tx.Exec(c.t.Context(), `UPDATE cronhub.runner_bindings SET catalog=$2 WHERE runner_id=$1`, c.r.id, entry(digestA)); err != nil {
				return err
			}
			if err := record(tx, aAttempt); err != nil {
				return err
			}
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	go func() {
		errs <- c.p.deps.Tx.WithTx(c.t.Context(), func(tx pgx.Tx) error {
			if _, err := tx.Exec(c.t.Context(), `UPDATE cronhub.runner_bindings SET catalog=$2 WHERE runner_id=$1`, c.r.id, entry(digestB)); err != nil {
				return err
			}
			return record(tx, bAttempt)
		})
	}()
	ctx, cancel := context.WithTimeout(c.t.Context(), 30*time.Second)
	defer cancel()
	for waiting := 0; waiting == 0; {
		if err := c.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	close(release)
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	var silent, loud int
	if err := c.pool.QueryRow(c.t.Context(), `SELECT count(*) FILTER (WHERE attempt_id IS NULL), count(*) FILTER (WHERE attempt_id IS NOT NULL AND code_ref LIKE '%#sha256:%') FROM cronhub.root_first_starts WHERE runner_id=$1`, c.r.id).Scan(&silent, &loud); err != nil {
		t.Fatal(err)
	}
	if silent != 1 || loud != 1 {
		t.Fatalf("%d silent and %d alerting digested starts, want 1 and 1", silent, loud)
	}
}

// catalogRead returns GET /cronhub/catalog of the harness scope, decoded to raw members per item.
func catalogRead(t *testing.T, h *longRunHarness) []map[string]json.RawMessage {
	t.Helper()
	h.p.deps.Authz = &mockAuthz{}
	h.p.deps.Pages = pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))
	var handler http.HandlerFunc
	for _, spec := range listSpecs {
		if spec.path == "catalog" {
			handler = h.p.listHandler(spec)
		}
	}
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest(http.MethodGet, "/?"+url.Values{"scope_id": {h.scope.String()}}.Encode(), nil))
	if rec.Code != 200 {
		t.Fatalf("catalog: %d %s", rec.Code, rec.Body.String())
	}
	var page struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page.Items
}

// The catalog read (GET /cronhub/catalog) carries sha256 per entry only while the runner advertises catalog_digest/1
// now and the stored value has the digest shape; otherwise the member is absent (not null, not empty).
func TestCatalogReadCarriesTheDigestOnlyWithTheCapability(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("digest-read", longRunCapability)
	withCaps := []string{longRunCapability, catalogDigestCapability}
	other := taskRef{"other", "1", "standard", "1"}
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Digest: digestA}, {taskRef: other}}, withCaps, nil)
	digestOf := func(items []map[string]json.RawMessage, task string) (string, bool) {
		for _, it := range items {
			if string(it["task_id"]) == `"`+task+`"` {
				raw, ok := it["sha256"]
				return strings.Trim(string(raw), `"`), ok
			}
		}
		t.Fatalf("no catalog item %s in %v", task, items)
		return "", false
	}
	items := catalogRead(t, h)
	if got, ok := digestOf(items, systemCheck.TaskID); !ok || got != digestA {
		t.Fatalf("digest of the digested entry: %q present=%v", got, ok)
	}
	if got, ok := digestOf(items, other.TaskID); ok {
		t.Fatalf("an entry the runner did not digest carries sha256 %q", got)
	}
	// The runner steps down (heartbeat without the capability): the digest is gone from the read.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Digest: digestA}}, []string{longRunCapability}, nil)
	if got, ok := digestOf(catalogRead(t, h), systemCheck.TaskID); ok {
		t.Fatalf("sha256 %q read without catalog_digest/1", got)
	}
	// A well-formed digest stored next to capabilities without catalog_digest/1 (the heartbeat never writes this) is not served.
	h.exec(`UPDATE cronhub.runner_bindings SET capabilities=$2, catalog=$3::jsonb WHERE runner_id=$1`, r.id, []string{longRunCapability},
		`[{"task_id":"system-check","task_version":"1","policy_id":"standard","policy_version":"1","sha256":"`+digestA+`"}]`)
	if got, ok := digestOf(catalogRead(t, h), systemCheck.TaskID); ok {
		t.Fatalf("sha256 %q served without catalog_digest/1 in the capabilities", got)
	}
	// A stored value of the wrong shape is never served, even with the capability: too short, too long, not hex,
	// uppercase, a non-hex character inside 64, and a trailing newline.
	for _, bad := range []string{"NOT-HEX", "abc", digestA + "a", strings.ToUpper(digestA), digestA[:63] + "g", digestA[:63] + "\n"} {
		blob, _ := json.Marshal([]map[string]string{{"task_id": "system-check", "task_version": "1", "policy_id": "standard", "policy_version": "1", "sha256": bad}})
		h.exec(`UPDATE cronhub.runner_bindings SET capabilities=$2, catalog=$3::jsonb WHERE runner_id=$1`, r.id, withCaps, string(blob))
		if got, ok := digestOf(catalogRead(t, h), systemCheck.TaskID); ok {
			t.Fatalf("malformed stored digest %q served as %q", bad, got)
		}
	}
}
