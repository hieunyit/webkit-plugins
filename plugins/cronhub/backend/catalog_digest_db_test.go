package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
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

	// The runner is upgraded: its digest makes a new key (a one-time incident per root entry), once.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestA}}, full, rootProfile())
	if ref := startRoot(t, h, r, job); ref != digestCodeRef(digestA) {
		t.Fatalf("code_ref with a digest %v", ref)
	}
	startRoot(t, h, r, job) // the same binary again: nothing new
	if got := firstStartRefs(t, h); !slices.Equal(got, []string{systemCheckCodeRef, digestCodeRef(digestA)}) {
		t.Fatalf("first starts %v", got)
	}
	if n := rootNewDigestCount(t, h); n != 2 {
		t.Fatalf("%d incidents after the first digest", n)
	}

	// The executable changed under the same task and policy versions: new code to the center.
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true, Digest: digestB}}, full, rootProfile())
	if ref := startRoot(t, h, r, job); ref != digestCodeRef(digestB) {
		t.Fatalf("code_ref after the binary changed %v", ref)
	}
	if got := firstStartRefs(t, h); len(got) != 3 || !slices.Contains(got, digestCodeRef(digestB)) {
		t.Fatalf("first starts %v", got)
	}
	if n := rootNewDigestCount(t, h); n != 3 {
		t.Fatalf("a changed binary opened %d incidents in all, want 3", n)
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
	if n := rootNewDigestCount(t, h); n != 3 {
		t.Fatalf("%d incidents after a step down", n)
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

// The report decides root for a Local start when it carries run_as and the runner advertises local_run_as/1: it
// overrides the catalog mark in both directions, so a mark that is gone at report time no longer hides a root run.
func TestLocalReportRunAsOverridesTheCatalogMark(t *testing.T) {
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
	audit := func() map[string]any { return h.p.deps.Audit.(*testControlAudit).last().Changes }

	// The catalog marks the entry as root but the run was not: the report wins, nothing is recorded.
	if code, body := report("catalog", ""); code != 200 {
		t.Fatalf("report: %d %v", code, body)
	}
	if got := refs(); len(got) != 0 || audit()["run_as"] != nil || audit()["code_ref"] != nil {
		t.Fatalf("a non-root run was recorded as root: %v %v", got, audit())
	}
	// The report says root: recorded with the reference (and digest) of the entry.
	if code, body := report("root", ""); code != 200 {
		t.Fatalf("report: %d %v", code, body)
	}
	if got := refs(); !slices.Equal(got, []string{digestCodeRef(digestA)}) || audit()["run_as"] != runAsRoot || audit()["code_ref"] != digestCodeRef(digestA) {
		t.Fatalf("root run: %v %v", got, audit())
	}

	// The catalog no longer marks the entry (the mark disappeared between the start and the report): the report still
	// says root, so the run is recorded. This is the gap the field closes.
	beatCatalog(t, r, tasksOf(systemCheck), caps, scriptProfile(true, "backup"))
	if code, body := report("root", ""); code != 200 {
		t.Fatalf("report: %d %v", code, body)
	}
	if got := refs(); !slices.Equal(got, []string{systemCheckCodeRef, digestCodeRef(digestA)}) || audit()["code_ref"] != systemCheckCodeRef {
		t.Fatalf("a root run with no mark at report time: %v %v", got, audit())
	}
	// Without run_as the old behaviour holds: the catalog (no mark now) decides, so nothing new is recorded.
	if code, body := report("", ""); code != 200 {
		t.Fatalf("report: %d %v", code, body)
	}
	if got := refs(); len(got) != 2 || audit()["run_as"] != nil {
		t.Fatalf("fallback: %v %v", got, audit())
	}
	// ...and with the mark back, the report without run_as is root again (today's behaviour).
	beatCatalog(t, r, []heartbeatTask{{taskRef: systemCheck, Root: true}}, caps, scriptProfile(true, "backup"))
	if code, body := report("", ""); code != 200 || audit()["run_as"] != runAsRoot {
		t.Fatalf("fallback with a mark: %d %v %v", code, body, audit())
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
	// Marked root, the report claims "catalog": ignored, the mark decides.
	if code, body := report("catalog", ""); code != 200 {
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
