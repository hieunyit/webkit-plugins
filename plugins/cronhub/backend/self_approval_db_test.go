package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Self-approval (managed-scripts ADR D4 revised, section 5). Everything here is deterministic: the permission set of
// every user is explicit and the only clock is the database's.

type selfApprovalFixture struct {
	t     *testing.T
	db    *pgxpool.Pool
	p     *Plugin
	audit *testControlAudit
	scope uuid.UUID
	// perms is what the fake Human grants per user; denyAfter, when positive, makes the n-th RequireInTx call of the next
	// request fail, which models a grant revoked while the transaction runs.
	perms     map[uuid.UUID]map[string]bool
	calls     int
	denyOnNth int
	runner    uuid.UUID
	owner     uuid.UUID // approve + publish + write
	editor    uuid.UUID // write only
	reviewer  uuid.UUID // approve + publish, never the author
}

func newSelfApprovalFixture(t *testing.T) *selfApprovalFixture {
	t.Helper()
	dsn := testdb.Reset(t)
	db, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	f := &selfApprovalFixture{t: t, db: db, audit: &testControlAudit{}, scope: uuid.New(), perms: map[uuid.UUID]map[string]bool{},
		owner: uuid.New(), editor: uuid.New(), reviewer: uuid.New()}
	all := map[string]bool{"cronhub:write": true, "cronhub:approve": true, "cronhub:publish": true, "cronhub:manage": true}
	f.perms[f.owner] = all
	f.perms[f.editor] = map[string]bool{"cronhub:write": true}
	f.perms[f.reviewer] = map[string]bool{"cronhub:approve": true, "cronhub:publish": true}
	machines := &testControlMachines{sa: uuid.New(), allow: true}
	f.p = &Plugin{deps: module.Deps{Tx: testControlTx{db}, DB: db, Audit: f.audit, Machines: machines, Human: module.HumanFunc(func(ctx context.Context, _ pgx.Tx, i module.HumanIntent) (module.HumanRef, error) {
		f.calls++
		a, _ := module.ActorFrom(ctx)
		if i.Scope == nil || i.Scope.ID != f.scope || !i.RequireElevated || !f.perms[a.ID][i.Permission] || (f.denyOnNth > 0 && f.calls == f.denyOnNth) {
			return module.HumanRef{}, module.ErrPermissionDenied
		}
		return module.HumanRef{UserID: a.ID, SessionID: a.SessionID}, nil
	})}}
	t.Cleanup(func() {
		_, _ = db.Exec(context.Background(), `DELETE FROM cronhub.scope_settings WHERE scope_id=$1`, f.scope)
	})

	f.call("settings", f.owner, uuid.Nil, uuid.Nil, `"v0"`, changeRequest{CatalogID: "system-check", CatalogVersion: "1", PolicyID: "standard", PolicyVersion: "1", Reason: "t"}, 200)
	// The runner is inserted directly: this test is about approval, not enrollment.
	f.runner = uuid.New()
	if _, err := db.Exec(t.Context(), `INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES($1,$2,'r','test')`, f.runner, f.scope); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO cronhub.runner_bindings(runner_id,service_account_id,generation,catalog) VALUES($1,gen_random_uuid(),1,'[{"task_id":"system-check","task_version":"1","policy_id":"standard","policy_version":"1"}]')`, f.runner); err != nil {
		t.Fatal(err)
	}
	return f
}

// call runs one human operation as user and returns the decoded Mutation and the raw response.
func (f *selfApprovalFixture) call(op string, user, id, rev uuid.UUID, version string, body any, want int) (changed, *httptest.ResponseRecorder) {
	f.t.Helper()
	var operation operation
	for _, o := range operations {
		if o.op == op {
			operation = o
		}
	}
	data, _ := json.Marshal(body)
	actor := module.Actor{SubjectType: "user", ID: user, SessionID: uuid.New()}
	r := httptest.NewRequest("POST", "/?scope_id="+f.scope.String(), bytes.NewReader(data)).WithContext(module.WithActor(f.t.Context(), actor))
	r.Header.Set("If-Match", version)
	r.Header.Set("Idempotency-Key", uuid.NewString())
	r.Header.Set("Content-Type", "application/json")
	if op == "settings" {
		r.Method = http.MethodPatch
		r.Header.Set("Content-Type", "application/merge-patch+json")
	}
	r.SetPathValue("id", id.String())
	r.SetPathValue("revision", rev.String())
	r = r.WithContext(context.WithValue(r.Context(), testReplayKey, true))
	w := httptest.NewRecorder()
	f.calls = 0
	f.p.humanChange(operation)(w, r)
	if w.Code != want {
		f.t.Fatalf("%s as %s: %d %s (want %d)", op, user, w.Code, w.Body.String(), want)
	}
	if strings.Contains(w.Body.String(), "self_action_forbidden") {
		f.t.Fatalf("%s: self_action_forbidden must never be returned: %s", op, w.Body.String())
	}
	var out changed
	if want == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			f.t.Fatal(err)
		}
	}
	return out, w
}

func (f *selfApprovalFixture) draft(author uuid.UUID) changed {
	f.t.Helper()
	req := changeRequest{Env: "test", Slug: "job-" + uuid.NewString()[:8], CatalogID: "system-check", CatalogVersion: "1", PolicyID: "standard", PolicyVersion: "1",
		Mode: "manual", TargetIDs: []uuid.UUID{f.runner}, Reason: "t"}
	j, _ := f.call("create_job", author, uuid.Nil, uuid.Nil, "", req, 200)
	return j
}

func (f *selfApprovalFixture) approval(revision uuid.UUID) (kind string, authored bool, n int) {
	f.t.Helper()
	if err := f.db.QueryRow(f.t.Context(), `SELECT count(*) FROM cronhub.job_approvals WHERE revision_id=$1`, revision).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	if n > 0 {
		if err := f.db.QueryRow(f.t.Context(), `SELECT approval_kind,script_author_approved FROM cronhub.job_approvals WHERE revision_id=$1`, revision).Scan(&kind, &authored); err != nil {
			f.t.Fatal(err)
		}
	}
	return
}

func (f *selfApprovalFixture) actions() []string {
	var out []string
	for _, e := range f.audit.entries {
		out = append(out, e.Action)
	}
	return out
}

func TestSelfApprovalByApprover(t *testing.T) {
	f := newSelfApprovalFixture(t)
	reason := changeRequest{Reason: "t"}

	// An owner approves and publishes their own revision: labelled self, separate audit action, label copied to publish.
	job := f.draft(f.owner)
	f.audit.entries = nil
	approved, _ := f.call("approve", f.owner, job.ID, *job.Revision, `"v1"`, reason, 200)
	if approved.ApprovalKind != "self" || approved.ScriptAuthorApproved == nil || *approved.ScriptAuthorApproved {
		t.Fatalf("approve result = %+v", approved)
	}
	if kind, authored, n := f.approval(*job.Revision); n != 1 || kind != "self" || authored {
		t.Fatalf("stored approval = %q %v %d", kind, authored, n)
	}
	if got := f.actions(); !slices.Equal(got, []string{"cronhub.self_approve"}) {
		t.Fatalf("audit actions = %v, want only cronhub.self_approve", got)
	}
	if e := f.audit.entries[0]; e.Changes["approval_kind"] != "self" || e.Changes["script_author_approved"] != false {
		t.Fatalf("self_approve fields = %v", e.Changes)
	}
	published, _ := f.call("publish", f.owner, job.ID, *job.Revision, `"v2"`, reason, 200)
	if published.ApprovalKind != "self" {
		t.Fatalf("publish result = %+v", published)
	}
	last := f.audit.entries[len(f.audit.entries)-1]
	if last.Action != "cronhub.publish" || last.Changes["approval_kind"] != "self" {
		t.Fatalf("publish audit = %s %v", last.Action, last.Changes)
	}

	// An independent approval keeps the old action and is labelled independent; publish copies that.
	other := f.draft(f.owner)
	f.audit.entries = nil
	f.call("approve", f.reviewer, other.ID, *other.Revision, `"v1"`, reason, 200)
	if kind, _, _ := f.approval(*other.Revision); kind != "independent" {
		t.Fatalf("approval kind = %q, want independent", kind)
	}
	f.call("publish", f.reviewer, other.ID, *other.Revision, `"v2"`, reason, 200)
	if got := f.actions(); !slices.Equal(got, []string{"cronhub.approve", "cronhub.publish"}) {
		t.Fatalf("audit actions = %v", got)
	}
	if f.audit.entries[0].Changes["approval_kind"] != "independent" || f.audit.entries[1].Changes["approval_kind"] != "independent" {
		t.Fatalf("audit fields = %v %v", f.audit.entries[0].Changes, f.audit.entries[1].Changes)
	}
}

func TestSelfApprovalRefusals(t *testing.T) {
	f := newSelfApprovalFixture(t)
	reason := changeRequest{Reason: "t"}
	job := f.draft(f.editor)

	// The editor has no approve permission: 403 at the permission check, nothing written, never self_action_forbidden.
	f.call("approve", f.editor, job.ID, *job.Revision, `"v1"`, reason, 403)
	if _, _, n := f.approval(*job.Revision); n != 0 {
		t.Fatal("approval written for a user without cronhub:approve")
	}

	// A token (service account) actor is refused even with the permission.
	f.perms[f.owner]["cronhub:approve"] = true
	token := module.Actor{SubjectType: "service_account", ID: f.owner, SessionID: uuid.New()}
	r := httptest.NewRequest("POST", "/?scope_id="+f.scope.String(), strings.NewReader(`{"reason":"t"}`)).WithContext(module.WithActor(t.Context(), token))
	r.Header.Set("If-Match", `"v1"`)
	r.Header.Set("Idempotency-Key", uuid.NewString())
	r.SetPathValue("id", job.ID.String())
	r.SetPathValue("revision", job.Revision.String())
	w := httptest.NewRecorder()
	for _, o := range operations {
		if o.op == "approve" {
			f.p.humanChange(o)(w, r)
		}
	}
	if w.Code != 403 {
		t.Fatalf("token approve = %d %s", w.Code, w.Body.String())
	}

	// Approve permission revoked between drafting and approving: 403, nothing written.
	owned := f.draft(f.owner)
	delete(f.perms[f.owner], "cronhub:approve")
	f.call("approve", f.owner, owned.ID, *owned.Revision, `"v1"`, reason, 403)
	if _, _, n := f.approval(*owned.Revision); n != 0 {
		t.Fatal("approval written after the grant was revoked")
	}
	f.perms[f.owner]["cronhub:approve"] = true

	// Revoked while the transaction runs (the second RequireInTx, after the write): rolled back, nothing written, no audit.
	f.audit.entries = nil
	f.denyOnNth = 2
	f.call("approve", f.owner, owned.ID, *owned.Revision, `"v1"`, reason, 403)
	f.denyOnNth = 0
	if _, _, n := f.approval(*owned.Revision); n != 0 {
		t.Fatal("approval survived a mid-transaction revocation")
	}
	var version int
	if err := f.db.QueryRow(t.Context(), `SELECT version FROM cronhub.jobs WHERE id=$1`, owned.ID).Scan(&version); err != nil || version != 1 {
		t.Fatalf("job version = %d (%v), want 1", version, err)
	}
	// With the grant intact the same revision can be self-approved (a super admin holds every permission the same way).
	f.call("approve", f.owner, owned.ID, *owned.Revision, `"v1"`, reason, 200)
	if kind, _, _ := f.approval(*owned.Revision); kind != "self" {
		t.Fatalf("kind = %q", kind)
	}
	// A second decision on the same revision is a plain state conflict.
	f.call("approve", f.reviewer, owned.ID, *owned.Revision, `"v2"`, reason, 409)
}

func TestScriptAuthorApprovedLabel(t *testing.T) {
	f := newSelfApprovalFixture(t)
	ctx := t.Context()
	author, approver := f.owner, f.reviewer
	script, v1, v2 := uuid.New(), uuid.New(), uuid.New()
	digest := func(s string) []byte { d := sha256.Sum256([]byte(s)); return d[:] }
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.db.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	mustExec(`INSERT INTO cronhub.scripts(id,scope_id,slug,name,created_by,created_at,create_reason) VALUES($1,$2,'s','S',$3,now(),'t')`, script, f.scope, author)
	// v1 written by the author, v2 written by the approver.
	mustExec(`INSERT INTO cronhub.script_versions(id,script_id,version_number,content,sha256,interpreter,created_by,created_at,reason) VALUES($1,$2,1,'a',$3,'bash',$4,now(),'t')`, v1, script, digest("a"), author)
	mustExec(`INSERT INTO cronhub.script_versions(id,script_id,version_number,content,sha256,interpreter,created_by,created_at,reason) VALUES($1,$2,2,'b',$3,'bash',$4,now(),'t')`, v2, script, digest("b"), approver)

	job := f.draft(author) // gives the job and a catalog revision 1
	scriptRevision := func(n int, version uuid.UUID, sum string) uuid.UUID {
		id := uuid.New()
		mustExec(`INSERT INTO cronhub.job_revisions(id,job_id,revision_number,task_kind,script_version_id,script_digest,policy_id,policy_version,schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason)
 VALUES($1,$2,$3,'script',$4,$5,'standard','1',NULL,NULL,'manual','pinned',ARRAY[$6::uuid],$7,now(),'t')`, id, job.ID, n, version, digest(sum), f.runner, author)
		return id
	}
	check := func(revision uuid.UUID, user uuid.UUID) bool {
		t.Helper()
		var got bool
		err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) (e error) {
			got, e = introducesOwnScript(ctx, tx, job.ID, revision, user)
			return
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	r1 := scriptRevision(2, v1, "a")
	r2 := scriptRevision(3, v2, "b")
	if !check(r1, author) || check(r1, approver) {
		t.Fatal("v1 was written by the author only")
	}
	if !check(r2, approver) || check(r2, author) {
		t.Fatal("v2 was written by the approver only")
	}
	// Once r1 is the active revision, re-approving the same version introduces nothing new.
	mustExec(`INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,now(),'t')`, job.ID, r1, author)
	mustExec(`INSERT INTO cronhub.job_approvals(job_id,revision_id,revision_author,decision,decided_by,decided_at,reason,approval_kind) VALUES($1,$2,$3,'approve',$4,now(),'t','independent')`, job.ID, r1, author, approver)
	mustExec(`INSERT INTO cronhub.job_publications(job_id,revision_id,published_by,published_at,reason) VALUES($1,$2,$3,now(),'t')`, job.ID, r1, author)
	mustExec(`UPDATE cronhub.jobs SET active_revision_id=$2 WHERE id=$1`, job.ID, r1)
	if check(r1, author) {
		t.Fatal("the version of the active revision is not introduced")
	}
	if !check(r2, approver) {
		t.Fatal("a new version written by the approver is still introduced")
	}
	// A catalog revision introduces no script.
	if check(*job.Revision, author) {
		t.Fatal("catalog revision introduced a script")
	}
	mustExec(`INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,now(),'t')`, job.ID, r2, author)
	// The label can be stored and read back through the revision list and the approval_kind filter.
	mustExec(`INSERT INTO cronhub.job_approvals(job_id,revision_id,revision_author,decision,decided_by,decided_at,reason,approval_kind,script_author_approved) VALUES($1,$2,$3,'approve',$4,now(),'t','independent',true)`, job.ID, r2, author, approver)
	var got bool
	if err := f.db.QueryRow(ctx, `SELECT script_author_approved FROM cronhub.job_approvals WHERE revision_id=$1`, r2).Scan(&got); err != nil || !got {
		t.Fatalf("script_author_approved = %v (%v)", got, err)
	}
	// Publish recomputes against the then-active revision: v2 is active, X (rev 4, v2) is approved by its author
	// (false at approval), a rollback to v1 (rev 3) is published, and then X introduces v2 (true at publish).
	mustExec(`INSERT INTO cronhub.job_publications(job_id,revision_id,published_by,published_at,reason) VALUES($1,$2,$3,now(),'t')`, job.ID, r2, author)
	mustExec(`UPDATE cronhub.jobs SET active_revision_id=$2 WHERE id=$1`, job.ID, r2)
	x := scriptRevision(4, v2, "b")
	mustExec(`INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,now(),'t')`, job.ID, x, author)
	mustExec(`INSERT INTO cronhub.job_approvals(job_id,revision_id,revision_author,decision,decided_by,decided_at,reason,approval_kind,script_author_approved) VALUES($1,$2,$3,'approve',$4,now(),'t','independent',false)`, job.ID, x, author, approver)
	publish := func() (string, bool) {
		t.Helper()
		var kind string
		var own bool
		err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) (e error) { kind, own, e = publishLabels(ctx, tx, job.ID, x); return })
		if err != nil {
			t.Fatal(err)
		}
		return kind, own
	}
	if k, own := publish(); k != "independent" || own {
		t.Fatalf("with v2 active: %s %v", k, own)
	}
	mustExec(`UPDATE cronhub.jobs SET active_revision_id=$2 WHERE id=$1`, job.ID, r1)
	if k, own := publish(); k != "independent" || !own {
		t.Fatalf("after the rollback to v1: %s %v, want true", k, own)
	}
	var stored bool
	if err := f.db.QueryRow(ctx, `SELECT script_author_approved FROM cronhub.job_approvals WHERE revision_id=$1`, x).Scan(&stored); err != nil || stored {
		t.Fatalf("approval-time label changed: %v %v", stored, err)
	}
	mustExec(`UPDATE cronhub.jobs SET active_revision_id=$2 WHERE id=$1`, job.ID, r2)
}

func TestApprovalKindReadsAndFilter(t *testing.T) {
	f := newSelfApprovalFixture(t)
	reason := changeRequest{Reason: "t"}
	selfJob := f.draft(f.owner)
	f.call("approve", f.owner, selfJob.ID, *selfJob.Revision, `"v1"`, reason, 200)
	indJob := f.draft(f.owner)
	f.call("approve", f.reviewer, indJob.ID, *indJob.Revision, `"v1"`, reason, 200)
	pending := f.draft(f.owner)
	// Authorize reads for any user: Authz is not part of what is tested here.
	f.p.deps.Authz = scopedTestAuthz{allowed: map[uuid.UUID]bool{f.scope: true}}
	f.p.deps.Pages = pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))

	get := func(handler http.HandlerFunc, path string, values map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path+"?scope_id="+f.scope.String(), nil).WithContext(module.WithActor(t.Context(), module.Actor{SubjectType: "user", ID: f.owner, SessionID: uuid.New()}))
		q := r.URL.Query()
		for k, v := range values {
			if k == "id" || k == "revision" {
				r.SetPathValue(k, v)
			} else {
				q.Set(k, v)
			}
		}
		r.URL.RawQuery = q.Encode()
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	type listBody struct {
		Items []struct {
			ID                 uuid.UUID `json:"id"`
			ApprovalKind       *string   `json:"approval_kind"`
			LatestApprovalKind *string   `json:"latest_approval_kind"`
			Script             *bool     `json:"script_author_approved"`
		} `json:"items"`
	}
	jobs := get(f.p.listHandler(listSpecFor("jobs")), "/cronhub/jobs", map[string]string{"approval_kind": "self"})
	var jb listBody
	if jobs.Code != 200 || json.Unmarshal(jobs.Body.Bytes(), &jb) != nil || len(jb.Items) != 1 || jb.Items[0].ID != selfJob.ID || *jb.Items[0].LatestApprovalKind != "self" {
		t.Fatalf("jobs?approval_kind=self = %d %s", jobs.Code, jobs.Body.String())
	}
	all := get(f.p.listHandler(listSpecFor("jobs")), "/cronhub/jobs", nil)
	var ab listBody
	_ = json.Unmarshal(all.Body.Bytes(), &ab)
	kinds := map[uuid.UUID]*string{}
	for _, it := range ab.Items {
		kinds[it.ID] = it.LatestApprovalKind
	}
	if len(kinds) != 3 || kinds[pending.ID] != nil || *kinds[indJob.ID] != "independent" {
		t.Fatalf("job list kinds = %v", kinds)
	}
	if bad := get(f.p.listHandler(listSpecFor("jobs")), "/cronhub/jobs", map[string]string{"approval_kind": "maybe"}); bad.Code != 422 {
		t.Fatalf("invalid approval_kind = %d", bad.Code)
	}
	revs := get(f.p.readJobRevisions(false), "/cronhub/jobs/x/revisions", map[string]string{"id": selfJob.ID.String(), "approval_kind": "self"})
	var rb listBody
	if revs.Code != 200 || json.Unmarshal(revs.Body.Bytes(), &rb) != nil || len(rb.Items) != 1 || *rb.Items[0].ApprovalKind != "self" || rb.Items[0].Script == nil || *rb.Items[0].Script {
		t.Fatalf("revisions?approval_kind=self = %d %s", revs.Code, revs.Body.String())
	}
	none := get(f.p.readJobRevisions(false), "/cronhub/jobs/x/revisions", map[string]string{"id": indJob.ID.String(), "approval_kind": "self"})
	rb = listBody{}
	if none.Code != 200 || json.Unmarshal(none.Body.Bytes(), &rb) != nil || len(rb.Items) != 0 {
		t.Fatalf("independent job listed under self: %s", none.Body.String())
	}
	detail := get(f.p.readJobRevisions(true), "/x", map[string]string{"id": selfJob.ID.String(), "revision": selfJob.Revision.String()})
	if detail.Code != 200 || !strings.Contains(detail.Body.String(), `"approval_kind": "self"`) && !strings.Contains(detail.Body.String(), `"approval_kind":"self"`) {
		t.Fatalf("revision detail = %d %s", detail.Code, detail.Body.String())
	}
}

// The stable code stays registered for old clients but nothing in the plugin produces it any more.
func TestSelfActionForbiddenIsNeverProduced(t *testing.T) {
	for _, err := range []error{errInput, errUnavailable, errIdempotencyReused, pgx.ErrNoRows, module.ErrPermissionDenied} {
		if p := toProblem(err); strings.Contains(p.Error(), "self_action_forbidden") {
			t.Fatalf("%v mapped to self_action_forbidden", err)
		}
	}
}
