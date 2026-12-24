package backend

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/calendar"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/webkit/go/platform/validate"
)

// Per-job memory_max (docs/architecture/runner-privilege.md 2.1, Q5): validation, inheritance, the claim and Local grant
// payload, the capability gate for older runners and the snapshot digest.

func memoryOf(n int64) memoryField { return memoryField{Set: true, Bytes: &n} }

var memoryNull = memoryField{Set: true}

var memoryCaps = append(slices.Clone(scriptCaps), memoryMaxCapability)

func (h *scriptHarness) revisionMemory(rev uuid.UUID) *int64 {
	h.t.Helper()
	var m *int64
	h.scalar(`SELECT memory_max FROM cronhub.job_revisions WHERE id=$1`, &m, rev)
	return m
}

func TestMemoryFieldJSON(t *testing.T) {
	type body struct {
		changeRequest
	}
	for _, tc := range []struct {
		in    string
		set   bool
		value *int64
		bad   bool
	}{
		{`{"reason":"r"}`, false, nil, false},
		{`{"reason":"r","memory_max":null}`, true, nil, false},
		{`{"reason":"r","memory_max":4294967296}`, true, ptr(int64(4 << 30)), false},
		{`{"reason":"r","memory_max":"4G"}`, false, nil, true},
		{`{"reason":"r","memory_max":1.5}`, false, nil, true},
		{`{"reason":"r","memory_max":true}`, false, nil, true},
	} {
		var c changeRequest
		dec := json.NewDecoder(strings.NewReader(tc.in))
		dec.DisallowUnknownFields()
		err := dec.Decode(&c)
		if tc.bad != (err != nil) {
			t.Errorf("%s: err=%v", tc.in, err)
			continue
		}
		if err == nil && (c.MemoryMax.Set != tc.set || (c.MemoryMax.Bytes == nil) != (tc.value == nil) || (tc.value != nil && *c.MemoryMax.Bytes != *tc.value)) {
			t.Errorf("%s: %+v", tc.in, c.MemoryMax)
		}
	}
	// Absent stays absent when written back (the idempotency fingerprint), null stays null.
	raw, _ := json.Marshal(changeRequest{Reason: "r"})
	if strings.Contains(string(raw), "memory_max") {
		t.Errorf("absent member written: %s", raw)
	}
	raw, _ = json.Marshal(changeRequest{Reason: "r", MemoryMax: memoryNull})
	if !strings.Contains(string(raw), `"memory_max":null`) {
		t.Errorf("null member lost: %s", raw)
	}
	// The tag validator must not trip over the custom type.
	if errs := validate.Fields(&changeRequest{Reason: "r", MemoryMax: memoryOf(1 << 30)}); len(errs) > 0 {
		t.Errorf("validate: %v", errs)
	}
	_ = body{}
}

// The literal is the one the runner's TestLocalScriptDigestCoversMemoryMax expects: both sides compute it from their own
// format string, so a drift on either side fails a test.
func TestLocalScriptDigestCoversMemoryMax(t *testing.T) {
	job, rev, ver := uuid.MustParse("11111111-1111-1111-1111-111111111111"), uuid.MustParse("22222222-2222-2222-2222-222222222222"), uuid.MustParse("33333333-3333-3333-3333-333333333333")
	d := scriptDelivery{VersionID: ver, SHA256: "ab", Interpreter: "bash", RunAs: "backup", Arguments: map[string]any{}}
	without := localScriptDigest(job, rev, "* * * * *", "UTC", d, "p", "1", 600, 7200, "skip", 1)
	d.MemoryMax = ptr(int64(512 << 20))
	with := localScriptDigest(job, rev, "* * * * *", "UTC", d, "p", "1", 600, 7200, "skip", 1)
	literal := fmt.Sprintf("cronhub-local-snapshot/2\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=* * * * *\ntimezone=UTC\nscript=%s@sha256:ab\ninterpreter=bash\nrun_as=backup\narguments={}\npolicy=p@1\nttl=600\nmax_run=7200\nmemory_max=536870912\n",
		job, rev, calendar.Dialect, calendar.RulesVersion, ver)
	sum := sha256.Sum256([]byte(literal))
	if with != hex.EncodeToString(sum[:]) || with == without {
		t.Fatalf("with %s, without %s", with, without)
	}
	const runnerLiteral = "81eb781b962e43bd10aaa7a561ba33c37ceca2ca4910624a2b63010fda8b08fa"
	if with != runnerLiteral {
		t.Fatalf("the runner expects %s, the center computes %s", runnerLiteral, with)
	}
	// A different limit is a different grant; a snapshot without a limit keeps its old digest.
	d.MemoryMax = ptr(int64(1 << 30))
	if localScriptDigest(job, rev, "* * * * *", "UTC", d, "p", "1", 600, 7200, "skip", 1) == with {
		t.Fatal("the digest does not cover memory_max")
	}
	if without != "b9a28553575af15f6efea5dda9414bcaacc2a9f45d8fcd7a0655f8872f2b581a" {
		t.Fatalf("the digest of a snapshot without memory_max changed: %s", without)
	}
}

// Format 4 (an overlap policy other than skip) with a limit: the line comes after the policy pair. The literal is the one
// of the runner's TestLocalScriptDigestFormat4CoversMemoryMax.
func TestLocalScriptDigestFormat4CoversMemoryMax(t *testing.T) {
	job, rev, ver := uuid.MustParse("11111111-1111-1111-1111-111111111111"), uuid.MustParse("22222222-2222-2222-2222-222222222222"), uuid.MustParse("33333333-3333-3333-3333-333333333333")
	d := scriptDelivery{VersionID: ver, SHA256: "ab", Interpreter: "bash", RunAs: "backup", Arguments: map[string]any{}, MemoryMax: ptr(int64(512 << 20))}
	got := localScriptDigest(job, rev, "* * * * *", "UTC", d, "p", "1", 600, 7200, "parallel", 4)
	literal := fmt.Sprintf("cronhub-local-snapshot/4\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=* * * * *\ntimezone=UTC\nscript=%s@sha256:ab\ninterpreter=bash\nrun_as=backup\narguments={}\npolicy=p@1\nttl=600\nmax_run=7200\nconcurrency=parallel\nmax_parallel=4\nmemory_max=536870912\n",
		job, rev, calendar.Dialect, calendar.RulesVersion, ver)
	sum := sha256.Sum256([]byte(literal))
	if got != hex.EncodeToString(sum[:]) {
		t.Fatalf("format 4 literal differs: %s", got)
	}
	if got != "ad8570efe4a31b4d54cd976c16efdc09e1a3a0ca37ef981fe5d216ce3b9f8c69" {
		t.Fatalf("the runner expects ad8570efe4a31b4d54cd976c16efdc09e1a3a0ca37ef981fe5d216ce3b9f8c69, the center computes %s", got)
	}
}

func TestMemoryMaxRevisionRules(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("mem", "bash", "echo mem\n", nil)
	capable := h.scriptRunner("capable", memoryCaps, scriptProfile(false, "backup"))
	older := h.scriptRunner("older", scriptCaps, scriptProfile(false, "backup"))
	write := func(d changeRequest, want int) map[string]any {
		t.Helper()
		return h.must("create_job", nil, "", d, want)
	}
	draft := func(slug string, m memoryField, targets ...uuid.UUID) changeRequest {
		d := h.scriptDraft(slug, governance.Manual, s.version, "backup", nil, targets...)
		d.MemoryMax = m
		return d
	}

	// Bounds: 64 MiB to 1 TiB, inclusive.
	for _, bad := range []int64{0, -1, minMemoryMax - 1, maxMemoryMax + 1} {
		if p := pointers(write(draft("bad", memoryOf(bad), capable.id), 422)); !slices.Equal(p, []string{"/memory_max"}) {
			t.Errorf("%d: %v", bad, p)
		}
	}
	for i, ok := range []int64{minMemoryMax, 4 << 30, maxMemoryMax} {
		out := write(draft(fmt.Sprintf("ok-%d", i), memoryOf(ok), capable.id), 200)
		if got := h.revisionMemory(uuid.MustParse(out["revision_id"].(string))); got == nil || *got != ok {
			t.Errorf("stored %v, want %d", got, ok)
		}
	}
	// No value, and null: the machine default (NULL).
	for i, m := range []memoryField{{}, memoryNull} {
		out := write(draft(fmt.Sprintf("none-%d", i), m, capable.id), 200)
		if got := h.revisionMemory(uuid.MustParse(out["revision_id"].(string))); got != nil {
			t.Errorf("stored %v, want NULL", *got)
		}
	}
	// A catalog revision takes none.
	cat := h.settings
	cat.Env, cat.Slug, cat.Mode, cat.TargetIDs, cat.Reason, cat.MemoryMax = "test", "catalog", "manual", []uuid.UUID{capable.id}, "catalog", memoryOf(1<<30)
	if p := pointers(write(cat, 422)); !slices.Equal(p, []string{"/memory_max"}) {
		t.Errorf("catalog revision: %v", p)
	}
	// The database says the same on its own.
	if _, err := h.db.Exec(t.Context(), `UPDATE cronhub.job_revisions SET memory_max=1 WHERE id=(SELECT id FROM cronhub.job_revisions LIMIT 1)`); err == nil {
		t.Error("the CHECK accepted 1 byte")
	}
	if _, err := h.db.Exec(t.Context(), `UPDATE cronhub.job_revisions SET memory_max=1073741824 WHERE task_kind='catalog'`); err != nil {
		t.Errorf("no catalog row exists, the update must be a no-op: %v", err)
	}

	// A runner without memory_max/1 cannot be a target of a revision that carries one: 422 on /memory_max, and none for
	// a revision that has no limit.
	body := write(draft("older", memoryOf(1<<30), older.id), 422)
	if p := pointers(body); !slices.Equal(p, []string{"/memory_max"}) {
		t.Fatalf("older runner: %v", body)
	}
	write(draft("older-none", memoryField{}, older.id), 200)
	if msg := fmt.Sprint(body["errors"]); !strings.Contains(msg, "null") {
		t.Fatalf("the message must say how to clear the limit: %s", msg)
	}
}

func TestMemoryMaxIsInheritedAndKeptByRollback(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("mem", "bash", "echo mem\n", nil)
	r := h.scriptRunner("capable", memoryCaps, scriptProfile(false, "backup"))
	d := h.scriptDraft("inherit", governance.Manual, s.version, "backup", nil, r.id)
	d.MemoryMax = memoryOf(2 << 30)
	out := h.must("create_job", nil, "", d, 200)
	job, first := uuid.MustParse(out["id"].(string)), uuid.MustParse(out["revision_id"].(string))
	h.approveAndPublish(job, first)

	revise := func(m memoryField) uuid.UUID {
		t.Helper()
		b := h.scriptDraft("", governance.Manual, s.version, "backup", nil, r.id)
		b.Slug, b.MemoryMax, b.Reason = "", m, "revise"
		out := h.must("revise", map[string]string{"id": job.String()}, h.version("jobs", job), b, 200)
		return uuid.MustParse(out["revision_id"].(string))
	}
	// An older client that does not know the field keeps the latest revision's value.
	kept := revise(memoryField{})
	if got := h.revisionMemory(kept); got == nil || *got != 2<<30 {
		t.Fatalf("inherited %v, want 2 GiB", got)
	}
	// An explicit value replaces it, null clears it, and the next unnamed revise keeps the cleared state.
	changed := revise(memoryOf(512 << 20))
	if got := h.revisionMemory(changed); got == nil || *got != 512<<20 {
		t.Fatalf("explicit %v", got)
	}
	cleared := revise(memoryNull)
	if got := h.revisionMemory(cleared); got != nil {
		t.Fatalf("null left %d", *got)
	}
	if got := h.revisionMemory(revise(memoryField{})); got != nil {
		t.Fatalf("an unnamed revise of a cleared limit set %d", *got)
	}
	// Approval and publication check the stored value; the request body cannot change it.
	h.approveAndPublish(job, changed)
	if got := h.revisionMemory(changed); got == nil || *got != 512<<20 {
		t.Fatalf("publish changed the stored limit: %v", got)
	}
	// A rollback re-submits the source revision's limit.
	h.actor.ID = uuid.New()
	back := h.must("rollback", map[string]string{"id": job.String(), "revision": first.String()}, h.version("jobs", job), map[string]any{"reason": "back"}, 200)
	if got := h.revisionMemory(uuid.MustParse(back["revision_id"].(string))); got == nil || *got != 2<<30 {
		t.Fatalf("rollback kept %v, want 2 GiB", got)
	}
	// The read of a revision shows it, null included.
	var raw []byte
	if err := h.db.QueryRow(t.Context(), jobRevisionDetail, h.scope, job, changed).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var rev map[string]any
	_ = json.Unmarshal(raw, &rev)
	if rev["memory_max"] != float64(512<<20) {
		t.Fatalf("revision read: %v", rev["memory_max"])
	}
	if err := h.db.QueryRow(t.Context(), jobRevisionDetail, h.scope, job, cleared).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	rev = nil
	_ = json.Unmarshal(raw, &rev)
	if v, ok := rev["memory_max"]; !ok || v != nil {
		t.Fatalf("a revision without a limit must read memory_max null: %v %v", v, ok)
	}
}

func TestMemoryMaxInTheClaimAndTheCapabilityGate(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("mem", "bash", "echo mem\n", nil)
	r := h.scriptRunner("capable", memoryCaps, scriptProfile(false, "backup"))
	plain := h.scriptRunner("plain", scriptCaps, scriptProfile(false, "backup"))

	// A job with a limit: the claim of a memory_max/1 runner carries it.
	d := h.scriptDraft("limited", governance.Manual, s.version, "backup", nil, r.id)
	d.MemoryMax = memoryOf(3 << 30)
	out := h.must("create_job", nil, "", d, 200)
	job := uuid.MustParse(out["id"].(string))
	h.approveAndPublish(job, uuid.MustParse(out["revision_id"].(string)))
	h.run(job)
	offered, claim := r.claim()
	if offered == nil {
		t.Fatal("the attempt was not offered to the memory_max/1 runner")
	}
	if got := string(claim["memory_max"]); got != "3221225472" {
		t.Fatalf("claim memory_max %q", got)
	}

	// A job without one: the claim keeps exactly the older shape, which is what an older runner decodes.
	plainJob, _ := h.scriptJob("unlimited", governance.Manual, s.version, "backup", nil, plain.id, r.id)
	h.run(plainJob)
	if _, c := plain.claim(); c != nil {
		if _, has := c["memory_max"]; has {
			t.Fatalf("a claim without a limit carries memory_max: %v", keysOf(c))
		}
	} else {
		t.Fatal("an older runner must still get a job without a limit")
	}

	// A runner that drops memory_max/1 after the revision was written is not offered it, whatever its other
	// capabilities say, and a new run of the job is refused as a stored-revision conflict.
	d2 := h.scriptDraft("limited-2", governance.Manual, s.version, "backup", nil, r.id)
	d2.MemoryMax = memoryOf(1 << 30)
	out2 := h.must("create_job", nil, "", d2, 200)
	job2 := uuid.MustParse(out2["id"].(string))
	h.approveAndPublish(job2, uuid.MustParse(out2["revision_id"].(string)))
	h.run(job2)
	r.cap = scriptCaps
	h.beat(r, scriptProfile(false, "backup"))
	if offered, _ := r.claim(); offered != nil {
		t.Fatal("a runner without memory_max/1 was offered a revision with a limit")
	}
	h.call("run", job2, uuid.Nil, h.version("jobs", job2), changeRequest{Reason: "run"}, 409)
}

func TestMemoryMaxInTheLocalGrant(t *testing.T) {
	h := newScriptHarness(t)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	s := h.script("local", "bash", "echo local\n", nil)
	r := h.scriptRunner("local", memoryCaps, scriptProfile(false, "backup"))
	d := h.scriptDraft("local-mem", governance.Local, s.version, "backup", nil, r.id)
	d.Schedule, d.Timezone, d.OfflineTTLSeconds, d.MemoryMax = "* * * * *", "UTC", ptr(3600), memoryOf(1<<30)
	out := h.must("create_job", nil, "", d, 200)
	job, rev := uuid.MustParse(out["id"].(string)), uuid.MustParse(out["revision_id"].(string))
	h.approveAndPublish(job, rev)

	sync := func() []map[string]json.RawMessage {
		t.Helper()
		code, body := r.send("local_sync", r.base())
		if code != 200 {
			t.Fatalf("sync: %d %v", code, body)
		}
		var grants []map[string]json.RawMessage
		_ = json.Unmarshal(body["grants"], &grants)
		return grants
	}
	grants := sync()
	if len(grants) != 1 || string(grants[0]["memory_max"]) != "1073741824" {
		t.Fatalf("grant: %v", grants)
	}
	var digest string
	var ttl, maxRun int
	_ = json.Unmarshal(grants[0]["digest"], &digest)
	_ = json.Unmarshal(grants[0]["offline_ttl_seconds"], &ttl)
	_ = json.Unmarshal(grants[0]["max_run_seconds"], &maxRun)
	delivery := scriptDelivery{VersionID: s.version, SHA256: s.digest, Interpreter: "bash", RunAs: "backup", Arguments: map[string]any{}, MemoryMax: ptr(int64(1 << 30))}
	if want := localScriptDigest(job, rev, "* * * * *", "UTC", delivery, "standard", "1", ttl, maxRun, policySkip, 1); digest != want {
		t.Fatalf("grant digest %s, want %s", digest, want)
	}
	delivery.MemoryMax = ptr(int64(64 << 30))
	if localScriptDigest(job, rev, "* * * * *", "UTC", delivery, "standard", "1", ttl, maxRun, policySkip, 1) == digest {
		t.Fatal("a tampered limit must change the digest")
	}

	// Without memory_max/1 the runner gets no grant for this revision.
	r.cap = []string{managedScriptCapability, localCapability, longRunCapability}
	h.beat(r, scriptProfile(false, "backup"))
	if code, body := r.send("local_sync", r.base()); code != 200 || string(body["grants"]) != "[]" {
		t.Fatalf("older runner sync: %d %s", code, body["grants"])
	}
}
