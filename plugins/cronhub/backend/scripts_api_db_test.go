package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/scripts"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// scriptEnv is a plugin over a real database with switchable permissions: denied lists the permissions the caller
// lacks, on both the write path (Human.RequireInTx) and the read path (Authz.Check).
type scriptEnv struct {
	t      *testing.T
	pool   *pgxpool.Pool
	p      *Plugin
	audit  *testControlAudit
	actor  module.Actor
	scope  uuid.UUID
	other  uuid.UUID
	denied map[string]bool
	// authzErr, when set, makes every Authz.Check fail as an infrastructure error.
	authzErr error
}

type scriptAuthz struct {
	module.Authz
	env *scriptEnv
}

func (a scriptAuthz) Check(_ context.Context, perm string, scope *module.ScopeRef) error {
	if a.env.authzErr != nil {
		return a.env.authzErr
	}
	if a.env.denied[perm] || scope == nil || (scope.ID != a.env.scope && scope.ID != a.env.other) {
		return &module.PermissionError{Permission: perm}
	}
	return nil
}

func newScriptEnv(t *testing.T) *scriptEnv {
	t.Helper()
	dsn := testdb.Reset(t)
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	e := &scriptEnv{t: t, pool: pool, audit: &testControlAudit{}, scope: uuid.New(), other: uuid.New(), denied: map[string]bool{},
		actor: module.Actor{SubjectType: "user", ID: uuid.New(), SessionID: uuid.New()}}
	ensureGroup(t, pool, e.scope)
	ensureGroup(t, pool, e.other)
	e.p = &Plugin{deps: module.Deps{Tx: testControlTx{pool}, DB: pool, Audit: e.audit, Authz: scriptAuthz{env: e},
		Pages: pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef")),
		Human: module.HumanFunc(func(ctx context.Context, _ pgx.Tx, i module.HumanIntent) (module.HumanRef, error) {
			if e.denied[i.Permission] || i.Scope == nil || !i.RequireElevated || (i.Scope.ID != e.scope && i.Scope.ID != e.other) {
				return module.HumanRef{}, module.ErrPermissionDenied
			}
			a, _ := module.ActorFrom(ctx)
			return module.HumanRef{UserID: a.ID, SessionID: a.SessionID}, nil
		})}}
	return e
}

func (e *scriptEnv) operation(op string) operation {
	for _, o := range operations {
		if o.op == op {
			return o
		}
	}
	e.t.Fatalf("no operation %s", op)
	return operation{}
}

// reply is a recorded response with its decoded JSON object.
type reply struct {
	*httptest.ResponseRecorder
	json map[string]any
}

func (r reply) code() string { s, _ := r.json["code"].(string); return s }

func decodeReply(t *testing.T, w *httptest.ResponseRecorder) reply {
	t.Helper()
	out := reply{ResponseRecorder: w}
	if w.Body.Len() > 0 && strings.Contains(w.Header().Get("Content-Type"), "json") {
		if err := json.Unmarshal(w.Body.Bytes(), &out.json); err != nil {
			t.Fatalf("body is not a JSON object: %v: %s", err, w.Body.String())
		}
	}
	return out
}

type writeOpt struct {
	scope   uuid.UUID
	key     uuid.UUID
	ifMatch string // empty sends no If-Match header
}

// write calls one script write operation and expects status. id and number fill the path.
func (e *scriptEnv) write(op string, id uuid.UUID, number int, ifMatch string, body any, want int, opts ...func(*writeOpt)) reply {
	e.t.Helper()
	o := writeOpt{scope: e.scope, key: uuid.New(), ifMatch: ifMatch}
	for _, f := range opts {
		f(&o)
	}
	data, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/?scope_id="+o.scope.String(), bytes.NewReader(data)).WithContext(module.WithActor(e.t.Context(), e.actor))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", o.key.String())
	if o.ifMatch != "" {
		r.Header.Set("If-Match", o.ifMatch)
	}
	if id != uuid.Nil {
		r.SetPathValue("id", id.String())
	}
	if number != 0 {
		r.SetPathValue("version", fmt.Sprint(number))
	}
	w := httptest.NewRecorder()
	e.p.humanChange(e.operation(op))(w, r)
	if w.Code != want {
		e.t.Fatalf("%s: status %d, want %d: %s", op, w.Code, want, w.Body.String())
	}
	return decodeReply(e.t, w)
}

func withKey(k uuid.UUID) func(*writeOpt)   { return func(o *writeOpt) { o.key = k } }
func withScope(s uuid.UUID) func(*writeOpt) { return func(o *writeOpt) { o.scope = s } }

func (e *scriptEnv) get(h http.HandlerFunc, scope uuid.UUID, path map[string]string, q url.Values, header http.Header) reply {
	e.t.Helper()
	if q == nil {
		q = url.Values{}
	}
	q.Set("scope_id", scope.String())
	r := httptest.NewRequest("GET", "/?"+q.Encode(), nil)
	for k, v := range path {
		r.SetPathValue(k, v)
	}
	for k, v := range header {
		r.Header[k] = v
	}
	w := httptest.NewRecorder()
	h(w, r)
	return decodeReply(e.t, w)
}

func (e *scriptEnv) expect(r reply, status int, code string) reply {
	e.t.Helper()
	if r.Code != status {
		e.t.Fatalf("status %d, want %d: %s", r.Code, status, r.Body.String())
	}
	if code != "" && r.code() != code {
		e.t.Fatalf("code %q, want %q: %s", r.code(), code, r.Body.String())
	}
	return r
}

func digestOf(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }

func (e *scriptEnv) count(q string, args ...any) (n int) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.t.Context(), q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *scriptEnv) lastAudit() module.AuditEntry {
	e.t.Helper()
	if len(e.audit.entries) == 0 {
		e.t.Fatal("no audit entry")
	}
	return e.audit.entries[len(e.audit.entries)-1]
}

func scriptBody(slug, content string) map[string]any {
	return map[string]any{"slug": slug, "name": "Script " + slug, "description": "d", "interpreter": "bash", "content": content, "reason": "test"}
}

func (e *scriptEnv) create(slug, content string) changed {
	e.t.Helper()
	r := e.write("create_script", uuid.Nil, 0, "", scriptBody(slug, content), 200)
	var out changed
	if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *scriptEnv) addVersion(id uuid.UUID, ifMatch, content string) changed {
	e.t.Helper()
	r := e.write("add_script_version", id, 0, ifMatch, map[string]any{"interpreter": "bash", "content": content, "reason": "next"}, 200)
	var out changed
	if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *scriptEnv) readVersion(id uuid.UUID, number int, header http.Header) reply {
	return e.get(e.p.getScriptVersion, e.scope, map[string]string{"id": id.String(), "version": fmt.Sprint(number)}, nil, header)
}

func TestScriptCreateVersionArchiveWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	content := "#!/bin/bash\nset -eu\necho one\n"
	// create: the digest is computed by the server, the answer carries ETag "v1".
	r := e.write("create_script", uuid.Nil, 0, "", scriptBody("backup", content), 200)
	var created changed
	_ = json.Unmarshal(r.Body.Bytes(), &created)
	if created.Version != 1 || created.VersionNumber != 1 || created.ScriptVersionID == nil || created.SHA256 != digestOf(content) || r.Header().Get("ETag") != `"v1"` {
		t.Fatalf("create answer %+v etag %s", created, r.Header().Get("ETag"))
	}
	var stored string
	if err := e.pool.QueryRow(t.Context(), `SELECT encode(sha256,'hex') FROM cronhub.script_versions WHERE id=$1`, *created.ScriptVersionID).Scan(&stored); err != nil || stored != created.SHA256 {
		t.Fatalf("stored digest %q err %v", stored, err)
	}
	if a := e.lastAudit(); a.Action != "cronhub.create_script" || a.TargetID != created.ID || a.Scope == nil || a.Scope.ID != e.scope ||
		a.Changes["sha256"] != created.SHA256 || a.Changes["interpreter"] != "bash" || a.Changes["size_bytes"] != len(content) || a.Changes["version_number"] != 1 {
		t.Fatalf("audit %+v", a)
	} else if _, leaked := a.Changes["content"]; leaked {
		t.Fatal("content must not reach the audit entry")
	}
	for _, a := range (&Plugin{}).AuditActions() {
		if a.Code == "cronhub.create_script" && !slices.Contains(a.Fields, "sha256") {
			t.Fatalf("audit allowlist lacks sha256: %v", a.Fields)
		}
	}

	// A digest in the body is refused: the client cannot choose it.
	body := scriptBody("sneaky", content)
	body["sha256"] = digestOf("something else")
	e.write("create_script", uuid.Nil, 0, "", body, 422)
	if n := e.count(`SELECT count(*) FROM cronhub.scripts WHERE slug='sneaky'`); n != 0 {
		t.Fatal("a refused create left a row")
	}

	// Idempotent replay: same key and body gives the stored answer, one row, one audit entry; another body 422.
	key := uuid.New()
	first := e.write("create_script", uuid.Nil, 0, "", scriptBody("replay", content), 200, withKey(key))
	audits := len(e.audit.entries)
	again := e.write("create_script", uuid.Nil, 0, "", scriptBody("replay", content), 200, withKey(key))
	if first.Body.String() != again.Body.String() || len(e.audit.entries) != audits || e.count(`SELECT count(*) FROM cronhub.scripts WHERE slug='replay'`) != 1 {
		t.Fatal("replay is not idempotent")
	}
	e.expect(e.write("create_script", uuid.Nil, 0, "", scriptBody("replay", content+"# other\n"), 422, withKey(key)), 422, "idempotency_key_reused")
	// A taken slug is a conflict.
	e.expect(e.write("create_script", uuid.Nil, 0, "", scriptBody("backup", "echo x\n"), 409), 409, "already_exists")

	// add version: If-Match is mandatory, stale is 412, the match makes version 2 with the parent.
	id := created.ID
	e.expect(e.write("add_script_version", id, 0, "", map[string]any{"interpreter": "bash", "content": "echo two\n", "reason": "r"}, 428), 428, "if_match_required")
	e.expect(e.write("add_script_version", id, 0, `"v9"`, map[string]any{"interpreter": "bash", "content": "echo two\n", "reason": "r"}, 412), 412, "etag_mismatch")
	e.expect(e.write("add_script_version", id, 0, `W/"v1"`, map[string]any{"interpreter": "bash", "content": "echo two\n", "reason": "r"}, 412), 412, "etag_mismatch")
	content2 := content + "echo two\n"
	v2 := e.addVersion(id, `"v1"`, content2)
	if v2.Version != 2 || v2.VersionNumber != 2 || v2.SHA256 != digestOf(content2) {
		t.Fatalf("v2 %+v", v2)
	}
	var parent *uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT parent_version_id FROM cronhub.script_versions WHERE id=$1`, *v2.ScriptVersionID).Scan(&parent); err != nil || parent == nil || *parent != *created.ScriptVersionID {
		t.Fatalf("parent %v %v", parent, err)
	}
	// The same script again at the same version is stale; an identical repeat is script_version_unchanged.
	e.expect(e.write("add_script_version", id, 0, `"v1"`, map[string]any{"interpreter": "bash", "content": content2, "reason": "r"}, 412), 412, "")
	e.expect(e.write("add_script_version", id, 0, `"v2"`, map[string]any{"interpreter": "bash", "content": content2, "reason": "r"}, 409), 409, "script_version_unchanged")
	// Same bytes with another interpreter or another contract is a new version (the digest does not cover them).
	v3 := e.write("add_script_version", id, 0, `"v2"`, map[string]any{"interpreter": "sh", "content": content2, "reason": "r"}, 200)
	if v3.Header().Get("ETag") != `"v3"` {
		t.Fatalf("etag %s", v3.Header().Get("ETag"))
	}
	e.write("add_script_version", id, 0, `"v3"`, map[string]any{"interpreter": "sh", "content": content2, "reason": "r",
		"parameters": []map[string]any{{"name": "env", "type": "enum", "values": []string{"a"}, "manual": true}}}, 200)
	// Script-level fields do not belong to a new version.
	e.write("add_script_version", id, 0, `"v4"`, map[string]any{"interpreter": "sh", "content": "echo 5\n", "reason": "r", "slug": "x"}, 422)
	// Another operation refuses the script fields.
	e.write("archive_script", id, 0, `"v4"`, map[string]any{"reason": "r", "content": "x"}, 422)

	// Immutability: v1 still reads as written, whatever came after it.
	if got := e.readVersion(id, 1, nil); got.json["content"] != content || got.json["sha256"] != digestOf(content) {
		t.Fatalf("v1 changed: %v", got.json)
	}
	// ...and the database refuses a content change that breaks the digest.
	if _, err := e.pool.Exec(t.Context(), `UPDATE cronhub.script_versions SET content='\x6563686f' WHERE id=$1`, *created.ScriptVersionID); err == nil {
		t.Fatal("content was rewritten without breaking the digest check")
	}

	// archive: stale 412, then done; no new version; a second archive is a state conflict.
	e.expect(e.write("archive_script", id, 0, `"v1"`, map[string]any{"reason": "old"}, 412), 412, "")
	arch := e.write("archive_script", id, 0, `"v4"`, map[string]any{"reason": "old"}, 200)
	if arch.Header().Get("ETag") != `"v5"` {
		t.Fatalf("archive etag %s", arch.Header().Get("ETag"))
	}
	e.expect(e.write("add_script_version", id, 0, `"v5"`, map[string]any{"interpreter": "bash", "content": "echo 6\n", "reason": "r"}, 409), 409, "script_archived")
	e.expect(e.write("archive_script", id, 0, `"v5"`, map[string]any{"reason": "again"}, 409), 409, "invalid_state_transition")
	if n := e.count(`SELECT count(*) FROM cronhub.scripts WHERE id=$1 AND archived_at IS NOT NULL AND archive_reason='old'`, id); n != 1 {
		t.Fatal("archive not recorded")
	}
	// Published revisions keep running: archive removes nothing.
	if n := e.count(`SELECT count(*) FROM cronhub.script_versions WHERE script_id=$1`, id); n != 4 {
		t.Fatalf("versions = %d", n)
	}
}

func TestScriptValidationAndQuotaWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	pointers := func(r reply) []string {
		var out []string
		errs, _ := r.json["errors"].([]any)
		for _, x := range errs {
			out = append(out, x.(map[string]any)["pointer"].(string))
		}
		return out
	}
	bad := func(mut func(map[string]any), want ...string) {
		t.Helper()
		body := scriptBody("v"+uuid.NewString()[:8], "echo ok\n")
		mut(body)
		r := e.expect(e.write("create_script", uuid.Nil, 0, "", body, 422), 422, "validation_failed")
		if got := pointers(r); !slices.Equal(got, want) {
			t.Fatalf("pointers %v, want %v", got, want)
		}
	}
	bad(func(b map[string]any) { b["content"] = "" }, "/content")
	bad(func(b map[string]any) { b["content"] = strings.Repeat("a", scripts.MaxContentBytes+1) }, "/content")
	bad(func(b map[string]any) { b["content"] = "echo\r\nok\r\n" }, "/content")
	bad(func(b map[string]any) { b["content"] = "echo\x00ok\n" }, "/content")
	bad(func(b map[string]any) { b["interpreter"] = "perl" }, "/interpreter")
	bad(func(b map[string]any) { delete(b, "interpreter") }, "/interpreter")
	bad(func(b map[string]any) { b["slug"] = "bad slug!" }, "/slug")
	bad(func(b map[string]any) { b["name"] = "  " }, "/name")
	bad(func(b map[string]any) { b["reason"] = "" }, "/reason")
	bad(func(b map[string]any) {
		b["parameters"] = []map[string]any{{"name": "BAD", "type": "string"}, {"name": "n", "type": "integer"}}
	}, "/parameters/0/name", "/parameters/1/min")
	many := make([]map[string]any, 33)
	for i := range many {
		many[i] = map[string]any{"name": fmt.Sprintf("p%d", i), "type": "boolean"}
	}
	bad(func(b map[string]any) { b["parameters"] = many }, "/parameters")
	// Exactly 256 KiB is accepted (the JSON body is bigger than the 32 KiB of other writes).
	max := strings.Repeat("a", scripts.MaxContentBytes-1) + "\n"
	ok := scriptBody("max", max)
	ok["parameters"] = many[:32]
	if r := e.write("create_script", uuid.Nil, 0, "", ok, 200); r.json["sha256"] != digestOf(max) {
		t.Fatal("digest of a maximum script")
	}
	// A contract round-trips as stored and the version listing shows it.
	e.write("create_script", uuid.Nil, 0, "", map[string]any{"slug": "typed", "name": "Typed", "interpreter": "python3", "content": "print(1)\n", "reason": "r",
		"parameters": []map[string]any{
			{"name": "tag", "type": "string", "pattern": "[a-z]+", "default": "abc", "manual": true},
			{"name": "n", "type": "integer", "min": 1, "max": 5, "default": 3, "required": true},
			{"name": "m", "type": "enum", "values": []string{"x", "y"}},
			{"name": "f", "type": "boolean", "default": false},
		}}, 200)
	var sid uuid.UUID
	_ = e.pool.QueryRow(t.Context(), `SELECT id FROM cronhub.scripts WHERE slug='typed'`).Scan(&sid)
	list := e.get(e.p.listHandler(scriptVersionListSpec), e.scope, map[string]string{"id": sid.String()}, nil, nil)
	e.expect(list, 200, "")
	item := list.json["items"].([]any)[0].(map[string]any)
	params := item["parameters"].([]any)
	if len(params) != 4 || params[0].(map[string]any)["max_length"] != float64(1024) || params[3].(map[string]any)["default"] != false {
		t.Fatalf("stored contract %v", params)
	}

	// Quota: one counter row per scope, kept exactly by the writes; at the limit the write is 409.
	if n := e.count(`SELECT script_count*1000+version_count FROM cronhub.script_quota WHERE scope_id=$1`, e.scope); n != 2*1000+2 {
		t.Fatalf("quota counters %d", n)
	}
	var bytesUsed int
	_ = e.pool.QueryRow(t.Context(), `SELECT script_bytes FROM cronhub.script_quota WHERE scope_id=$1`, e.scope).Scan(&bytesUsed)
	if bytesUsed != len(max)+len("print(1)\n") {
		t.Fatalf("quota bytes %d", bytesUsed)
	}
	set := func(col string, v int64) {
		if _, err := e.pool.Exec(t.Context(), `UPDATE cronhub.script_quota SET `+col+`=$2 WHERE scope_id=$1`, e.scope, v); err != nil {
			t.Fatal(err)
		}
	}
	for col, limit := range map[string]int64{"script_count": maxScriptsPerScope, "version_count": maxVersionsPerScope, "script_bytes": maxScriptBytesScope - 3} {
		set(col, limit)
		r := e.write("create_script", uuid.Nil, 0, "", scriptBody("q"+col, "echo quota\n"), 409)
		e.expect(r, 409, "script_quota_exceeded")
		if e.count(`SELECT count(*) FROM cronhub.scripts WHERE slug=$1`, "q"+col) != 0 {
			t.Fatalf("%s: a refused write left a script", col)
		}
	}
	// Another scope has its own counters.
	e.write("create_script", uuid.Nil, 0, "", scriptBody("elsewhere", "echo x\n"), 200, withScope(e.other))
}

func TestScriptSecretGuardWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	secret := "wkmt_AbCdEf0123456789XYZ"
	r := e.write("create_script", uuid.Nil, 0, "", scriptBody("leaky", "echo hi\ncurl -H \"X: "+secret+"\" u\n"), 422)
	e.expect(r, 422, "script_contains_secret")
	if r.json["line"] != float64(2) || r.json["tier"] != "blocking" || strings.Contains(r.Body.String(), secret) {
		t.Fatalf("blocking answer %s", r.Body.String())
	}
	// The acknowledgement flag does not bypass the blocking tier.
	b := scriptBody("leaky", "AWS=AKIAIOSFODNN7EXAMPLE\n")
	b["acknowledge_secret_warning"] = true
	e.expect(e.write("create_script", uuid.Nil, 0, "", b, 422), 422, "script_contains_secret")
	e.expect(e.write("create_script", uuid.Nil, 0, "", scriptBody("leaky", "-----BEGIN RSA PRIVATE KEY-----\n"), 422), 422, "script_contains_secret")
	if e.count(`SELECT count(*) FROM cronhub.scripts`) != 0 || len(e.audit.entries) != 0 {
		t.Fatal("a refused write left rows or audit entries")
	}
	// A parameter must not carry a secret either.
	pb := scriptBody("param", "echo ok\n")
	pb["parameters"] = []map[string]any{{"name": "tok", "type": "string", "default": secret}}
	r = e.expect(e.write("create_script", uuid.Nil, 0, "", pb, 422), 422, "script_contains_secret")
	if r.json["pointer"] != "/parameters/0/default" || r.json["tier"] != "blocking" || strings.Contains(r.Body.String(), secret) {
		t.Fatalf("parameter secret: %s", r.Body.String())
	}

	// Warning tier: refused without the acknowledgement, with the lines and no value.
	warned := "echo start\nPASSWORD=$(cat /etc/db.pass)\necho done\nAPI_KEY=hunter2\n"
	r = e.write("create_script", uuid.Nil, 0, "", scriptBody("warn", warned), 422)
	e.expect(r, 422, "script_contains_secret")
	if r.json["tier"] != "warning" || fmt.Sprint(r.json["lines"]) != "[2 4]" || strings.Contains(r.Body.String(), "hunter2") {
		t.Fatalf("warning answer %s", r.Body.String())
	}
	if e.count(`SELECT count(*) FROM cronhub.scripts`) != 0 {
		t.Fatal("unacknowledged warning wrote a script")
	}
	// Acknowledged: the write succeeds and the acknowledgement, with the lines, is in the audit entry.
	b = scriptBody("warn", warned)
	b["acknowledge_secret_warning"] = true
	e.write("create_script", uuid.Nil, 0, "", b, 200)
	a := e.lastAudit()
	if a.Changes["secret_warning_acknowledged"] != true || fmt.Sprint(a.Changes["secret_warning_lines"]) != "[2 4]" {
		t.Fatalf("audit %+v", a.Changes)
	}
	// Acknowledging with nothing to acknowledge records nothing.
	b = scriptBody("clean", "echo clean\n")
	b["acknowledge_secret_warning"] = true
	e.write("create_script", uuid.Nil, 0, "", b, 200)
	if _, set := e.lastAudit().Changes["secret_warning_acknowledged"]; set {
		t.Fatal("an unneeded acknowledgement was audited")
	}
	// The guard runs on new versions as well.
	var id uuid.UUID
	_ = e.pool.QueryRow(t.Context(), `SELECT id FROM cronhub.scripts WHERE slug='clean'`).Scan(&id)
	e.expect(e.write("add_script_version", id, 0, `"v1"`, map[string]any{"interpreter": "bash", "content": "T=" + secret + "\n", "reason": "r"}, 422), 422, "script_contains_secret")
	e.expect(e.write("add_script_version", id, 0, `"v1"`, map[string]any{"interpreter": "bash", "content": "PASSWORD=x\n", "reason": "r"}, 422), 422, "script_contains_secret")
	ack := map[string]any{"interpreter": "bash", "content": "PASSWORD=x\n", "reason": "r", "acknowledge_secret_warning": true}
	e.write("add_script_version", id, 0, `"v1"`, ack, 200)
	if e.lastAudit().Changes["secret_warning_acknowledged"] != true {
		t.Fatal("acknowledgement of a new version not audited")
	}
}

func TestScriptPermissionsWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	content := "echo one\n"
	s := e.create("perm", content)
	content2 := "echo one\necho two\n"
	e.addVersion(s.ID, `"v1"`, content2)

	ids := map[string]string{"id": s.ID.String()}
	version := func(n int) map[string]string { return map[string]string{"id": s.ID.String(), "version": fmt.Sprint(n)} }
	diff := func() reply {
		return e.get(e.p.diffScriptVersions, e.scope, version(2), url.Values{"against": {"1"}}, nil)
	}

	// write holder: content and diff.
	e.denied = map[string]bool{"cronhub:approve": true}
	if r := e.readVersion(s.ID, 1, nil); r.Code != 200 || r.json["content"] != content || r.Header().Get("ETag") != `"sha256-`+digestOf(content)+`"` {
		t.Fatalf("write holder: %d %s etag %s", r.Code, r.Body.String(), r.Header().Get("ETag"))
	}
	e.expect(diff(), 200, "")
	// approve holder without write: the reviewer reads the source too.
	e.denied = map[string]bool{"cronhub:write": true}
	if r := e.readVersion(s.ID, 2, nil); r.Code != 200 || r.json["content"] != content2 {
		t.Fatalf("approve holder: %d %s", r.Code, r.Body.String())
	}
	e.expect(diff(), 200, "")
	// read-only (viewer): metadata and digests, never the code. The body has no content key, the ETag is its own.
	e.denied = map[string]bool{"cronhub:write": true, "cronhub:approve": true}
	r := e.readVersion(s.ID, 1, nil)
	e.expect(r, 200, "")
	if _, has := r.json["content"]; has || strings.Contains(r.Body.String(), "echo one") || r.json["sha256"] != digestOf(content) || r.json["size_bytes"] != float64(len(content)) ||
		r.json["interpreter"] != "bash" || r.Header().Get("ETag") != `"sha256-`+digestOf(content)+`-meta"` || r.Header().Get("Cache-Control") != "private, max-age=0" {
		t.Fatalf("viewer view %s %v", r.Body.String(), r.Header())
	}
	e.expect(diff(), 403, "permission_denied")
	// Lists and the script detail never carry source, for anyone.
	for name, h := range map[string]reply{
		"script list":  e.get(e.p.listHandler(scriptListSpec), e.scope, nil, nil, nil),
		"version list": e.get(e.p.listHandler(scriptVersionListSpec), e.scope, ids, nil, nil),
		"detail":       e.get(e.p.detailHandler("script", scriptDetailSQL, false), e.scope, ids, nil, nil),
	} {
		e.expect(h, 200, "")
		if strings.Contains(h.Body.String(), "echo") || strings.Contains(h.Body.String(), `"content"`) {
			t.Errorf("%s leaks source: %s", name, h.Body.String())
		}
	}
	// No read permission: 403 for every read, source or not.
	e.denied = map[string]bool{"cronhub:read": true}
	e.expect(e.readVersion(s.ID, 1, nil), 403, "permission_denied")
	e.expect(e.get(e.p.listHandler(scriptListSpec), e.scope, nil, nil, nil), 403, "permission_denied")
	// An Authz outage is 503, never a quiet "no source".
	e.denied = map[string]bool{}
	e.authzErr = fmt.Errorf("authz down")
	e.expect(e.readVersion(s.ID, 1, nil), 503, "unavailable")
	e.expect(diff(), 503, "unavailable")
	e.authzErr = nil

	// Writes: create/add/archive need cronhub:write, revoke needs cronhub:manage, each with an elevated session.
	before := len(e.audit.entries)
	e.denied = map[string]bool{"cronhub:write": true}
	e.expect(e.write("create_script", uuid.Nil, 0, "", scriptBody("nope", "echo\n"), 403), 403, "permission_denied")
	e.expect(e.write("add_script_version", s.ID, 0, `"v2"`, map[string]any{"interpreter": "bash", "content": "echo 3\n", "reason": "r"}, 403), 403, "permission_denied")
	e.expect(e.write("archive_script", s.ID, 0, `"v2"`, map[string]any{"reason": "r"}, 403), 403, "permission_denied")
	e.denied = map[string]bool{"cronhub:manage": true}
	e.expect(e.write("revoke_script_version", s.ID, 1, "", map[string]any{"reason": "bad"}, 403), 403, "permission_denied")
	if len(e.audit.entries) != before || e.count(`SELECT count(*) FROM cronhub.script_version_revocations`) != 0 || e.count(`SELECT count(*) FROM cronhub.scripts`) != 1 {
		t.Fatal("a denied write changed something")
	}
	// A write needs more than a read-only check: no elevated session is 403 as well (Human refuses it).
	e.denied = map[string]bool{}
	e.actor.SessionID = uuid.Nil
	e.expect(e.write("create_script", uuid.Nil, 0, "", scriptBody("nosession", "echo\n"), 403), 403, "permission_denied")
}

func TestScriptScopeIsolationWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	mine := e.create("mine", "echo mine\n")
	e.addVersion(mine.ID, `"v1"`, "echo mine 2\n")
	theirs := e.write("create_script", uuid.Nil, 0, "", scriptBody("theirs", "echo theirs\n"), 200, withScope(e.other))
	var other changed
	_ = json.Unmarshal(theirs.Body.Bytes(), &other)

	// Another scope's script is a 404 on every route, exactly like a missing one.
	missing := uuid.New()
	for _, id := range []uuid.UUID{other.ID, missing} {
		path := map[string]string{"id": id.String(), "version": "1"}
		e.expect(e.get(e.p.detailHandler("script", scriptDetailSQL, false), e.scope, path, nil, nil), 404, "not_found")
		e.expect(e.readVersion(id, 1, nil), 404, "not_found")
		e.expect(e.get(e.p.listHandler(scriptVersionListSpec), e.scope, path, nil, nil), 404, "not_found")
		e.expect(e.get(e.p.diffScriptVersions, e.scope, path, url.Values{"against": {"1"}}, nil), 404, "not_found")
		e.expect(e.write("add_script_version", id, 0, `"v1"`, map[string]any{"interpreter": "bash", "content": "echo x\n", "reason": "r"}, 404), 404, "not_found")
		e.expect(e.write("archive_script", id, 0, `"v1"`, map[string]any{"reason": "r"}, 404), 404, "not_found")
		e.expect(e.write("revoke_script_version", id, 1, "", map[string]any{"reason": "r"}, 404), 404, "not_found")
	}
	// The diff against a version that does not exist is 404 too.
	e.expect(e.get(e.p.diffScriptVersions, e.scope, map[string]string{"id": mine.ID.String(), "version": "2"}, url.Values{"against": {"7"}}, nil), 404, "not_found")
	e.expect(e.readVersion(mine.ID, 9, nil), 404, "not_found")
	if n := e.count(`SELECT count(*) FROM cronhub.script_versions WHERE script_id=$1`, other.ID); n != 1 {
		t.Fatalf("the other scope's script was touched (%d versions)", n)
	}
	// Lists show only the scope's own scripts, with their own quota.
	list := e.get(e.p.listHandler(scriptListSpec), e.scope, nil, url.Values{"include_total": {"true"}}, nil)
	e.expect(list, 200, "")
	if items := list.json["items"].([]any); len(items) != 1 || items[0].(map[string]any)["slug"] != "mine" || list.json["total_size"] != float64(1) {
		t.Fatalf("list %s", list.Body.String())
	}
	// A page token minted for one scope is refused in the other.
	e.create("second", "echo 2\n")
	page := e.get(e.p.listHandler(scriptListSpec), e.scope, nil, url.Values{"page_size": {"1"}}, nil)
	token, _ := page.json["next_page_token"].(string)
	if token == "" {
		t.Fatal("no next page token")
	}
	e.expect(e.get(e.p.listHandler(scriptListSpec), e.other, nil, url.Values{"page_size": {"1"}, "page_token": {token}}, nil), 400, "invalid_request")
	if e.count(`SELECT script_count FROM cronhub.script_quota WHERE scope_id=$1`, e.other) != 1 {
		t.Fatal("quota is not per scope")
	}
}

func TestScriptDiffAndVersionCachingWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	a := "#!/bin/bash\necho one\necho two\necho three\n"
	b := "#!/bin/bash\necho one\necho 2\necho three\necho four\n"
	s := e.create("diff", a)
	e.addVersion(s.ID, `"v1"`, b)
	path := func(n int) map[string]string { return map[string]string{"id": s.ID.String(), "version": fmt.Sprint(n)} }

	r := e.get(e.p.diffScriptVersions, e.scope, path(2), url.Values{"against": {"1"}}, nil)
	e.expect(r, 200, "")
	want := "--- v1\n+++ v2\n@@ -1,4 +1,5 @@\n #!/bin/bash\n echo one\n-echo two\n+echo 2\n echo three\n+echo four\n"
	if r.json["diff"] != want || r.json["additions"] != float64(2) || r.json["deletions"] != float64(1) || r.json["identical"] != false ||
		r.json["from_sha256"] != digestOf(a) || r.json["to_sha256"] != digestOf(b) || r.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("diff %s", r.Body.String())
	}
	// Backwards and against itself.
	if r := e.get(e.p.diffScriptVersions, e.scope, path(1), url.Values{"against": {"2"}}, nil); !strings.Contains(r.json["diff"].(string), "-echo four\n") {
		t.Fatalf("reverse diff %s", r.Body.String())
	}
	if r := e.get(e.p.diffScriptVersions, e.scope, path(2), url.Values{"against": {"2"}}, nil); r.json["identical"] != true || r.json["diff"] != "" {
		t.Fatalf("self diff %s", r.Body.String())
	}
	for name, q := range map[string]url.Values{"missing": nil, "text": {"against": {"x"}}, "zero": {"against": {"0"}}, "twice": {"against": {"1", "2"}}} {
		got := e.expect(e.get(e.p.diffScriptVersions, e.scope, path(2), q, nil), 422, "validation_failed")
		if p := got.json["errors"].([]any)[0].(map[string]any)["parameter"]; p != "against" {
			t.Errorf("%s: parameter %v", name, p)
		}
	}
	// An input the size limit allows is diffed (256 KiB each side, unrelated, bounded).
	big1 := strings.Repeat("a line of text number 1\n", 10000)
	big2 := strings.Repeat("another line of words 2\n", 10000)
	bs := e.create("big", big1)
	e.addVersion(bs.ID, `"v1"`, big2)
	if r := e.get(e.p.diffScriptVersions, e.scope, map[string]string{"id": bs.ID.String(), "version": "2"}, url.Values{"against": {"1"}}, nil); r.Code != 200 || r.json["additions"] != float64(10000) {
		t.Fatalf("big diff %d %.200s", r.Code, r.Body.String())
	}

	// ETag and 304: stable for the same bytes, validators by digest.
	r1 := e.readVersion(s.ID, 1, nil)
	tag := r1.Header().Get("ETag")
	if r1.Code != 200 || tag != `"sha256-`+digestOf(a)+`"` {
		t.Fatalf("etag %s", tag)
	}
	e.expect(e.readVersion(s.ID, 1, http.Header{"If-None-Match": {tag}}), 304, "")
	e.expect(e.readVersion(s.ID, 1, http.Header{"If-None-Match": {`"other", ` + tag}}), 304, "")
	e.expect(e.readVersion(s.ID, 1, http.Header{"If-None-Match": {`"other"`}}), 200, "")
	// The view without content has another validator, so a cached full view is never reused for a viewer.
	e.denied = map[string]bool{"cronhub:write": true, "cronhub:approve": true}
	e.expect(e.readVersion(s.ID, 1, http.Header{"If-None-Match": {tag}}), 200, "")
	e.denied = map[string]bool{}
	// Revocation, the one mutable part, changes the validator.
	e.write("revoke_script_version", s.ID, 1, "", map[string]any{"reason": "bad"}, 200)
	e.expect(e.readVersion(s.ID, 1, http.Header{"If-None-Match": {tag}}), 200, "")
	if got := e.readVersion(s.ID, 1, nil); got.Header().Get("ETag") != `"sha256-`+digestOf(a)+`-revoked"` || got.json["revoked"] != true {
		t.Fatalf("revoked view %v %v", got.Header(), got.json)
	}
	// Script detail: ETag "v<version>" and 304.
	det := e.get(e.p.detailHandler("script", scriptDetailSQL, false), e.scope, map[string]string{"id": s.ID.String()}, nil, nil)
	e.expect(det, 200, "")
	if det.Header().Get("ETag") != `"v2"` || det.json["latest_version_number"] != float64(2) || det.json["latest_sha256"] != digestOf(b) {
		t.Fatalf("detail %v %s", det.Header(), det.Body.String())
	}
	e.expect(e.get(e.p.detailHandler("script", scriptDetailSQL, false), e.scope, map[string]string{"id": s.ID.String()}, nil, http.Header{"If-None-Match": {`"v2"`}}), 304, "")
}

func TestScriptRevokeWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	s := e.create("rev", "echo 1\n")
	e.addVersion(s.ID, `"v1"`, "echo 2\n")

	e.write("revoke_script_version", s.ID, 1, "", map[string]any{"reason": ""}, 422)
	key := uuid.New()
	r := e.write("revoke_script_version", s.ID, 1, "", map[string]any{"reason": "contains a bug"}, 200, withKey(key))
	var out changed
	_ = json.Unmarshal(r.Body.Bytes(), &out)
	if out.VersionNumber != 1 || out.SHA256 != digestOf("echo 1\n") || out.ScriptVersionID == nil || out.Version != 2 {
		t.Fatalf("revoke answer %+v", out)
	}
	if a := e.lastAudit(); a.Action != "cronhub.revoke_script_version" || a.Reason != "contains a bug" || a.Changes["version_number"] != 1 || a.Changes["sha256"] != out.SHA256 {
		t.Fatalf("audit %+v", a)
	}
	// Replay is idempotent (no second audit entry); another revoke is script_revoked; irreversible.
	audits := len(e.audit.entries)
	e.write("revoke_script_version", s.ID, 1, "", map[string]any{"reason": "contains a bug"}, 200, withKey(key))
	if len(e.audit.entries) != audits {
		t.Fatal("replay audited again")
	}
	e.expect(e.write("revoke_script_version", s.ID, 1, "", map[string]any{"reason": "again"}, 409), 409, "script_revoked")
	e.expect(e.write("revoke_script_version", s.ID, 3, "", map[string]any{"reason": "no such"}, 404), 404, "not_found")
	e.write("revoke_script_version", s.ID, 0, "", map[string]any{"reason": "x"}, 400)

	// The listing shows the state; the script row, its version and the content are untouched.
	list := e.get(e.p.listHandler(scriptVersionListSpec), e.scope, map[string]string{"id": s.ID.String()}, nil, nil)
	items := list.json["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["version_number"] != float64(2) || items[0].(map[string]any)["revoked"] != false ||
		items[1].(map[string]any)["revoked"] != true || items[1].(map[string]any)["revoke_reason"] != "contains a bug" {
		t.Fatalf("listing %s", list.Body.String())
	}
	if got := e.readVersion(s.ID, 1, nil); got.json["content"] != "echo 1\n" {
		t.Fatal("revocation changed the content")
	}
	// A later version of a script with a revoked version is still allowed (the latest is not revoked).
	e.addVersion(s.ID, `"v2"`, "echo 3\n")
}

func TestScriptKeysetPagingWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	ids := map[string]uuid.UUID{}
	for i := 0; i < 5; i++ {
		slug := fmt.Sprintf("job-%d", 4-i) // created out of slug order: the list order is slug, not creation
		c := e.create(slug, fmt.Sprintf("echo %d\n", i))
		ids[slug] = c.ID
	}
	// A python script and an archived one for the filters.
	e.write("create_script", uuid.Nil, 0, "", map[string]any{"slug": "py", "name": "Py", "interpreter": "python3", "content": "print(1)\n", "reason": "r"}, 200)
	e.write("archive_script", ids["job-0"], 0, `"v1"`, map[string]any{"reason": "old"}, 200)

	collect := func(q url.Values) (slugs []string, total any) {
		t.Helper()
		token := ""
		for page := 0; page < 20; page++ {
			qq := url.Values{"page_size": {"2"}}
			for k, v := range q {
				qq[k] = v
			}
			if token != "" {
				qq.Set("page_token", token)
			}
			r := e.expect(e.get(e.p.listHandler(scriptListSpec), e.scope, nil, qq, nil), 200, "")
			for _, it := range r.json["items"].([]any) {
				slugs = append(slugs, it.(map[string]any)["slug"].(string))
			}
			if total == nil {
				total = r.json["total_size"]
			}
			token, _ = r.json["next_page_token"].(string)
			if token == "" {
				return slugs, total
			}
		}
		t.Fatal("paging did not end")
		return nil, nil
	}
	all, total := collect(url.Values{"include_total": {"true"}})
	if !slices.Equal(all, []string{"job-0", "job-1", "job-2", "job-3", "job-4", "py"}) || total != float64(6) {
		t.Fatalf("all = %v total %v", all, total)
	}
	if got, _ := collect(url.Values{"archived": {"true"}}); !slices.Equal(got, []string{"job-0"}) {
		t.Fatalf("archived = %v", got)
	}
	if got, _ := collect(url.Values{"archived": {"false"}, "interpreter": {"python3"}}); !slices.Equal(got, []string{"py"}) {
		t.Fatalf("python = %v", got)
	}
	if got, _ := collect(url.Values{"q": {"job-3"}}); !slices.Equal(got, []string{"job-3"}) {
		t.Fatalf("q = %v", got)
	}
	e.expect(e.get(e.p.listHandler(scriptListSpec), e.scope, nil, url.Values{"interpreter": {"perl"}}, nil), 422, "validation_failed")
	// A token is bound to its filters.
	first := e.get(e.p.listHandler(scriptListSpec), e.scope, nil, url.Values{"page_size": {"1"}}, nil)
	e.expect(e.get(e.p.listHandler(scriptListSpec), e.scope, nil, url.Values{"page_size": {"1"}, "archived": {"true"}, "page_token": {first.json["next_page_token"].(string)}}, nil), 400, "invalid_request")

	// Versions page newest first; the items are metadata only.
	id := ids["job-1"]
	e.addVersion(id, `"v1"`, "echo a\n")
	e.addVersion(id, `"v2"`, "echo b\n")
	var numbers []float64
	token := ""
	for page := 0; page < 5; page++ {
		q := url.Values{"page_size": {"1"}, "include_total": {"true"}}
		if token != "" {
			q.Set("page_token", token)
		}
		r := e.expect(e.get(e.p.listHandler(scriptVersionListSpec), e.scope, map[string]string{"id": id.String()}, q, nil), 200, "")
		for _, it := range r.json["items"].([]any) {
			m := it.(map[string]any)
			numbers = append(numbers, m["version_number"].(float64))
			if _, has := m["content"]; has || m["sha256"] == nil || m["interpreter"] == nil || m["size_bytes"] == nil || m["created_by"] == nil {
				t.Fatalf("version item %v", m)
			}
		}
		if r.json["total_size"] != float64(3) {
			t.Fatalf("total %v", r.json["total_size"])
		}
		if token, _ = r.json["next_page_token"].(string); token == "" {
			break
		}
	}
	if !slices.Equal(numbers, []float64{3, 2, 1}) {
		t.Fatalf("version order %v", numbers)
	}
}

func TestScriptConcurrentWritersWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	s := e.create("race", "echo 0\n")
	// Eight writers race on the same If-Match: the script row lock serializes them, one wins, the rest are 412,
	// and the version numbers stay a gapless sequence.
	const writers = 8
	codes := make([]int, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, _ := json.Marshal(map[string]any{"interpreter": "bash", "content": fmt.Sprintf("echo %d\n", i+1), "reason": "race"})
			r := httptest.NewRequest("POST", "/?scope_id="+e.scope.String(), bytes.NewReader(data)).WithContext(module.WithActor(context.Background(), e.actor))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Idempotency-Key", uuid.NewString())
			r.Header.Set("If-Match", `"v1"`)
			r.SetPathValue("id", s.ID.String())
			w := httptest.NewRecorder()
			e.p.humanChange(e.operation("add_script_version"))(w, r)
			codes[i] = w.Code
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		switch c {
		case 200:
			ok++
		case 412:
		default:
			t.Fatalf("status %d in %v", c, codes)
		}
	}
	if ok != 1 || e.count(`SELECT max(version_number) FROM cronhub.script_versions WHERE script_id=$1`, s.ID) != 2 ||
		e.count(`SELECT script_count*1000+version_count FROM cronhub.script_quota WHERE scope_id=$1`, e.scope) != 1002 {
		t.Fatalf("%d winners (%v)", ok, codes)
	}
}

func TestScriptHardeningWithPostgres(t *testing.T) {
	e := newScriptEnv(t)
	secret := "wkmt_AbCdEf0123456789XYZ"
	// Hidden characters in content are 422 /content (the full list is unit-tested in internal/scripts).
	for name, c := range map[string]string{"lone cr": "echo a\rb\n", "bidi": "echo \xe2\x80\xaeok\n", "esc": "echo \x1b[2K\n", "bom": "\xef\xbb\xbfecho\n"} {
		r := e.expect(e.write("create_script", uuid.Nil, 0, "", scriptBody("hid", c), 422), 422, "validation_failed")
		if p := r.json["errors"].([]any)[0].(map[string]any)["pointer"]; p != "/content" {
			t.Errorf("%s: pointer %v", name, p)
		}
	}
	// Name, description and a parameter pattern take the blocking tier, with the same problem shape.
	for pointer, mut := range map[string]func(map[string]any){
		"/name":        func(b map[string]any) { b["name"] = "n " + secret },
		"/description": func(b map[string]any) { b["description"] = "AKIAIOSFODNN7EXAMPLE" },
		"/parameters/0/pattern": func(b map[string]any) {
			b["parameters"] = []map[string]any{{"name": "a", "type": "string", "pattern": secret}}
		},
	} {
		b := scriptBody("sec", "echo ok\n")
		mut(b)
		r := e.expect(e.write("create_script", uuid.Nil, 0, "", b, 422), 422, "script_contains_secret")
		if r.json["pointer"] != pointer || r.json["tier"] != "blocking" || strings.Contains(r.Body.String(), secret) {
			t.Errorf("%s: %s", pointer, r.Body.String())
		}
	}
	if e.count(`SELECT count(*) FROM cronhub.scripts`) != 0 {
		t.Fatal("a refused write left a script")
	}
	// Hidden characters in the name, description and parameter text have their own pointers.
	for pointer, mut := range map[string]func(map[string]any){
		"/name":        func(b map[string]any) { b["name"] = "n" + string(rune(0x202e)) },
		"/description": func(b map[string]any) { b["description"] = "d" + string(rune(0x3164)) },
		"/parameters/0/description": func(b map[string]any) {
			b["parameters"] = []map[string]any{{"name": "a", "type": "boolean", "description": "x" + string(rune(0x200b))}}
		},
		"/parameters/0/default": func(b map[string]any) {
			b["parameters"] = []map[string]any{{"name": "a", "type": "string", "default": "x" + string(rune(0xe0020))}}
		},
		"/parameters/0/pattern": func(b map[string]any) {
			b["parameters"] = []map[string]any{{"name": "a", "type": "string", "pattern": "a" + string(rune(0x180b))}}
		},
		"/parameters/0/values/0": func(b map[string]any) {
			b["parameters"] = []map[string]any{{"name": "a", "type": "enum", "values": []string{"a" + string(rune(0xfe0f))}}}
		},
	} {
		b := scriptBody("hid2", "echo ok\n")
		mut(b)
		r := e.expect(e.write("create_script", uuid.Nil, 0, "", b, 422), 422, "validation_failed")
		if got := r.json["errors"].([]any)[0].(map[string]any)["pointer"]; got != pointer {
			t.Errorf("%s: pointer %v", pointer, got)
		}
	}
	// Vietnamese text with combining marks is fine.
	vn := scriptBody("viet", "echo ok\n")
	vn["name"], vn["description"] = "Sao l\u01b0u", "Ti\u1ebfng Vi\u1ec7t e"+string(rune(0x302))+string(rune(0x301))
	e.write("create_script", uuid.Nil, 0, "", vn, 200)
	// Job fields do not apply to a script operation.
	b := scriptBody("jobfield", "echo ok\n")
	b["mode"] = "manual"
	e.expect(e.write("create_script", uuid.Nil, 0, "", b, 422), 422, "validation_failed")
	b = scriptBody("settingfield", "echo ok\n")
	b["self_approval"] = "forbidden"
	r := e.expect(e.write("create_script", uuid.Nil, 0, "", b, 422), 422, "validation_failed")
	if got := r.json["errors"].([]any)[0].(map[string]any)["pointer"]; got != "/self_approval" {
		t.Errorf("self_approval on a script operation: pointer %v", got)
	}
	s := e.create("ok", "echo 1\n")
	e.write("archive_script", s.ID, 0, `"v1"`, map[string]any{"reason": "r", "env": "prod"}, 422)
	// A non-canonical script id on the versions list is refused.
	e.expect(e.get(e.p.listHandler(scriptVersionListSpec), e.scope, map[string]string{"id": strings.ToUpper(s.ID.String())}, nil, nil), 400, "invalid_request")

	// The diff is bounded: when every slot is busy the answer is 429, and it works again once one is free.
	e.addVersion(s.ID, `"v1"`, "echo 2\n")
	path := map[string]string{"id": s.ID.String(), "version": "2"}
	for i := 0; i < cap(diffSlots); i++ {
		diffSlots <- struct{}{}
	}
	e.expect(e.get(e.p.diffScriptVersions, e.scope, path, url.Values{"against": {"1"}}, nil), 429, "rate_limited")
	for i := 0; i < cap(diffSlots); i++ {
		<-diffSlots
	}
	e.expect(e.get(e.p.diffScriptVersions, e.scope, path, url.Values{"against": {"1"}}, nil), 200, "")
	if len(diffSlots) != 0 {
		t.Fatal("a diff leaked its slot")
	}
}

func TestAcquireDiffLimits(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	rel, ok := acquireDiff(a)
	if !ok {
		t.Fatal("first diff refused")
	}
	if _, ok := acquireDiff(a); ok {
		t.Fatal("a second concurrent diff of one actor was allowed")
	}
	var rels []func()
	for i := 0; i < cap(diffSlots)-1; i++ {
		r, ok := acquireDiff(uuid.New())
		if !ok {
			t.Fatalf("diff %d refused below the global cap", i)
		}
		rels = append(rels, r)
	}
	if _, ok := acquireDiff(b); ok {
		t.Fatal("global cap not enforced")
	}
	rel()
	rel2, ok := acquireDiff(a)
	if !ok {
		t.Fatal("slot not released")
	}
	rel2()
	for _, r := range rels {
		r()
	}
	if len(diffSlots) != 0 || len(diffActive) != 0 {
		t.Fatal("leaked slots")
	}
}
