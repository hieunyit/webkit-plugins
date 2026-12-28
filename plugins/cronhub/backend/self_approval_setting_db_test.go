package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// The workspace setting self_approval (control_approval.go). The fixture is the one of self_approval_db_test.go.

type settingFixture struct {
	*selfApprovalFixture
	scriptAuthor uuid.UUID // write + approve + publish, writes the script versions
}

func newSettingFixture(t *testing.T) *settingFixture {
	t.Helper()
	f := &settingFixture{selfApprovalFixture: newSelfApprovalFixture(t), scriptAuthor: uuid.New()}
	f.perms[f.scriptAuthor] = map[string]bool{"cronhub:write": true, "cronhub:approve": true, "cronhub:publish": true}
	f.perms[f.owner]["cronhub:run"] = true
	return f
}

func (f *settingFixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(f.t.Context(), q, args...); err != nil {
		f.t.Fatalf("%v\n%s", err, q)
	}
}

func (f *settingFixture) stored() (value string, version int) {
	f.t.Helper()
	if err := f.db.QueryRow(f.t.Context(), `SELECT self_approval,version FROM cronhub.scope_settings WHERE scope_id=$1`, f.scope).Scan(&value, &version); err != nil {
		f.t.Fatal(err)
	}
	return
}

func (f *settingFixture) settings(value *string, want int) *httptest.ResponseRecorder {
	f.t.Helper()
	_, version := f.stored()
	body := changeRequest{CatalogID: "system-check", CatalogVersion: "1", PolicyID: "standard", PolicyVersion: "1", SelfApproval: value, Reason: "t"}
	_, w := f.call("settings", f.owner, uuid.Nil, uuid.Nil, fmt.Sprintf(`"v%d"`, version), body, want)
	return w
}

func (f *settingFixture) set(value string) {
	f.t.Helper()
	f.settings(&value, 200)
}

// binding gives runner the heartbeat state of one of the root kinds. Every kind can also run managed scripts.
func (f *settingFixture) binding(runner uuid.UUID, kind string) {
	f.t.Helper()
	entry := `{"task_id":"system-check","task_version":"1","policy_id":"standard","policy_version":"1"}`
	capabilities, profile := []string{managedScriptCapability}, `{"interpreters":["bash"],"accounts":["app"],"root":true}`
	switch kind {
	case "plain": // never opted in to root: no root member
		profile = `{"interpreters":["bash"],"accounts":["app"]}`
	case "root": // marks the catalog entry as root
		entry = strings.TrimSuffix(entry, "}") + `,"root":true}`
		capabilities = append(capabilities, catalogRootCapability)
	case "root_off": // opted in, can mark, root not offered now (root directory refused), marks nothing
		capabilities = append(capabilities, catalogRootCapability)
		profile = `{"interpreters":["bash"],"accounts":["app"],"root":false}`
	case "marks_none": // opted in to root, can mark, and did not mark this entry
		capabilities = append(capabilities, catalogRootCapability)
	case "withheld": // the runner withholds the root entry: it left the catalog and profile.root_withheld_tasks names it
		entry = ""
		capabilities = append(capabilities, catalogRootCapability, rootWithheldCapability)
		profile = `{"interpreters":["bash"],"accounts":["app"],"root":false,"root_withheld":"deny_root","root_withheld_tasks":[{"task_id":"system-check","task_version":"1","policy_id":"standard","policy_version":"1"}]}`
	case "no_profile": // a binding row with an empty profile and no catalog (a binding that has not sent an accepted heartbeat)
		profile = `{}`
	default:
		f.t.Fatalf("binding kind %q", kind)
	}
	f.exec(`UPDATE cronhub.runner_bindings SET catalog=$2::jsonb,capabilities=$3,profile=$4::jsonb WHERE runner_id=$1`, runner, "["+entry+"]", capabilities, profile)
}

func (f *settingFixture) secondRunner(kind string) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	f.exec(`INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES($1,$2,$3,'test')`, id, f.scope, "r-"+id.String()[:8])
	f.exec(`INSERT INTO cronhub.runner_bindings(runner_id,service_account_id,generation) VALUES($1,gen_random_uuid(),1)`, id)
	f.binding(id, kind)
	return id
}

func (f *settingFixture) scriptVersion() uuid.UUID {
	f.t.Helper()
	created, _ := f.call("create_script", f.scriptAuthor, uuid.Nil, uuid.Nil, "", changeRequest{Slug: "s-" + uuid.NewString()[:8], Name: "S",
		Interpreter: "bash", Content: "echo " + uuid.NewString()[:8] + "\n", Reason: "t"}, 200)
	return *created.ScriptVersionID
}

func (f *settingFixture) scriptDraft(author, version uuid.UUID, runAs string) changed {
	f.t.Helper()
	j, _ := f.call("create_job", author, uuid.Nil, uuid.Nil, "", changeRequest{Env: "test", Slug: "job-" + uuid.NewString()[:8], TaskKind: taskKindScript,
		ScriptVersionID: &version, RunAs: runAs, PolicyID: "standard", PolicyVersion: "1", Mode: "manual", TargetIDs: []uuid.UUID{f.runner}, Reason: "t"}, 200)
	return j
}

func (f *settingFixture) approve(user uuid.UUID, job changed, want int) *httptest.ResponseRecorder {
	f.t.Helper()
	_, w := f.call("approve", user, job.ID, *job.Revision, `"v1"`, changeRequest{Reason: "t"}, want)
	if want == 409 {
		wantCode(f.t, w, codeIndependentApproval)
	}
	return w
}

func wantCode(t *testing.T, w *httptest.ResponseRecorder, code string) {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.Code != code {
		t.Fatalf("problem code = %q (%v), want %q: %s", p.Code, err, code, w.Body.String())
	}
}

func TestSelfApprovalSettingApproveMatrix(t *testing.T) {
	f := newSettingFixture(t)
	kinds := []struct {
		name, binding, runAs string // runAs "" is a catalog revision
		privileged           bool
	}{
		{"script", "plain", "app", true},
		{"root script", "marks_none", runAsRoot, true},
		{"catalog", "plain", "", false},
		{"catalog on a root machine that marks other entries", "marks_none", "", false},
		{"root catalog", "root", "", true},
		{"root machine with root not offered now and no root entry", "root_off", "", false},
		{"empty profile", "no_profile", "", false}, // nothing is known about root
	}
	for _, setting := range selfApprovalValues {
		f.set(setting)
		for _, k := range kinds {
			for _, actor := range []string{"author", "script author", "independent"} {
				name := setting + "/" + k.name + "/" + actor
				f.binding(f.runner, k.binding)
				var job changed
				if k.runAs != "" {
					job = f.scriptDraft(f.owner, f.scriptVersion(), k.runAs)
				} else {
					job = f.draft(f.owner)
				}
				user := map[string]uuid.UUID{"author": f.owner, "script author": f.scriptAuthor, "independent": f.reviewer}[actor]
				required := setting == selfApprovalForbidden || (setting == selfApprovalForbiddenPrivileged && k.privileged)
				// For a catalog revision the script author is just another person, hence independent.
				refused := required && (actor == "author" || (actor == "script author" && k.runAs != ""))
				want := 200
				if refused {
					want = 409
				}
				f.audit.entries = nil
				t.Logf("case %s: want %d", name, want)
				f.approve(user, job, want)
				kind, _, n := f.approval(*job.Revision)
				if refused && (n != 0 || len(f.audit.entries) != 0) {
					t.Fatalf("%s: a refused approval left %d rows and audit %v", name, n, f.actions())
				}
				if !refused && (n != 1 || (kind == approvalSelf) != (actor == "author")) {
					t.Fatalf("%s: stored %q %d", name, kind, n)
				}
			}
		}
	}
}

// One root target among several makes the revision privileged.
func TestSelfApprovalSettingAnyRootTarget(t *testing.T) {
	f := newSettingFixture(t)
	f.set(selfApprovalForbiddenPrivileged)
	for _, kind := range []string{"root"} {
		f.binding(f.runner, "plain")
		other := f.secondRunner(kind)
		job, _ := f.call("create_job", f.owner, uuid.Nil, uuid.Nil, "", changeRequest{Env: "test", Slug: "fan-" + kind, CatalogID: "system-check", CatalogVersion: "1",
			PolicyID: "standard", PolicyVersion: "1", Mode: "manual", TargetIDs: []uuid.UUID{f.runner, other}, Reason: "t"}, 200)
		f.approve(f.owner, job, 409)
		f.approve(f.reviewer, job, 200)
	}
}

func TestSelfApprovalSettingPublishAfterTightening(t *testing.T) {
	f := newSettingFixture(t)
	reason := changeRequest{Reason: "t"}
	f.binding(f.runner, "plain")
	publish := func(user uuid.UUID, job changed, version string, want int) {
		t.Helper()
		_, w := f.call("publish", user, job.ID, *job.Revision, version, reason, want)
		if want == 409 {
			wantCode(t, w, codeIndependentApproval)
		}
	}
	// Under the default: a published self-approved job, then approved and unpublished revisions of each shape.
	running := f.draft(f.owner)
	f.approve(f.owner, running, 200)
	publish(f.owner, running, `"v2"`, 200)
	selfApproved := f.draft(f.owner)
	f.approve(f.owner, selfApproved, 200)
	independent := f.draft(f.owner)
	f.approve(f.reviewer, independent, 200)
	script := f.scriptDraft(f.owner, f.scriptVersion(), "app")
	f.approve(f.scriptAuthor, script, 200)

	f.set(selfApprovalForbiddenPrivileged)
	publish(f.reviewer, script, `"v2"`, 409) // approved by the author of the script version
	f.binding(f.runner, "root")              // the entry turns root between approval and publication
	publish(f.reviewer, selfApproved, `"v2"`, 409)
	f.binding(f.runner, "plain")
	f.set(selfApprovalForbidden)
	publish(f.reviewer, selfApproved, `"v2"`, 409) // whoever publishes, the stored approval counts
	publish(f.owner, independent, `"v2"`, 200)     // the author may publish an independent approval
	var active *uuid.UUID
	var publications int
	if err := f.db.QueryRow(t.Context(), `SELECT active_revision_id,(SELECT count(*) FROM cronhub.job_publications WHERE job_id=$1) FROM cronhub.jobs WHERE id=$1`, selfApproved.ID).Scan(&active, &publications); err != nil || active != nil || publications != 0 {
		t.Fatalf("a refused publication left %v %d %v", active, publications, err)
	}
	// The job published before the tightening keeps its revision and still runs.
	f.call("run", f.owner, running.ID, uuid.Nil, `"v3"`, reason, 200)
	if err := f.db.QueryRow(t.Context(), `SELECT active_revision_id FROM cronhub.jobs WHERE id=$1`, running.ID).Scan(&active); err != nil || active == nil || *active != *running.Revision {
		t.Fatalf("published job changed: %v %v", active, err)
	}
	// Under forbidden_privileged a self-approved plain catalog revision can be published.
	f.set(selfApprovalForbiddenPrivileged)
	publish(f.owner, selfApproved, `"v2"`, 200)
}

func TestSelfApprovalSettingRollbackAfterTightening(t *testing.T) {
	f := newSettingFixture(t)
	reason := changeRequest{Reason: "t"}
	f.binding(f.runner, "plain")
	job := f.draft(f.owner)
	f.approve(f.owner, job, 200)
	f.call("publish", f.owner, job.ID, *job.Revision, `"v2"`, reason, 200)
	second, _ := f.call("revise", f.owner, job.ID, uuid.Nil, `"v3"`, changeRequest{CatalogID: "system-check", CatalogVersion: "1", PolicyID: "standard", PolicyVersion: "1",
		Mode: "manual", TargetIDs: []uuid.UUID{f.runner}, Reason: "t"}, 200)
	f.call("approve", f.owner, job.ID, *second.Revision, `"v4"`, reason, 200)
	f.call("publish", f.owner, job.ID, *second.Revision, `"v5"`, reason, 200)
	f.set(selfApprovalForbidden)

	// A rollback is a new unapproved revision, so the current setting applies to its approval.
	back, _ := f.call("rollback", f.owner, job.ID, *job.Revision, `"v6"`, reason, 200)
	_, w := f.call("approve", f.owner, job.ID, *back.Revision, `"v7"`, reason, 409)
	wantCode(t, w, codeIndependentApproval)
	_, w = f.call("publish", f.owner, job.ID, *back.Revision, `"v7"`, reason, 409)
	wantCode(t, w, "invalid_state_transition") // not approved
	f.call("approve", f.reviewer, job.ID, *back.Revision, `"v7"`, reason, 200)
	f.call("publish", f.owner, job.ID, *back.Revision, `"v8"`, reason, 200)
}

func TestSelfApprovalSettingWrites(t *testing.T) {
	f := newSettingFixture(t)
	read := func(scope uuid.UUID) string {
		t.Helper()
		var v string
		if err := f.db.QueryRow(t.Context(), "SELECT item.self_approval FROM ("+selectSettings+") item", scope).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	lastAudit := func(previous, current string) {
		t.Helper()
		e := f.audit.entries[len(f.audit.entries)-1]
		if e.Action != "cronhub.settings" || e.Changes["previous_self_approval"] != previous || e.Changes["self_approval"] != current {
			t.Fatalf("audit %s %v, want %s -> %s", e.Action, e.Changes, previous, current)
		}
	}
	// A workspace that never named it, and one with no settings row, are both allowed.
	if v, _ := f.stored(); v != selfApprovalAllowed || read(f.scope) != selfApprovalAllowed || read(uuid.New()) != selfApprovalAllowed {
		t.Fatalf("default = %q", v)
	}
	lastAudit(selfApprovalAllowed, selfApprovalAllowed)
	f.set(selfApprovalForbidden)
	lastAudit(selfApprovalAllowed, selfApprovalForbidden)
	f.settings(nil, 200) // an older client omits the field
	if v, _ := f.stored(); v != selfApprovalForbidden || read(f.scope) != selfApprovalForbidden {
		t.Fatalf("omitted field changed the value to %q", v)
	}
	lastAudit(selfApprovalForbidden, selfApprovalForbidden)

	_, version := f.stored()
	for _, bad := range []string{"", "never", "Allowed"} {
		w := f.settings(&bad, 422)
		if !strings.Contains(w.Body.String(), "/self_approval") {
			t.Fatalf("%q: %s", bad, w.Body.String())
		}
	}
	value := selfApprovalAllowed
	f.call("settings", f.owner, uuid.Nil, uuid.Nil, `"v1"`, changeRequest{CatalogID: "system-check", CatalogVersion: "1", PolicyID: "standard", PolicyVersion: "1", SelfApproval: &value, Reason: "t"}, 412)
	if v, after := f.stored(); v != selfApprovalForbidden || after != version {
		t.Fatalf("a refused write changed %q v%d", v, after)
	}
	f.set(selfApprovalForbiddenPrivileged)
	lastAudit(selfApprovalForbidden, selfApprovalForbiddenPrivileged)

	// The audit allowlist of the core keeps only declared keys.
	for _, a := range f.p.AuditActions() {
		if a.Code == "cronhub.settings" && (!slices.Contains(a.Fields, "self_approval") || !slices.Contains(a.Fields, "previous_self_approval")) {
			t.Fatalf("settings audit fields = %v", a.Fields)
		}
	}
}

// The first write of a workspace's settings (If-Match "v0") stores the value and audits it against the default.
func TestSelfApprovalSettingFirstWrite(t *testing.T) {
	f := newSettingFixture(t)
	f.exec(`DELETE FROM cronhub.scope_settings WHERE scope_id=$1`, f.scope)
	f.binding(f.runner, "plain")
	f.audit.entries = nil
	value := selfApprovalForbidden
	f.call("settings", f.owner, uuid.Nil, uuid.Nil, `"v0"`, changeRequest{CatalogID: "system-check", CatalogVersion: "1", PolicyID: "standard", PolicyVersion: "1", SelfApproval: &value, Reason: "t"}, 200)
	if v, version := f.stored(); v != selfApprovalForbidden || version != 1 {
		t.Fatalf("stored %q v%d", v, version)
	}
	if e := f.audit.entries[len(f.audit.entries)-1]; e.Action != "cronhub.settings" || e.Changes["previous_self_approval"] != selfApprovalAllowed || e.Changes["self_approval"] != selfApprovalForbidden {
		t.Fatalf("audit %s %v", e.Action, e.Changes)
	}
	job := f.draft(f.owner)
	f.approve(f.owner, job, 409)
	if _, _, n := f.approval(*job.Revision); n != 0 {
		t.Fatal("approval written")
	}
}

// A script revision read names the author of the pinned version: the UI needs it to tell who may approve.
func TestScriptRevisionReadsVersionAuthor(t *testing.T) {
	f := newSettingFixture(t)
	f.binding(f.runner, "plain")
	job := f.scriptDraft(f.owner, f.scriptVersion(), "app")
	var author string
	if err := f.db.QueryRow(t.Context(), "SELECT d.to_jsonb->'script'->>'version_created_by' FROM ("+jobRevisionDetail+") d", f.scope, job.ID, *job.Revision).Scan(&author); err != nil {
		t.Fatal(err)
	}
	if author != f.scriptAuthor.String() {
		t.Fatalf("version_created_by = %q, want the script author %s", author, f.scriptAuthor)
	}
}

type blockingAudit struct{ entered, release chan struct{} }

func (a blockingAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	if e.Action != "cronhub.settings" {
		a.entered <- struct{}{}
		<-a.release
	}
	return nil
}

// concurrentFixture replaces the recording fakes with ones that two requests may use at once.
func concurrentFixture(t *testing.T) (*settingFixture, func(op string, id, rev uuid.UUID, version, body string) <-chan *httptest.ResponseRecorder) {
	t.Helper()
	f := newSettingFixture(t)
	f.binding(f.runner, "plain")
	return f, func(op string, id, rev uuid.UUID, version, body string) <-chan *httptest.ResponseRecorder {
		done := make(chan *httptest.ResponseRecorder, 1)
		actor := module.Actor{SubjectType: "user", ID: f.owner, SessionID: uuid.New()}
		r := httptest.NewRequest("POST", "/?scope_id="+f.scope.String(), strings.NewReader(body)).WithContext(module.WithActor(t.Context(), actor))
		r.Header.Set("Content-Type", "application/json")
		if op == "settings" {
			r.Method = http.MethodPatch
			r.Header.Set("Content-Type", "application/merge-patch+json")
		}
		r.Header.Set("If-Match", version)
		r.Header.Set("Idempotency-Key", uuid.NewString())
		r.SetPathValue("id", id.String())
		r.SetPathValue("revision", rev.String())
		r = r.WithContext(context.WithValue(r.Context(), testReplayKey, true))
		for _, o := range operations {
			if o.op == op {
				go func() {
					w := httptest.NewRecorder()
					f.p.humanChange(o)(w, r)
					done <- w
				}()
			}
		}
		return done
	}
}

// waitBlocked waits until a backend of this database waits for a lock.
func (f *settingFixture) waitBlocked(done <-chan *httptest.ResponseRecorder) {
	f.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		select {
		case w := <-done:
			f.t.Fatalf("finished without waiting: %d %s", w.Code, w.Body.String())
		default:
		}
		var n int
		if err := f.db.QueryRow(f.t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&n); err != nil {
			f.t.Fatal(err)
		}
		if n > 0 {
			return
		}
	}
	f.t.Fatal("never waited for the lock")
}

func statelessHuman() module.HumanFunc {
	return module.HumanFunc(func(ctx context.Context, _ pgx.Tx, _ module.HumanIntent) (module.HumanRef, error) {
		a, _ := module.ActorFrom(ctx)
		return module.HumanRef{UserID: a.ID, SessionID: a.SessionID}, nil
	})
}

// An approve that arrives while the setting is being tightened waits for it and is judged by the new value.
func TestSelfApprovalSettingTighteningBeforeApprove(t *testing.T) {
	f, start := concurrentFixture(t)
	job := f.draft(f.owner)
	f.p.deps.Human = statelessHuman()
	tx, err := f.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(t.Context(), `UPDATE cronhub.scope_settings SET self_approval='forbidden',version=version+1 WHERE scope_id=$1`, f.scope); err != nil {
		t.Fatal(err)
	}
	done := start("approve", job.ID, *job.Revision, `"v1"`, `{"reason":"t"}`)
	f.waitBlocked(done)
	if err = tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := <-done
	if w.Code != 409 {
		t.Fatalf("approve = %d %s", w.Code, w.Body.String())
	}
	wantCode(t, w, codeIndependentApproval)
	if _, _, n := f.approval(*job.Revision); n != 0 {
		t.Fatal("approval written")
	}
}

// A tightening that arrives while an approve holds the setting waits for the approve to commit.
func TestSelfApprovalSettingApproveBeforeTightening(t *testing.T) {
	f, start := concurrentFixture(t)
	job := f.draft(f.owner)
	f.p.deps.Human = statelessHuman()
	audit := blockingAudit{entered: make(chan struct{}), release: make(chan struct{})}
	f.p.deps.Audit = audit
	approve := start("approve", job.ID, *job.Revision, `"v1"`, `{"reason":"t"}`)
	select {
	case <-audit.entered:
	case w := <-approve:
		t.Fatalf("approve = %d %s", w.Code, w.Body.String())
	}
	_, version := f.stored()
	tighten := start("settings", uuid.Nil, uuid.Nil, fmt.Sprintf(`"v%d"`, version),
		`{"catalog_id":"system-check","catalog_version":"1","policy_id":"standard","policy_version":"1","self_approval":"forbidden","reason":"t"}`)
	f.waitBlocked(tighten)
	close(audit.release)
	for _, done := range []<-chan *httptest.ResponseRecorder{approve, tighten} {
		if w := <-done; w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	if v, _ := f.stored(); v != selfApprovalForbidden {
		t.Fatalf("setting = %q", v)
	}
}

func TestSelfApprovalMigrationDownAndUp(t *testing.T) {
	f := newSettingFixture(t)
	raw, err := os.ReadFile("migrations/00036_scope_self_approval.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, down, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	f.set(selfApprovalForbidden)
	f.exec(down)
	var n int
	if err := f.db.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns WHERE table_schema='cronhub' AND table_name='scope_settings' AND column_name='self_approval'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("column after Down: %d %v", n, err)
	}
	f.exec(strings.TrimPrefix(up, "-- +goose Up"))
	// The existing row gets the default, and the CHECK refuses anything else.
	if v, _ := f.stored(); v != selfApprovalAllowed {
		t.Fatalf("after Up = %q", v)
	}
	if _, err := f.db.Exec(t.Context(), `UPDATE cronhub.scope_settings SET self_approval='never'`); err == nil || !strings.Contains(err.Error(), "scope_settings_self_approval_check") {
		t.Fatalf("bad value accepted: %v", err)
	}
}

// A runner that withholds a root entry removes it from its catalog (root_withheld/1), so no stored catalog marks it.
// The entry cannot be targeted, approved or published while it is withheld: checkTargets requires every target to
// advertise it, at create, approve and publish alike. So privilegedCatalogSQL never has to read root_withheld_tasks;
// when the runner restores the entry as root, the mark is back and the independent approver is required.
func TestSelfApprovalWithheldRootEntryCannotBeApprovedOrPublishedBySelf(t *testing.T) {
	f := newSettingFixture(t)
	f.set(selfApprovalForbiddenPrivileged)
	reason := changeRequest{Reason: "t"}
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := f.db.QueryRow(t.Context(), q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}

	// The entry is root and withheld: a new revision cannot name the runner at all.
	f.binding(f.runner, "withheld")
	_, w := f.call("create_job", f.owner, uuid.Nil, uuid.Nil, "", changeRequest{Env: "test", Slug: "withheld-create", CatalogID: "system-check", CatalogVersion: "1",
		PolicyID: "standard", PolicyVersion: "1", Mode: "manual", TargetIDs: []uuid.UUID{f.runner}, Reason: "t"}, 422)
	if !strings.Contains(w.Body.String(), "target") {
		t.Fatalf("create on a withheld entry: %s", w.Body.String())
	}

	// A draft made while the entry was a plain one, then the entry turns root and is withheld.
	f.binding(f.runner, "plain")
	job := f.draft(f.owner)
	f.binding(f.runner, "withheld")
	// checkTargets refuses with the state conflict (invalid_state_transition), never independent_approval_required.
	// A stale version would be another code, so these 409s can only be the target check.
	for _, user := range []uuid.UUID{f.owner, f.reviewer} {
		_, w = f.call("approve", user, job.ID, *job.Revision, `"v1"`, reason, 409)
		wantCode(t, w, "invalid_state_transition")
	}
	if n := count(`SELECT count(*) FROM cronhub.job_approvals WHERE job_id=$1`, job.ID); n != 0 {
		t.Fatalf("a withheld entry was approved: %d", n)
	}

	// Approved while plain (self approval is fine for it), then withheld: publish is refused by the target check.
	f.binding(f.runner, "plain")
	f.approve(f.owner, job, 200)
	f.binding(f.runner, "withheld")
	_, w = f.call("publish", f.owner, job.ID, *job.Revision, `"v2"`, reason, 409)
	wantCode(t, w, "invalid_state_transition")
	// Restored as root: the mark is back, and the stored self approval no longer publishes.
	f.binding(f.runner, "root")
	_, w = f.call("publish", f.owner, job.ID, *job.Revision, `"v2"`, reason, 409)
	wantCode(t, w, codeIndependentApproval)
	if n := count(`SELECT count(*) FROM cronhub.job_publications WHERE job_id=$1`, job.ID); n != 0 {
		t.Fatalf("a refused publication left %d", n)
	}
	// The same version publishes once the entry is a plain one again: the refusals above were not a stale version.
	f.binding(f.runner, "plain")
	f.call("publish", f.owner, job.ID, *job.Revision, `"v2"`, reason, 200)
}

// One withheld target among several refuses the revision, whatever the other targets advertise.
func TestSelfApprovalWithheldTargetAmongSeveral(t *testing.T) {
	f := newSettingFixture(t)
	f.set(selfApprovalForbiddenPrivileged)
	for _, other := range []string{"plain", "root"} {
		f.binding(f.runner, "plain")
		second := f.secondRunner(other)
		job, _ := f.call("create_job", f.owner, uuid.Nil, uuid.Nil, "", changeRequest{Env: "test", Slug: "fan-withheld-" + other, CatalogID: "system-check", CatalogVersion: "1",
			PolicyID: "standard", PolicyVersion: "1", Mode: "manual", TargetIDs: []uuid.UUID{f.runner, second}, Reason: "t"}, 200)
		f.binding(f.runner, "withheld")
		for _, user := range []uuid.UUID{f.owner, f.reviewer} {
			_, w := f.call("approve", user, job.ID, *job.Revision, `"v1"`, changeRequest{Reason: "t"}, 409)
			wantCode(t, w, "invalid_state_transition")
		}
		if _, _, n := f.approval(*job.Revision); n != 0 {
			t.Fatalf("%s: a revision with a withheld target was approved", other)
		}
	}
}

// A heartbeat that lists an entry both in tasks and in profile.root_withheld_tasks is refused and stores nothing.
func TestHeartbeatRefusesEntryBothAdvertisedAndWithheld(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("overlap")
	caps := []string{catalogRootCapability, rootWithheldCapability}
	beatCatalog(t, r, tasksOf(systemCheck), caps, rootProfile())
	before := storedCatalog(t, h, r)
	var profileBefore string
	h.scalar(`SELECT profile::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &profileBefore, r.id)

	// Disjoint lists are accepted.
	other := taskRef{"other", "1", "standard", "1"}
	beatCatalog(t, r, tasksOf(other), caps, withheldProfile("deny_root", systemCheck))
	beatCatalog(t, r, tasksOf(systemCheck), caps, rootProfile())
	before = storedCatalog(t, h, r)
	h.scalar(`SELECT profile::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &profileBefore, r.id)

	m := r.base()
	m.Tasks, m.Capabilities, m.Profile = tasksOf(systemCheck, other), caps, withheldProfile("deny_root", other, systemCheck)
	code, body := r.send("heartbeat", m)
	if code != 422 || !strings.Contains(string(body["errors"]), "/profile/root_withheld_tasks/1") {
		t.Fatalf("overlap heartbeat: %d %s", code, body["errors"])
	}
	var profileAfter string
	h.scalar(`SELECT profile::text FROM cronhub.runner_bindings WHERE runner_id=$1`, &profileAfter, r.id)
	if storedCatalog(t, h, r) != before || profileAfter != profileBefore {
		t.Fatalf("a refused heartbeat changed the binding: %s %s", storedCatalog(t, h, r), profileAfter)
	}
}
