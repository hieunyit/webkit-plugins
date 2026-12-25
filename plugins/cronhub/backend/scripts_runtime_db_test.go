package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// Managed scripts at run time (PR B6, docs/architecture/managed-scripts.md sections 4.3 and 6.3-6.7): script
// revisions end to end, the managed_script/1 gate, claim and grant fields, the machine fetch authorization, effective
// arguments, root first starts and revoke. Built on the long-run harness (database clock, fake machine credentials).

type scriptHarness struct{ *longRunHarness }

func (a *testControlAudit) last() module.AuditEntry {
	if len(a.entries) == 0 {
		return module.AuditEntry{}
	}
	return a.entries[len(a.entries)-1]
}

func newScriptHarness(t *testing.T) *scriptHarness {
	t.Helper()
	return &scriptHarness{newLongRunHarness(t)}
}

// do runs one admin write with explicit path values and returns the status and the decoded body.
func (h *scriptHarness) do(op string, path map[string]string, ifMatch string, body any, key ...uuid.UUID) (int, map[string]any) {
	h.t.Helper()
	var o operation
	for _, candidate := range operations {
		if candidate.op == op {
			o = candidate
		}
	}
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "/?scope_id="+h.scope.String(), bytes.NewReader(data)).WithContext(module.WithActor(context.Background(), h.actor))
	r.Header.Set("If-Match", ifMatch)
	k := uuid.New()
	if len(key) > 0 {
		k = key[0]
	}
	r.Header.Set("Idempotency-Key", k.String())
	r.Header.Set("Content-Type", "application/json")
	for name, v := range path {
		r.SetPathValue(name, v)
	}
	r = r.WithContext(context.WithValue(r.Context(), testReplayKey, true))
	w := httptest.NewRecorder()
	h.p.humanChange(o)(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (h *scriptHarness) must(op string, path map[string]string, ifMatch string, body any, want int) map[string]any {
	h.t.Helper()
	code, out := h.do(op, path, ifMatch, body)
	if code != want {
		h.t.Fatalf("%s: %d, want %d: %v", op, code, want, out)
	}
	return out
}

// pointers returns the errors[].pointer (and their field codes) of a 422.
func pointers(body map[string]any) []string {
	var out []string
	errs, _ := body["errors"].([]any)
	for _, e := range errs {
		m, _ := e.(map[string]any)
		p, _ := m["pointer"].(string)
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func fieldCode(body map[string]any, pointer string) string {
	errs, _ := body["errors"].([]any)
	for _, e := range errs {
		m, _ := e.(map[string]any)
		if m["pointer"] == pointer {
			c, _ := m["code"].(string)
			return c
		}
	}
	return ""
}

type testScript struct {
	id, version uuid.UUID
	digest      string
}

// script creates a script (version 1) with the given content and contract.
func (h *scriptHarness) script(slug, interpreter, content string, params []map[string]any) testScript {
	h.t.Helper()
	body := map[string]any{"slug": slug, "name": slug, "interpreter": interpreter, "content": content, "reason": "new script"}
	if params != nil {
		body["parameters"] = params
	}
	out := h.must("create_script", nil, "", body, 200)
	id := uuid.MustParse(out["id"].(string))
	v := uuid.MustParse(out["script_version_id"].(string))
	return testScript{id: id, version: v, digest: out["sha256"].(string)}
}

// nextVersion adds a version with new content to the script.
func (h *scriptHarness) nextVersion(s testScript, ifMatch, content string, params []map[string]any) testScript {
	h.t.Helper()
	body := map[string]any{"interpreter": "bash", "content": content, "reason": "next"}
	if params != nil {
		body["parameters"] = params
	}
	out := h.must("add_script_version", map[string]string{"id": s.id.String()}, ifMatch, body, 200)
	return testScript{id: s.id, version: uuid.MustParse(out["script_version_id"].(string)), digest: out["sha256"].(string)}
}

func (h *scriptHarness) revoke(s testScript, number int) {
	h.t.Helper()
	h.must("revoke_script_version", map[string]string{"id": s.id.String(), "version": strconv.Itoa(number)}, "", map[string]any{"reason": "known bad"}, 200)
}

// scriptRunner binds a runner and sends a heartbeat with capabilities and a profile.
func (h *scriptHarness) scriptRunner(name string, caps []string, profile *runnerProfile) *longRunner {
	h.t.Helper()
	r := h.bind(name, caps...)
	h.beat(r, profile)
	return r
}

func (h *scriptHarness) beat(r *longRunner, profile *runnerProfile) {
	h.t.Helper()
	m := r.base()
	m.Tasks = tasksOf(taskRef{"system-check", "1", "standard", "1"})
	m.Capabilities = r.cap
	m.Profile = profile
	if code, body := r.send("heartbeat", m); code != 204 {
		h.t.Fatalf("heartbeat: %d %v", code, body)
	}
}

func scriptProfile(root bool, accounts ...string) *runnerProfile {
	return &runnerProfile{Accounts: accounts, Root: &root, Interpreters: []string{"bash", "sh"}}
}

var scriptCaps = []string{managedScriptCapability, longRunCapability, slotsCapability, localCapability}

func rawArgs(values map[string]any) map[string]json.RawMessage {
	if values == nil {
		return nil
	}
	out := map[string]json.RawMessage{}
	for k, v := range values {
		data, _ := json.Marshal(v)
		out[k] = data
	}
	return out
}

// scriptDraft is the body of a script revision of a new job.
func (h *scriptHarness) scriptDraft(slug string, mode governance.Mode, version uuid.UUID, runAs string, args map[string]any, targets ...uuid.UUID) changeRequest {
	return changeRequest{Env: "test", Slug: slug, Mode: mode, TargetIDs: targets, PolicyID: "standard", PolicyVersion: "1",
		TaskKind: taskKindScript, ScriptVersionID: &version, RunAs: runAs, Arguments: rawArgs(args), Reason: "script job"}
}

// scriptJob creates, approves (as another user) and publishes a script job.
func (h *scriptHarness) scriptJob(slug string, mode governance.Mode, version uuid.UUID, runAs string, args map[string]any, targets ...uuid.UUID) (uuid.UUID, uuid.UUID) {
	h.t.Helper()
	d := h.scriptDraft(slug, mode, version, runAs, args, targets...)
	if mode == governance.Central {
		d.Schedule, d.Timezone = "* * * * *", "UTC"
	}
	if mode == governance.Local {
		d.Schedule, d.Timezone, d.OfflineTTLSeconds = "* * * * *", "UTC", ptr(3600)
	}
	out := h.must("create_job", nil, "", d, 200)
	job, rev := uuid.MustParse(out["id"].(string)), uuid.MustParse(out["revision_id"].(string))
	h.approveAndPublish(job, rev)
	return job, rev
}

// runWith requests a Manual run with arguments and returns the status and body.
func (h *scriptHarness) runWith(job uuid.UUID, args map[string]any, key ...uuid.UUID) (int, map[string]any) {
	h.t.Helper()
	return h.do("run", map[string]string{"id": job.String()}, h.version("jobs", job), changeRequest{Reason: "run", Arguments: rawArgs(args)}, key...)
}

func keysOf(body map[string]json.RawMessage) []string {
	var out []string
	for k := range body {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

var backupParams = []map[string]any{
	{"name": "target", "type": "string", "required": true, "manual": true, "pattern": "[a-z/]+"},
	{"name": "keep", "type": "integer", "required": false, "manual": false, "min": 1, "max": 30, "default": 7},
	{"name": "mode", "type": "enum", "required": true, "manual": true, "values": []string{"full", "incremental"}, "default": "full"},
	{"name": "verbose", "type": "boolean", "required": false, "manual": true},
}

// Revision write: the script fields, the managed_script/1 gate, the profile checks, argument validation (with the
// root safe set), archived and revoked versions, and a successful write pinning the server's digest.
func TestScriptRevisionWriteRules(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("backup", "bash", "#!/bin/bash\necho \"$CRONHUB_PARAM_TARGET\"\n", backupParams)
	capable := h.scriptRunner("capable", scriptCaps, scriptProfile(true, "backup"))
	old := h.scriptRunner("old", []string{longRunCapability, slotsCapability}, nil)
	noInterp := h.scriptRunner("no-interp", scriptCaps, &runnerProfile{Accounts: []string{"backup"}, Interpreters: []string{"python3"}})
	write := func(d changeRequest, want int) map[string]any {
		t.Helper()
		return h.must("create_job", nil, "", d, want)
	}
	args := map[string]any{"target": "/var/db"}

	// Field shape.
	d := h.scriptDraft("shape", governance.Manual, s.version, "backup", args, capable.id)
	d.CatalogID, d.CatalogVersion = "system-check", "1"
	if p := pointers(write(d, 422)); !slices.Equal(p, []string{"/catalog_id", "/catalog_version"}) {
		t.Fatalf("catalog fields on a script revision: %v", p)
	}
	d = h.scriptDraft("shape", governance.Manual, s.version, "", args, capable.id)
	d.ScriptVersionID = nil
	if p := pointers(write(d, 422)); !slices.Equal(p, []string{"/run_as", "/script_version_id"}) {
		t.Fatalf("missing version and account: %v", p)
	}
	d = h.scriptDraft("shape", governance.Manual, s.version, "Bad Name", args, capable.id)
	if p := pointers(write(d, 422)); !slices.Equal(p, []string{"/run_as"}) {
		t.Fatalf("bad account name: %v", p)
	}
	cat := h.settings
	cat.Env, cat.Slug, cat.Mode, cat.TargetIDs, cat.RunAs, cat.Reason = "test", "catalog", "manual", []uuid.UUID{capable.id}, "backup", "catalog"
	if p := pointers(write(cat, 422)); !slices.Equal(p, []string{"/run_as"}) {
		t.Fatalf("run_as on a catalog revision: %v", p)
	}

	// Targets: an older runner, a missing interpreter, a missing account, root without the opt-in.
	if p := pointers(write(h.scriptDraft("old", governance.Manual, s.version, "backup", args, old.id), 422)); !slices.Equal(p, []string{"/target_ids/0"}) {
		t.Fatalf("older runner as target: %v", p)
	}
	if p := pointers(write(h.scriptDraft("interp", governance.Manual, s.version, "backup", args, noInterp.id), 422)); !slices.Equal(p, []string{"/script_version_id"}) {
		t.Fatalf("interpreter not offered: %v", p)
	}
	body := write(h.scriptDraft("acct", governance.Manual, s.version, "postgres", args, capable.id), 422)
	if p := pointers(body); !slices.Equal(p, []string{"/run_as"}) || fieldCode(body, "/run_as") != codeRunAsNotOffered {
		t.Fatalf("account not offered: %v", body)
	}
	noRoot := h.scriptRunner("no-root", scriptCaps, scriptProfile(false, "backup"))
	if p := pointers(write(h.scriptDraft("root", governance.Manual, s.version, "root", args, noRoot.id), 422)); !slices.Equal(p, []string{"/run_as"}) {
		t.Fatalf("root without the machine opt-in: %v", p)
	}

	// Arguments against the contract.
	bad := map[string]any{"target": "/var/db", "keep": 99, "nope": 1, "verbose": "yes"}
	if p := pointers(write(h.scriptDraft("args", governance.Manual, s.version, "backup", bad, capable.id), 422)); !slices.Equal(p, []string{"/arguments/keep", "/arguments/nope", "/arguments/verbose"}) {
		t.Fatalf("argument errors: %v", p)
	}
	// A scheduled job needs every required value; a Manual job may leave a manual parameter to the run.
	central := h.scriptDraft("central", governance.Central, s.version, "backup", nil, capable.id)
	central.Schedule, central.Timezone = "* * * * *", "UTC"
	if p := pointers(write(central, 422)); !slices.Equal(p, []string{"/arguments/target"}) {
		t.Fatalf("required value of a scheduled job: %v", p)
	}
	// Root: every string the script receives is inside the fixed safe set, even when the pattern allows more.
	spaced := h.script("spaced", "bash", "echo \"$CRONHUB_PARAM_PATH\"\n", []map[string]any{{"name": "path", "type": "string", "required": true, "manual": false, "pattern": ".+"}})
	if p := pointers(write(h.scriptDraft("root-args", governance.Manual, spaced.version, "root", map[string]any{"path": "/var/my db"}, capable.id), 422)); !slices.Equal(p, []string{"/arguments/path"}) {
		t.Fatalf("root string outside the safe set: %v", p)
	}
	// A value that looks like a secret is refused, root or not.
	if body := write(h.scriptDraft("secret", governance.Manual, spaced.version, "backup", map[string]any{"path": "Bearer abcdefghijklmnopqrstuvwxyz0123456789"}, capable.id), 422); fieldCode(body, "/arguments/path") != codeScriptSecret {
		t.Fatalf("secret argument: %v", body)
	}

	// A version of another scope is not found.
	other := uuid.New()
	h.exec(`INSERT INTO cronhub.scripts(id,scope_id,slug,name,created_by,created_at,create_reason) VALUES($1,$2,'foreign','foreign',$3,now(),'x')`, other, uuid.New(), uuid.New())
	foreign := uuid.New()
	h.exec(`INSERT INTO cronhub.script_versions(id,script_id,version_number,content,sha256,interpreter,created_by,created_at,reason) VALUES($1,$2,1,'echo x'::bytea,sha256('echo x'::bytea),'bash',$3,now(),'x')`, foreign, other, uuid.New())
	if p := pointers(write(h.scriptDraft("foreign", governance.Manual, foreign, "backup", nil, capable.id), 422)); !slices.Equal(p, []string{"/script_version_id"}) {
		t.Fatalf("foreign version: %v", p)
	}

	// Success: the server pins its own digest and stores the canonical arguments.
	out := write(h.scriptDraft("ok", governance.Manual, s.version, "backup", map[string]any{"target": "/var/db", "keep": 3}, capable.id), 200)
	rev := uuid.MustParse(out["revision_id"].(string))
	var kind string
	h.scalar(`SELECT task_kind||'|'||run_as||'|'||encode(script_digest,'hex')||'|'||arguments::text FROM cronhub.job_revisions WHERE id=$1`, &kind, rev)
	if kind != "script|backup|"+s.digest+`|{"keep": 3, "target": "/var/db"}` {
		t.Fatalf("stored revision: %s", kind)
	}
	if a := h.p.deps.Audit.(*testControlAudit).last(); a.Changes["run_as"] != "backup" || a.Changes["script_version_id"] != s.version.String() || a.Changes["script_digest"] != s.digest {
		t.Fatalf("create_job audit: %+v", a.Changes)
	}

	// Archived script: no new revision; a revoked version: no new revision either.
	h.must("archive_script", map[string]string{"id": spaced.id.String()}, `"v1"`, map[string]any{"reason": "old"}, 200)
	if code, b := h.do("create_job", nil, "", h.scriptDraft("archived", governance.Manual, spaced.version, "backup", map[string]any{"path": "/x"}, capable.id)); code != 409 || b["code"] != codeScriptArchived {
		t.Fatalf("archived script: %d %v", code, b)
	}
	h.revoke(s, 1)
	if code, b := h.do("create_job", nil, "", h.scriptDraft("revoked", governance.Manual, s.version, "backup", args, capable.id)); code != 409 || b["code"] != codeScriptRevoked {
		t.Fatalf("revoked version: %d %v", code, b)
	}
}

// End to end: a script job is created, approved, published and run on a managed_script/1 runner; the claim carries
// the script fields, the old runner never sees them, the execution keeps its arguments, the reads show it.
func TestScriptJobEndToEnd(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("backup", "bash", "#!/bin/bash\necho ok\n", backupParams)
	r := h.scriptRunner("capable", scriptCaps, scriptProfile(false, "backup"))
	job, rev := h.scriptJob("backup", governance.Manual, s.version, "backup", map[string]any{"keep": 3}, r.id)

	// Revision and job reads carry the script fields, never the source.
	var revJSON []byte
	if err := h.db.QueryRow(context.Background(), jobRevisionDetail, h.scope, job, rev).Scan(&revJSON); err != nil {
		t.Fatal(err)
	}
	var revBody map[string]any
	_ = json.Unmarshal(revJSON, &revBody)
	script, _ := revBody["script"].(map[string]any)
	if revBody["task_kind"] != "script" || revBody["script_digest"] != s.digest || revBody["run_as"] != "backup" || revBody["catalog_id"] != nil ||
		script["slug"] != "backup" || script["version_number"] != float64(1) || script["revoked"] != false || script["content"] != nil {
		t.Fatalf("revision read: %v", revBody)
	}

	// A Manual run with values; the claim carries the effective arguments.
	code, out := h.runWith(job, map[string]any{"target": "/srv/data", "verbose": true})
	if code != 200 {
		t.Fatalf("run: %d %v", code, out)
	}
	execution := uuid.MustParse(out["id"].(string))
	offered, claim := r.claim()
	if offered == nil {
		t.Fatal("the script attempt was not offered to the managed_script/1 runner")
	}
	if got := keysOf(claim); slices.Contains(got, "task_id") || !slices.Contains(got, "script") || !slices.Contains(got, "run_as") || !slices.Contains(got, "arguments") || string(claim["task_kind"]) != `"script"` {
		t.Fatalf("claim keys: %v", got)
	}
	var ref struct {
		VersionID   uuid.UUID `json:"version_id"`
		SHA256      string    `json:"sha256"`
		Interpreter string    `json:"interpreter"`
		Size        int       `json:"size"`
	}
	_ = json.Unmarshal(claim["script"], &ref)
	if ref.VersionID != s.version || ref.SHA256 != s.digest || ref.Interpreter != "bash" || ref.Size != len("#!/bin/bash\necho ok\n") {
		t.Fatalf("claim script: %+v", ref)
	}
	if got := string(claim["arguments"]); got != `{"keep":3,"mode":"full","target":"/srv/data","verbose":true}` {
		t.Fatalf("claim arguments (defaults, revision, Manual): %s", got)
	}
	// The execution keeps the Manual values and both digests.
	var manual string
	var argsDigest, effDigest []byte
	h.scalar(`SELECT arguments::text FROM cronhub.job_executions WHERE id=$1`, &manual, execution)
	h.scalar(`SELECT arguments_digest FROM cronhub.job_executions WHERE id=$1`, &argsDigest, execution)
	h.scalar(`SELECT effective_args_digest FROM cronhub.job_executions WHERE id=$1`, &effDigest, execution)
	want := sha256.Sum256([]byte(`{"target":"/srv/data","verbose":true}`))
	eff := sha256.Sum256([]byte(`{"keep":3,"mode":"full","target":"/srv/data","verbose":true}`))
	if manual != `{"target": "/srv/data", "verbose": true}` || !bytes.Equal(argsDigest, want[:]) || !bytes.Equal(effDigest, eff[:]) {
		t.Fatalf("execution arguments %s %x %x", manual, argsDigest, effDigest)
	}
	start := r.start(*offered)
	if string(start["canceled"]) != "false" {
		t.Fatalf("start: %v", start)
	}
	if a := h.p.deps.Audit.(*testControlAudit).last(); a.Action != "cronhub.machine_start" || a.Changes["run_as"] != "backup" || a.Changes["script_digest"] != s.digest {
		t.Fatalf("machine_start audit: %+v", a)
	}
	// Not root: no first start is kept.
	var roots int
	h.scalar(`SELECT count(*) FROM cronhub.root_first_starts`, &roots)
	if roots != 0 {
		t.Fatalf("%d root first starts for a non-root script", roots)
	}
	// The execution detail shows the script metadata and the Manual values.
	var detail []byte
	var v int64
	if err := h.db.QueryRow(context.Background(), detailExecutionSQL, h.scope, execution).Scan(&detail, &v); err != nil {
		t.Fatal(err)
	}
	var det map[string]any
	_ = json.Unmarshal(detail, &det)
	ds, _ := det["script"].(map[string]any)
	if det["task_kind"] != "script" || ds["sha256"] != s.digest || ds["run_as"] != "backup" || det["effective_args_digest"] != hex.EncodeToString(eff[:]) {
		t.Fatalf("execution detail: %v", det)
	}

	// An older runner as a target is refused at write; if a runner drops managed_script/1 later, it is never offered
	// the script revision and its queued attempt ends policy_denied.
	code, out = h.runWith(job, map[string]any{"target": "/srv/other"})
	if code != 200 {
		t.Fatalf("second run: %d %v", code, out)
	}
	r.cap = []string{longRunCapability, slotsCapability}
	h.beat(r, nil)
	if offered, _ := r.claim(); offered != nil {
		t.Fatal("a script attempt was offered to a runner without managed_script/1")
	}
	// A new run is refused: the stored revision's target no longer qualifies.
	h.call("run", job, uuid.Nil, h.version("jobs", job), changeRequest{Reason: "run"}, 409)
}

// The fetch authorization matrix (section 6.5, T8): only a runner meant to run the version reads it, and every other
// case is the same 404.
func TestScriptFetchAuthorization(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("backup", "bash", "echo one\n", nil)
	v2 := h.nextVersion(s, `"v1"`, "echo two\n", nil)
	r := h.scriptRunner("target", scriptCaps, scriptProfile(false, "backup"))
	other := h.scriptRunner("other", scriptCaps, scriptProfile(false, "backup"))
	job, _ := h.scriptJob("backup", governance.Manual, s.version, "backup", nil, r.id)

	fetchIn := func(scope uuid.UUID, runner *longRunner, version uuid.UUID) (int, map[string]json.RawMessage, string) {
		t.Helper()
		m := runner.base()
		m.Scope = scope
		data, _ := json.Marshal(m)
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("runner_id", runner.id.String())
		req.SetPathValue("script_version_id", version.String())
		w := httptest.NewRecorder()
		h.p.machine("script_fetch")(w, asMachine(t, h.p, req, runner.id))
		var body map[string]json.RawMessage
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body, w.Body.String()
	}
	fetch := func(runner *longRunner, version uuid.UUID) (int, map[string]json.RawMessage, string) {
		t.Helper()
		return fetchIn(h.scope, runner, version)
	}

	code, body, _ := fetch(r, s.version)
	if code != 200 || string(body["content"]) != `"echo one\n"` || string(body["sha256"]) != `"`+s.digest+`"` || string(body["interpreter"]) != `"bash"` || string(body["parameters"]) != "[]" {
		t.Fatalf("own target: %d %v", code, body)
	}
	sum := sha256.Sum256([]byte("echo one\n"))
	if hex.EncodeToString(sum[:]) != s.digest {
		t.Fatal("served digest is not the content's")
	}

	// Everything a runner may not read answers the same 404 body.
	var refusals []string
	for name, c := range map[string]struct {
		runner  *longRunner
		version uuid.UUID
	}{
		"other runner":         {other, s.version},
		"unreferenced version": {r, v2.version},
		"missing version":      {r, uuid.New()},
	} {
		code, _, raw := fetch(c.runner, c.version)
		if code != 404 {
			t.Fatalf("%s: %d %s", name, code, raw)
		}
		refusals = append(refusals, raw)
	}
	// Another scope: the runner's own binding is in its scope, and the version is not.
	scopeA, scopeB := h.scope, uuid.New()
	h.scope = scopeB
	h.call("settings", uuid.Nil, uuid.Nil, `"v0"`, h.settings, 200)
	foreignRunner := h.scriptRunner("foreign", scriptCaps, scriptProfile(false, "backup"))
	h.scope = scopeA
	code, _, raw := fetchIn(scopeB, foreignRunner, s.version)
	if code != 404 {
		t.Fatalf("other scope: %d %s", code, raw)
	}
	refusals = append(refusals, raw)
	for _, raw := range refusals[1:] {
		if stripInstance(raw) != stripInstance(refusals[0]) {
			t.Fatalf("refusals differ:\n%s\n%s", refusals[0], raw)
		}
	}

	// An archived script keeps its published revisions running, so its code is still served.
	h.must("archive_script", map[string]string{"id": s.id.String()}, `"v2"`, map[string]any{"reason": "retire"}, 200)
	if code, _, raw := fetch(r, s.version); code != 200 {
		t.Fatalf("archived script: %d %s", code, raw)
	}
	// A run in flight keeps the code readable after the job moved on (the revision of an unfinished attempt).
	if code, out := h.runWith(job, nil); code != 200 {
		t.Fatalf("run: %d %v", code, out)
	}
	offered, _ := r.claim()
	r.start(*offered)
	h.exec(`UPDATE cronhub.jobs SET archived_at=now(),archived_by=$2,archive_reason='gone' WHERE id=$1`, job, uuid.New())
	if code, _, raw := fetch(r, s.version); code != 200 {
		t.Fatalf("unfinished attempt of an archived job: %d %s", code, raw)
	}
	// Revoked: 409 to the runner that may read it, the same 404 to the others.
	h.revoke(s, 1)
	if code, body, _ := fetch(r, s.version); code != 409 || string(body["code"]) != `"script_revoked"` {
		t.Fatalf("revoked for the target: %d %v", code, body)
	}
	if code, _, raw := fetch(other, s.version); code != 404 || stripInstance(raw) != stripInstance(refusals[0]) {
		t.Fatalf("revoked for another runner: %d %s", code, raw)
	}
}

// stripInstance drops the per-request members of a problem body so two refusals can be compared.
func stripInstance(raw string) string {
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return raw
	}
	delete(m, "instance")
	delete(m, "trace_id")
	delete(m, "request_id")
	out, _ := json.Marshal(m)
	return string(out)
}

// Manual typed arguments and the idempotency fingerprint (section 6.3).
func TestScriptManualRunArguments(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("backup", "bash", "echo ok\n", backupParams)
	r := h.scriptRunner("capable", scriptCaps, scriptProfile(true, "backup"))
	job, _ := h.scriptJob("backup", governance.Manual, s.version, "backup", nil, r.id)

	for name, c := range map[string]struct {
		args     map[string]any
		pointers []string
	}{
		"not manual":     {map[string]any{"target": "/a", "keep": 3}, []string{"/arguments/keep"}},
		"unknown":        {map[string]any{"target": "/a", "zzz": "x"}, []string{"/arguments/zzz"}},
		"enum":           {map[string]any{"target": "/a", "mode": "partial"}, []string{"/arguments/mode"}},
		"pattern":        {map[string]any{"target": "/A1"}, []string{"/arguments/target"}},
		"required":       {map[string]any{"verbose": true}, []string{"/arguments/target"}},
		"integer form":   {map[string]any{"target": "/a", "verbose": 1}, []string{"/arguments/verbose"}},
		"not an integer": {map[string]any{"target": "/a", "mode": 1.5}, []string{"/arguments/mode"}},
	} {
		code, body := h.runWith(job, c.args)
		if code != 422 || !slices.Equal(pointers(body), c.pointers) {
			t.Fatalf("%s: %d %v", name, code, body)
		}
	}
	// The same key with the same values replays the execution; with other values it is idempotency_key_reused.
	key := uuid.New()
	code, first := h.runWith(job, map[string]any{"target": "/a"}, key)
	if code != 200 {
		t.Fatalf("run: %d %v", code, first)
	}
	if code, again := h.runWith(job, map[string]any{"target": "/a"}, key); code != 200 || again["id"] != first["id"] {
		t.Fatalf("replay: %d %v", code, again)
	}
	if code, body := h.runWith(job, map[string]any{"target": "/b"}, key); code != 422 || body["code"] != "idempotency_key_reused" {
		t.Fatalf("other values under the same key: %d %v", code, body)
	}
	if a := h.p.deps.Audit.(*testControlAudit).last(); a.Action != "cronhub.run" || a.Changes["arguments_digest"] == nil || a.Changes["run_as"] != "backup" {
		t.Fatalf("run audit: %+v", a)
	}
	// A catalog job takes no arguments.
	catJob, _ := h.job("catalog", nil, r.id)
	if code, body := h.runWith(catJob, map[string]any{"target": "/a"}); code != 422 || !slices.Equal(pointers(body), []string{"/arguments"}) {
		t.Fatalf("catalog job with arguments: %d %v", code, body)
	}

	// Root: a Manual string must also be inside the fixed safe set, whatever the pattern allows.
	loose := h.script("loose", "bash", "echo ok\n", []map[string]any{{"name": "path", "type": "string", "required": true, "manual": true, "pattern": ".+"}})
	rootJob, _ := h.scriptJob("rooted", governance.Manual, loose.version, "root", nil, r.id)
	if code, body := h.runWith(rootJob, map[string]any{"path": "/tmp/a; rm -rf /"}); code != 422 || !slices.Equal(pointers(body), []string{"/arguments/path"}) {
		t.Fatalf("root unsafe string: %d %v", code, body)
	}
	if code, body := h.runWith(rootJob, map[string]any{"path": "/tmp/a"}); code != 200 {
		t.Fatalf("root safe string: %d %v", code, body)
	}
}

// Root first starts: one row per (runner, code, run_as, effective arguments), written at the Central start in the
// same transaction; a repeat writes nothing; the incident pass opens one critical root_new_digest per key.
func TestScriptRootFirstStarts(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("fix", "bash", "echo fix\n", []map[string]any{{"name": "unit", "type": "enum", "required": true, "manual": true, "values": []string{"nginx", "redis"}}})
	r := h.scriptRunner("root-ok", scriptCaps, scriptProfile(true, "backup"))
	job, _ := h.scriptJob("fix", governance.Manual, s.version, "root", nil, r.id)
	startWith := func(unit string) {
		t.Helper()
		if code, body := h.runWith(job, map[string]any{"unit": unit}); code != 200 {
			t.Fatalf("run: %d %v", code, body)
		}
		offered, _ := r.claim()
		if offered == nil {
			t.Fatal("root script attempt not offered")
		}
		r.start(*offered)
		m := *offered
		m.Event, m.Status = uuid.New(), "succeeded"
		if code, body := r.send("result", m); code != 204 {
			t.Fatalf("result: %d %v", code, body)
		}
	}
	count := func() int {
		var n int
		h.scalar(`SELECT count(*) FROM cronhub.root_first_starts`, &n)
		return n
	}
	startWith("nginx")
	startWith("nginx")
	if n := count(); n != 1 {
		t.Fatalf("%d first starts after a repeat, want 1", n)
	}
	startWith("redis")
	if n := count(); n != 2 {
		t.Fatalf("%d first starts after new arguments, want 2", n)
	}
	var codeRef string
	h.scalar(`SELECT min(code_ref) FROM cronhub.root_first_starts`, &codeRef)
	if codeRef != rootCodeRefPrefix+s.digest {
		t.Fatalf("code_ref %s", codeRef)
	}
	// The incident pass (database clock): two keys, two critical incidents; another pass opens nothing more.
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
	pass()
	var n int
	h.scalar(`SELECT count(*) FROM cronhub.incidents WHERE kind='root_new_digest' AND severity='critical' AND status='open' AND subject_type='assignment'`, &n)
	if n != 2 {
		t.Fatalf("%d root_new_digest incidents, want 2", n)
	}
	if st := pass(); st.Opened != 0 {
		t.Fatalf("a second pass opened %d", st.Opened)
	}
}

// Revoke (section 6.7): a running Central attempt is revoked at its next check or renewal, new claims, runs and
// publications are refused, and a held Local grant gets stop.
func TestScriptRevokeStopsWork(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("bad", "bash", "echo bad\n", nil)
	r := h.scriptRunner("capable", scriptCaps, scriptProfile(false, "backup"))
	// parallel(2), so the second run stays queued next to the running one instead of skipped_overlap (B3).
	jd := h.scriptDraft("bad", governance.Manual, s.version, "backup", nil, r.id)
	jd.ConcurrencyPolicy, jd.MaxParallel = "parallel", ptr(2)
	created := h.must("create_job", nil, "", jd, 200)
	job := uuid.MustParse(created["id"].(string))
	h.approveAndPublish(job, uuid.MustParse(created["revision_id"].(string)))
	if code, body := h.runWith(job, nil); code != 200 {
		t.Fatalf("run: %d %v", code, body)
	}
	running, _ := r.claim()
	r.start(*running)
	if code, body := h.runWith(job, nil); code != 200 {
		t.Fatalf("second run: %d %v", code, body)
	}
	// A second revision pinning the version is drafted before the revoke.
	d := h.scriptDraft("", governance.Manual, s.version, "backup", nil, r.id)
	d.Env, d.Slug = "", ""
	out := h.must("revise", map[string]string{"id": job.String()}, h.version("jobs", job), d, 200)
	draft := uuid.MustParse(out["revision_id"].(string))

	h.revoke(s, 1)
	if canceled, _ := r.check(*running); !canceled {
		t.Fatal("check of a running attempt of a revoked version is not canceled")
	}
	if code, c := r.renew(*running); code != 409 || c != codeLeaseRevoked {
		t.Fatalf("renew after revoke: %d %s", code, c)
	}
	if offered, _ := r.claim(); offered != nil {
		t.Fatal("a queued attempt of a revoked version was offered")
	}
	if code, body := h.runWith(job, nil); code != 409 || body["code"] != codeScriptRevoked {
		t.Fatalf("run after revoke: %d %v", code, body)
	}
	author := h.actor
	h.actor.ID = uuid.New()
	if code, body := h.do("approve", map[string]string{"id": job.String(), "revision": draft.String()}, h.version("jobs", job), changeRequest{Reason: "ok"}); code != 409 || body["code"] != codeScriptRevoked {
		t.Fatalf("approve after revoke: %d %v", code, body)
	}
	h.actor = author
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	var denied int
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND a.status='policy_denied'`, &denied, job)
	if denied != 1 {
		t.Fatalf("%d queued attempts ended policy_denied, want 1", denied)
	}
}

// Local: a script grant goes only to a managed_script/1 runner, carries the script fields and a digest that covers
// the script digest; the Local report stamps the effective arguments and keeps the root first start; a revoke stops
// the held grant at the next sync.
func TestScriptLocalGrant(t *testing.T) {
	h := newScriptHarness(t)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	s := h.script("local", "bash", "echo local\n", []map[string]any{{"name": "unit", "type": "string", "required": true, "manual": false}})
	r := h.scriptRunner("local", scriptCaps, scriptProfile(true, "backup"))
	job, rev := h.scriptJob("local", governance.Local, s.version, "root", map[string]any{"unit": "nginx"}, r.id)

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
	if len(grants) != 1 || string(grants[0]["state"]) != `"offer"` {
		t.Fatalf("grants: %v", grants)
	}
	g := grants[0]
	if _, has := g["task_id"]; has || string(g["task_kind"]) != `"script"` || string(g["run_as"]) != `"root"` || string(g["arguments"]) != `{"unit":"nginx"}` || string(g["max_run_seconds"]) == "" {
		t.Fatalf("script grant: %v", keysOf(g))
	}
	var digest string
	_ = json.Unmarshal(g["digest"], &digest)
	var ttl, maxRun int
	_ = json.Unmarshal(g["offline_ttl_seconds"], &ttl)
	_ = json.Unmarshal(g["max_run_seconds"], &maxRun)
	d := scriptDelivery{VersionID: s.version, SHA256: s.digest, Interpreter: "bash", RunAs: "root", Arguments: map[string]any{"unit": "nginx"}}
	if want := localScriptDigest(job, rev, "* * * * *", "UTC", d, "standard", "1", ttl, maxRun, policySkip, 1); digest != want {
		t.Fatalf("grant digest %s, want %s", digest, want)
	}
	// One byte of the script changes the grant digest; the catalog digest format is untouched.
	d2 := d
	d2.SHA256 = s.digest[:63] + "0"
	if localScriptDigest(job, rev, "* * * * *", "UTC", d2, "standard", "1", ttl, maxRun, policySkip, 1) == digest {
		t.Fatal("the grant digest does not cover the script digest")
	}
	// Hold the snapshot: ownership starts and the grant is run.
	hold := []localHolding{{Job: job, Revision: rev, Digest: digest, Status: "active"}}
	if grants = sync(hold); string(grants[0]["state"]) != `"run"` {
		t.Fatalf("after holding: %v", grants)
	}
	// A Local report of a started root tick stamps the effective arguments and keeps the first start.
	// The server clock is real: move the ownership window back so the previous minute lies inside it.
	h.exec(`UPDATE cronhub.schedule_assignments SET effective_from=now()-interval '10 minutes' WHERE job_id=$1 AND stopped_at IS NULL`, job)
	var tick time.Time
	h.scalar(`SELECT date_trunc('minute',clock_timestamp())-interval '1 minute'`, &tick)
	started := tick.Add(time.Second)
	m := r.base()
	m.Job, m.Revision, m.Event, m.ScheduledFor, m.StartedAt, m.FinishedAt, m.Status = job, rev, uuid.New(), &tick, &started, &started, "succeeded"
	if code, body := r.send("local_report", m); code != 200 {
		t.Fatalf("report: %d %v", code, body)
	}
	var eff []byte
	h.scalar(`SELECT effective_args_digest FROM cronhub.job_executions WHERE job_id=$1`, &eff, job)
	want := sha256.Sum256([]byte(`{"unit":"nginx"}`))
	if !bytes.Equal(eff, want[:]) {
		t.Fatalf("local effective digest %x", eff)
	}
	var roots int
	h.scalar(`SELECT count(*) FROM cronhub.root_first_starts WHERE runner_id=$1`, &roots, r.id)
	if roots != 1 {
		t.Fatalf("%d root first starts after the Local report", roots)
	}
	if a := h.p.deps.Audit.(*testControlAudit).last(); a.Action != "cronhub.machine_local_report" || a.Changes["run_as"] != "root" || a.Changes["script_digest"] != s.digest {
		t.Fatalf("local report audit: %+v", a)
	}
	// A runner that loses managed_script/1 gets stop; so does every holder after a revoke.
	h.revoke(s, 1)
	if grants = sync(hold); string(grants[0]["state"]) != `"stop"` {
		t.Fatalf("after revoke: %v", grants)
	}
}

// A runner that does not advertise managed_script/1 never gets a script grant, even when it was a target once.
func TestScriptLocalGrantNeedsCapability(t *testing.T) {
	h := newScriptHarness(t)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	s := h.script("local", "bash", "echo local\n", nil)
	r := h.scriptRunner("local", scriptCaps, scriptProfile(false, "backup"))
	h.scriptJob("local", governance.Local, s.version, "backup", nil, r.id)
	r.cap = []string{localCapability, longRunCapability}
	h.beat(r, nil)
	m := r.base()
	code, body := r.send("local_sync", m)
	if code != 200 || string(body["grants"]) != "[]" {
		t.Fatalf("older runner sync: %d %s", code, body["grants"])
	}
}

// root_new_digest (section 4.3, D7): critical, one incident and one grouped notification per new key, nothing for a
// repeat, resolved 24 h after the first start, and a manual resolution is not reopened by the same start.
func TestRootNewDigestIncidentAndNotification(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	user := uuid.New()
	f.members[scope] = []uuid.UUID{user}
	f.authz.allow(user, scope, true)
	r := f.runner(scope, "db-1", ptr(f.at(time.Hour)))
	j := f.job(scope, "fix", r)
	start := func(code string, args byte) {
		t.Helper()
		attempt := f.attempt(scope, j, r, "succeeded", f.at(-time.Second))
		digest := bytes.Repeat([]byte{args}, 32)
		f.exec(`INSERT INTO cronhub.root_first_starts(runner_id,code_ref,run_as,effective_args_digest,first_started_at,attempt_id) VALUES($1,$2,'root',$3,$4,$5) ON CONFLICT DO NOTHING`,
			r.id, rootCodeRefPrefix+code, digest, f.now, attempt)
	}
	announce := func() {
		t.Helper()
		if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
			t.Fatal(err)
		}
	}
	start("aa", 1)
	if s := f.tick(0); s.Opened != 1 {
		t.Fatalf("first root start opened %d incidents", s.Opened)
	}
	inc := f.only(scope, "root_new_digest", "open")
	if inc.Severity != "critical" || inc.Label != "fix / db-1" {
		t.Fatalf("incident %+v", inc)
	}
	announce()
	if len(f.notifier.sent) != 1 {
		t.Fatalf("%d notifications, want 1", len(f.notifier.sent))
	}
	if n := f.notifier.sent[0].n; n.Data["kind"] != "root_new_digest" || n.Data["severity"] != "critical" {
		t.Fatalf("notification %+v", n.Data)
	}
	// A repeat of the key (the insert does nothing) and a later pass: no new incident, no new notification.
	f.now = f.now.Add(incidentNotifyInterval + time.Minute)
	start("aa", 1)
	if s := f.tick(0); s.Opened != 0 {
		t.Fatalf("a repeat opened %d", s.Opened)
	}
	announce()
	if len(f.notifier.sent) != 1 {
		t.Fatalf("a repeat was notified: %d", len(f.notifier.sent))
	}
	// New arguments to known code: a new key, a new incident and a new notification.
	start("aa", 2)
	if s := f.tick(0); s.Opened != 1 {
		t.Fatalf("new arguments opened %d", s.Opened)
	}
	announce()
	if len(f.notifier.sent) != 2 {
		t.Fatalf("new key notifications: %d", len(f.notifier.sent))
	}
	// A manual resolution holds; 24 h after the start the other one resolves itself.
	var id uuid.UUID
	var version int64
	if err := f.pool.QueryRow(t.Context(), `SELECT id,version FROM cronhub.incidents WHERE kind='root_new_digest' AND status='open' ORDER BY first_seen_at LIMIT 1`).Scan(&id, &version); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE cronhub.incidents SET status='resolved',resolved_at=$2,resolution='manual',resolved_by=$3,version=version+1 WHERE id=$1`, id, f.now, user)
	if s := f.tick(time.Minute); s.Opened != 0 {
		t.Fatalf("a manual resolution reopened: %+v", s)
	}
	f.tick(25 * time.Hour)
	if open := f.incidents(scope, `AND kind='root_new_digest' AND status<>'resolved'`); len(open) != 0 {
		t.Fatalf("root_new_digest still open after 24 h: %+v", open)
	}
}

// A Central tick of a script job stamps the effective arguments digest of the revision values and defaults; a target
// that dropped managed_script/1 ticks policy_denied instead of queued.
func TestScriptCentralDispatch(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("tick", "bash", "echo tick\n", []map[string]any{{"name": "unit", "type": "string", "required": true, "manual": false}, {"name": "n", "type": "integer", "min": 1, "max": 9, "default": 2}})
	r := h.scriptRunner("capable", scriptCaps, scriptProfile(false, "backup"))
	old := h.scriptRunner("downgraded", scriptCaps, scriptProfile(false, "backup"))
	job, _ := h.scriptJob("tick", governance.Central, s.version, "backup", map[string]any{"unit": "nginx"}, r.id, old.id)
	old.cap = []string{longRunCapability, slotsCapability}
	h.beat(old, nil)
	h.exec(`UPDATE cronhub.job_publications SET published_at=date_trunc('minute',now())-interval '1 minute' WHERE job_id=$1`, job)
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=date_trunc('minute',now())-interval '1 minute' WHERE job_id=$1`, job)
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	var eff []byte
	h.scalar(`SELECT effective_args_digest FROM cronhub.job_executions WHERE job_id=$1 ORDER BY created_at DESC LIMIT 1`, &eff, job)
	want := sha256.Sum256([]byte(`{"n":2,"unit":"nginx"}`))
	if !bytes.Equal(eff, want[:]) {
		t.Fatalf("tick effective digest %x", eff)
	}
	var queuedOld, deniedOld int
	h.scalar(`SELECT count(*) FILTER (WHERE a.status='queued') FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND t.runner_id=$2`, &queuedOld, job, old.id)
	h.scalar(`SELECT count(*) FILTER (WHERE a.status='policy_denied') FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND t.runner_id=$2`, &deniedOld, job, old.id)
	if queuedOld != 0 || deniedOld == 0 {
		t.Fatalf("downgraded target: queued=%d policy_denied=%d", queuedOld, deniedOld)
	}
	if offered, claim := r.claim(); offered == nil || string(claim["arguments"]) != `{"n":2,"unit":"nginx"}` {
		t.Fatalf("capable target claim: %v", claim)
	}
}

// Review P0: a runner whose heartbeat carries no profile (older build, or the profile cleared) has no "root" key. The
// eligibility must read that as "not offered", never NULL: dispatch keeps going for every other job, and check, the
// batched check and start answer canceled instead of failing.
func TestScriptProfileWithoutRootIsNullSafe(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("tick", "bash", "echo tick\n", nil)
	root := h.scriptRunner("root", scriptCaps, scriptProfile(true, "backup"))
	plain := h.scriptRunner("plain", scriptCaps, scriptProfile(false, "backup"))
	bad, _ := h.scriptJob("tick", governance.Central, s.version, "root", nil, root.id)
	good, _ := h.scriptJob("tock", governance.Central, s.version, "backup", nil, plain.id)
	manual, _ := h.scriptJob("fix", governance.Manual, s.version, "root", nil, root.id)
	if code, body := h.runWith(manual, nil); code != 200 {
		t.Fatalf("run: %d %v", code, body)
	}
	claimed, _ := root.claim()
	if claimed == nil {
		t.Fatal("root attempt not offered")
	}
	h.beat(root, nil) // keeps managed_script/1, profile cleared to {}

	// The root job is ordered first; it must not stop the pass.
	for i, j := range []uuid.UUID{bad, good} {
		h.exec(`UPDATE cronhub.job_publications SET published_at=date_trunc('minute',now())-interval '3 minute' WHERE job_id=$1`, j)
		h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=date_trunc('minute',now())-interval '1 minute'-make_interval(secs=>$2) WHERE job_id=$1`, j, 10-i)
	}
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatalf("dispatch with a profile without root: %v", err)
	}
	var goodQueued, badDenied int
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND a.status='queued'`, &goodQueued, good)
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND a.status='policy_denied'`, &badDenied, bad)
	if goodQueued != 1 || badDenied != 1 {
		t.Fatalf("after dispatch: healthy queued=%d, root policy_denied=%d", goodQueued, badDenied)
	}

	// Single check, batched check and start of the claimed root attempt: 200 canceled, never 500.
	if code, body := root.send("check", *claimed); code != 200 || string(body["canceled"]) != "true" {
		t.Fatalf("check: %d %v", code, body)
	}
	batch := root.base()
	batch.Attempts = []attemptTarget{{Attempt: claimed.Attempt, Execution: claimed.Execution, Target: claimed.Target, Revision: claimed.Revision}}
	if code, body := root.send("attempts_check", batch); code != 200 || !bytes.Contains(body["attempts"], []byte(`"canceled":true`)) {
		t.Fatalf("batched check: %d %v", code, body)
	}
	start := *claimed
	start.Event = uuid.New()
	if code, body := root.send("start", start); code != 200 || string(body["canceled"]) != "true" {
		t.Fatalf("start: %d %v", code, body)
	}
}

// Review P2-5/6/7 and the log keys: an expired Local window grants no fetch, the fetch envelope is strict, the refusal
// log uses allowlisted keys, and an execution created without the stamp is stamped from what the claim delivers.
func TestScriptFetchWindowEnvelopeAndLog(t *testing.T) {
	h := newScriptHarness(t)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	s := h.script("local", "bash", "echo local\n", nil)
	r := h.scriptRunner("local", scriptCaps, scriptProfile(false, "backup"))
	job, rev := h.scriptJob("local", governance.Local, s.version, "backup", nil, r.id)
	// An assignment of an old revision that pins the version, its job now active on a catalog revision.
	fetch := func(m machineMessage) (int, map[string]json.RawMessage) {
		t.Helper()
		data, _ := json.Marshal(m)
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("runner_id", r.id.String())
		req.SetPathValue("script_version_id", s.version.String())
		w := httptest.NewRecorder()
		h.p.machine("script_fetch")(w, asMachine(t, h.p, req, m.Runner))
		var body map[string]json.RawMessage
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body
	}
	// Strict envelope.
	m := r.base()
	m.Capabilities = []string{managedScriptCapability}
	if code, body := fetch(m); code != 422 || !bytes.Contains(body["errors"], []byte(`"/capabilities"`)) {
		t.Fatalf("fetch with capabilities: %d %v", code, body)
	}
	// Only the Local assignment authorizes now: the active revision targets another runner.
	h.exec(`INSERT INTO cronhub.schedule_assignments(job_id,revision_id,runner_id,effective_from,valid_until) VALUES($1,$2,$3,now()-interval '2 hours',now()+interval '1 hour')`, job, rev, r.id)
	other := h.scriptRunner("other", scriptCaps, scriptProfile(false, "backup"))
	h.exec(`UPDATE cronhub.job_revisions SET target_ids=ARRAY[$2::uuid] WHERE id=$1`, rev, other.id)
	if code, body := fetch(r.base()); code != 200 {
		t.Fatalf("fetch inside the Local window: %d %v", code, body)
	}
	h.exec(`UPDATE cronhub.schedule_assignments SET valid_until=now()-interval '1 minute' WHERE job_id=$1`, job)
	var logged bytes.Buffer
	h.p.deps.Log = slog.New(slog.NewJSONHandler(&logged, nil))
	if code, _ := fetch(r.base()); code != 404 {
		t.Fatalf("fetch after the Local window expired: %d", code)
	}
	var rec map[string]any
	if err := json.Unmarshal(logged.Bytes(), &rec); err != nil {
		t.Fatalf("log: %v %s", err, logged.String())
	}
	// Keys of the Webkit default log allowlist (go/internal/platform/log/log.go); anything else is [FILTERED].
	allowed := map[string]bool{"time": true, "level": true, "msg": true, "reason": true, "actor": true, "target_id": true}
	for k := range rec {
		if !allowed[k] {
			t.Fatalf("log key %q is not allowlisted: %v", k, rec)
		}
	}
	if rec["actor"] != r.id.String() || rec["target_id"] != s.version.String() {
		t.Fatalf("log record %v", rec)
	}
}

func TestScriptClaimStampsAnUnstampedExecution(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("fix", "bash", "echo fix\n", []map[string]any{{"name": "unit", "type": "string", "required": true, "manual": true}})
	r := h.scriptRunner("r", scriptCaps, scriptProfile(true, "backup"))
	job, _ := h.scriptJob("fix", governance.Manual, s.version, "root", nil, r.id)
	code, out := h.runWith(job, map[string]any{"unit": "nginx"})
	if code != 200 {
		t.Fatalf("run: %d %v", code, out)
	}
	h.exec(`UPDATE cronhub.job_executions SET effective_args_digest=NULL WHERE id=$1`, out["id"])
	offered, _ := r.claim()
	if offered == nil {
		t.Fatal("not offered")
	}
	var eff []byte
	h.scalar(`SELECT effective_args_digest FROM cronhub.job_executions WHERE id=$1`, &eff, out["id"])
	if want := sha256.Sum256([]byte(`{"unit":"nginx"}`)); !bytes.Equal(eff, want[:]) {
		t.Fatalf("restamped digest %x", eff)
	}
	r.start(*offered)
	var roots int
	h.scalar(`SELECT count(*) FROM cronhub.root_first_starts`, &roots)
	if roots != 1 {
		t.Fatalf("%d root first starts", roots)
	}
}

// Review P2-4: every enum value of a root revision is inside the safe set.
func TestScriptRootEnumValues(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("enum", "bash", "echo x\n", []map[string]any{{"name": "mode", "type": "enum", "required": true, "manual": true, "values": []string{"fast", "very slow"}}})
	r := h.scriptRunner("r", scriptCaps, scriptProfile(true, "backup"))
	body := h.must("create_job", nil, "", h.scriptDraft("enum", governance.Manual, s.version, "root", nil, r.id), 422)
	if p := pointers(body); !slices.Equal(p, []string{"/parameters/0/values/1"}) {
		t.Fatalf("root enum: %v", p)
	}
	h.must("create_job", nil, "", h.scriptDraft("enum", governance.Manual, s.version, "backup", nil, r.id), 200)
}

// Fetch branch (a) (the active revision targets the runner) needs the same runner eligibility as the claim: no
// managed_script/1, no profile.root for a root revision, or a paused job serves nothing (the same 404), while a Local
// job's pre-fetch of an eligible runner and the revoke answer (409) are unchanged.
func TestScriptFetchBranchAMatchesTheClaimEligibility(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("fx", "bash", "echo fx\n", nil)
	r := h.scriptRunner("target", scriptCaps, scriptProfile(true, "backup"))
	rootJob, _ := h.scriptJob("rooted", governance.Manual, s.version, "root", nil, r.id)
	fetch := func() (int, string) {
		t.Helper()
		data, _ := json.Marshal(r.base())
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("runner_id", r.id.String())
		req.SetPathValue("script_version_id", s.version.String())
		w := httptest.NewRecorder()
		h.p.machine("script_fetch")(w, asMachine(t, h.p, req, r.id))
		return w.Code, w.Body.String()
	}
	if code, raw := fetch(); code != 200 {
		t.Fatalf("eligible runner: %d %s", code, raw)
	}
	// No root opt-in any more: the claim would not offer the root revision, so the code is not served either.
	h.beat(r, scriptProfile(false, "backup"))
	if code, raw := fetch(); code != 404 {
		t.Fatalf("root revision without profile.root: %d %s", code, raw)
	}
	h.beat(r, scriptProfile(true, "backup"))
	if code, raw := fetch(); code != 200 {
		t.Fatalf("root opt-in back: %d %s", code, raw)
	}
	// Without managed_script/1.
	r.cap = []string{longRunCapability, slotsCapability, localCapability}
	h.beat(r, scriptProfile(true, "backup"))
	if code, raw := fetch(); code != 404 {
		t.Fatalf("without managed_script/1: %d %s", code, raw)
	}
	r.cap = scriptCaps
	h.beat(r, scriptProfile(true, "backup"))
	// Paused job.
	h.exec(`UPDATE cronhub.jobs SET pause_requested_at=now(),pause_requested_by=gen_random_uuid(),pause_reason='t' WHERE id=$1`, rootJob)
	if code, raw := fetch(); code != 404 {
		t.Fatalf("paused job: %d %s", code, raw)
	}
	h.exec(`UPDATE cronhub.jobs SET pause_requested_at=NULL,pause_requested_by=NULL,pause_reason=NULL WHERE id=$1`, rootJob)
	if code, raw := fetch(); code != 200 {
		t.Fatalf("resumed job: %d %s", code, raw)
	}
	// A Local job: an eligible runner pre-fetches before it acknowledges; the same runner without the opt-in does not.
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(14400) }, 200)
	s2 := h.script("fx-local", "bash", "echo local\n", nil)
	h.scriptJob("local-root", governance.Local, s2.version, "root", nil, r.id)
	fetchOf := func(v uuid.UUID) int {
		data, _ := json.Marshal(r.base())
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("runner_id", r.id.String())
		req.SetPathValue("script_version_id", v.String())
		w := httptest.NewRecorder()
		h.p.machine("script_fetch")(w, asMachine(t, h.p, req, r.id))
		return w.Code
	}
	if code := fetchOf(s2.version); code != 200 {
		t.Fatalf("Local pre-fetch by an eligible runner: %d", code)
	}
	h.beat(r, scriptProfile(false, "backup"))
	if code := fetchOf(s2.version); code != 404 {
		t.Fatalf("Local root script without the opt-in: %d", code)
	}
	// Revoked stays 409 for an eligible runner.
	h.beat(r, scriptProfile(true, "backup"))
	h.revoke(s, 1)
	if code, raw := fetch(); code != 409 {
		t.Fatalf("revoked: %d %s", code, raw)
	}
}

// Re-enrollment starts a new identity: what the old machine reported (capabilities, profile with root and accounts,
// catalog) is gone until the new one heartbeats, so a root script is not offered or fetched in between.
func TestReenrollClearsMachineCapabilitiesAndProfile(t *testing.T) {
	h := newScriptHarness(t)
	s := h.script("re", "bash", "echo re\n", nil)
	r := h.scriptRunner("old-machine", scriptCaps, scriptProfile(true, "backup"))
	h.scriptJob("re-root", governance.Manual, s.version, "root", nil, r.id)
	var caps int
	var profile string
	read := func() {
		h.scalar(`SELECT cardinality(capabilities) FROM cronhub.runner_bindings WHERE runner_id=$1`, &caps, r.id)
		h.scalar(`SELECT profile::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &profile, r.id)
	}
	read()
	if caps == 0 || profile == "{}" {
		t.Fatalf("test setup: caps=%d profile=%s", caps, profile)
	}
	h.call("reenroll", r.id, uuid.Nil, h.version("runner_bindings", r.id), changeRequest{Reason: "new machine"}, 200)
	read()
	if caps != 0 || profile != "{}" {
		t.Fatalf("after reenroll: caps=%d profile=%s", caps, profile)
	}
	var catalog string
	h.scalar(`SELECT catalog::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &catalog, r.id)
	if catalog != "[]" {
		t.Fatalf("catalog = %s", catalog)
	}
}
