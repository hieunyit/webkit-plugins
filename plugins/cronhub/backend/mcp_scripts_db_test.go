package backend

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// readOnlyAuthz grants cronhub:read on the listed scopes and nothing else: the caller is a viewer.
type readOnlyAuthz struct {
	module.Authz
	scopes map[uuid.UUID]bool
}

func (a readOnlyAuthz) Check(_ context.Context, perm string, scope *module.ScopeRef) error {
	if perm != cronhubReadPermission || scope == nil || !a.scopes[scope.ID] {
		return &module.PermissionError{Permission: perm}
	}
	return nil
}

func TestScriptMCPToolsWithPostgres(t *testing.T) {
	f := newSelfApprovalFixture(t)
	ctx := t.Context()
	viewer := uuid.New()
	f.p.deps.Authz = readOnlyAuthz{scopes: map[uuid.UUID]bool{f.scope: true}}
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: viewer})
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.db.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	digest := func(s string) []byte { d := sha256.Sum256([]byte(s)); return d[:] }
	const secretContent, secretArg = "echo TOPSECRET-CONTENT", "TOPSECRET-ARGUMENT"
	addScript := func(scope uuid.UUID, slug string, versions int) (script uuid.UUID, vs []uuid.UUID) {
		script = uuid.New()
		mustExec(`INSERT INTO cronhub.scripts(id,scope_id,slug,name,created_by,created_at,create_reason) VALUES($1,$2,$3,$4,$5,now(),'t')`, script, scope, slug, "Name "+slug, f.owner)
		for n := 1; n <= versions; n++ {
			id := uuid.New()
			c := fmt.Sprintf("%s %s %d", secretContent, slug, n)
			mustExec(`INSERT INTO cronhub.script_versions(id,script_id,version_number,content,sha256,interpreter,created_by,created_at,reason) VALUES($1,$2,$3,$4,$5,'bash',$6,now(),'t')`, id, script, n, c, digest(c), f.owner)
			vs = append(vs, id)
		}
		return
	}
	foreignScope := uuid.New()
	_, foreignVersions := addScript(foreignScope, "foreign", 1)
	for _, slug := range []string{"b-two", "a-one", "c-three", "d-four", "e-five"} {
		s, vs := addScript(f.scope, slug, 2)
		if slug == "a-one" {
			mustExec(`INSERT INTO cronhub.script_version_revocations(script_version_id,revoked_by,revoked_at,revoke_reason) VALUES($1,$2,now(),'bad')`, vs[0], f.owner)
		}
		if slug == "e-five" {
			mustExec(`UPDATE cronhub.scripts SET archived_by=$2,archived_at=now(),archive_reason='old' WHERE id=$1`, s, f.owner)
		}
	}
	tools := map[string]module.MCPTool{}
	for _, tool := range f.p.MCPTools() {
		tools[tool.Name] = tool
	}
	list, summary := tools["list_scripts"], tools["get_revision_summary"]
	if list.Name == "" || summary.Name == "" || !list.ReadOnly || !summary.ReadOnly || list.Permission != cronhubReadPermission || summary.Permission != cronhubReadPermission {
		t.Fatalf("tools missing or not read-only with cronhub:read: %+v %+v", list, summary)
	}
	call := func(tool module.MCPTool, raw string) (map[string]any, []byte, error) {
		t.Helper()
		if err := tool.Validate(json.RawMessage(raw)); err != nil {
			return nil, nil, err
		}
		out, err := tool.Call(actx, json.RawMessage(raw))
		if err != nil {
			return nil, nil, err
		}
		data, _ := json.Marshal(out)
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		return m, data, nil
	}
	noSecrets := func(data []byte) {
		t.Helper()
		for _, bad := range []string{"TOPSECRET", `"content"`, `"arguments"`, `"parameters"`} {
			if strings.Contains(string(data), bad) {
				t.Fatalf("output leaks %s: %s", bad, data)
			}
		}
	}

	// Paging: keyset by slug, no overlap, no gap, foreign scope never visible.
	var slugs []string
	cursor := ""
	for page := 0; page < 5; page++ {
		raw := fmt.Sprintf(`{"scope_id":%q,"limit":2`, f.scope.String())
		if cursor != "" {
			raw += fmt.Sprintf(`,"after":%q`, cursor)
		}
		m, data, err := call(list, raw+"}")
		if err != nil {
			t.Fatal(err)
		}
		noSecrets(data)
		if strings.Contains(string(data), "foreign") || strings.Contains(string(data), foreignScope.String()) {
			t.Fatalf("foreign script listed: %s", data)
		}
		items := m["scripts"].([]any)
		for _, it := range items {
			row := it.(map[string]any)
			slugs = append(slugs, row["slug"].(string))
			if row["slug"] == "a-one" && (row["revoked_versions"] != float64(1) || row["latest_version_number"] != float64(2) || row["latest_sha256"] != fmt.Sprintf("%x", digest("echo TOPSECRET-CONTENT a-one 2")) || row["interpreter"] != "bash" || row["archived"] != false) {
				t.Fatalf("a-one = %v", row)
			}
			if row["slug"] == "e-five" && row["archived"] != true {
				t.Fatalf("e-five = %v", row)
			}
		}
		next, more := m["next_cursor"].(string)
		if !more {
			break
		}
		if len(items) != 2 {
			t.Fatalf("a full page was expected before a cursor: %s", data)
		}
		cursor = next
	}
	if got := strings.Join(slugs, ","); got != "a-one,b-two,c-three,d-four,e-five" {
		t.Fatalf("paged slugs = %s", got)
	}
	// Default limit returns everything here and no cursor.
	if m, _, err := call(list, fmt.Sprintf(`{"scope_id":%q}`, f.scope)); err != nil || len(m["scripts"].([]any)) != 5 || m["next_cursor"] != nil {
		t.Fatalf("default list = %v %v", m, err)
	}
	if m, _, err := call(list, fmt.Sprintf(`{"scope_id":%q}`, uuid.New())); !errors.Is(err, module.ErrPermissionDenied) || m != nil {
		t.Fatalf("unknown scope err = %v", err)
	}
	if _, _, err := call(list, fmt.Sprintf(`{"scope_id":%q}`, foreignScope)); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("foreign scope err = %v", err)
	}

	// Revisions: one catalog and one script revision, the latter with arguments that must never be returned.
	job := f.draft(f.owner)
	script, vs := addScript(f.scope, "run-me", 1)
	_ = script
	scriptRev := uuid.New()
	mustExec(`INSERT INTO cronhub.job_revisions(id,job_id,revision_number,task_kind,script_version_id,script_digest,run_as,arguments,max_run_seconds,concurrency_policy,max_parallel,policy_id,policy_version,schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason)
 VALUES($1,$2,2,'script',$3,$4,'deploy',$5,7200,'parallel',3,'standard','1',NULL,NULL,'manual','pinned',ARRAY[$6::uuid],$7,now(),'t')`,
		scriptRev, job.ID, vs[0], digest(fmt.Sprintf("%s run-me 1", secretContent)), `{"k":"`+secretArg+`"}`, f.runner, f.owner)
	// Before submission it is a draft with no approval labels.
	m, data, err := call(summary, fmt.Sprintf(`{"scope_id":%q,"revision_id":%q}`, f.scope, scriptRev))
	if err != nil {
		t.Fatal(err)
	}
	noSecrets(data)
	want := map[string]any{"state": "draft", "task_kind": "script", "run_as": "deploy", "concurrency_policy": "parallel", "max_parallel": float64(3),
		"max_run_seconds": float64(7200), "approval_kind": nil, "script_author_approved": nil,
		"script_digest": fmt.Sprintf("%x", digest(fmt.Sprintf("%s run-me 1", secretContent))), "revision_id": scriptRev.String(), "job_id": job.ID.String()}
	for k, v := range want {
		if got, ok := m[k]; !ok || got != v {
			t.Fatalf("summary[%s] = %v (present %v), want %v: %s", k, got, ok, v, data)
		}
	}
	mustExec(`INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,now(),'t')`, job.ID, scriptRev, f.owner)
	mustExec(`INSERT INTO cronhub.job_approvals(job_id,revision_id,revision_author,decision,decided_by,decided_at,reason,approval_kind,script_author_approved) VALUES($1,$2,$3,'approve',$4,now(),'t','independent',true)`, job.ID, scriptRev, f.owner, f.reviewer)
	m, data, err = call(summary, fmt.Sprintf(`{"scope_id":%q,"revision_id":%q}`, f.scope, scriptRev))
	if err != nil || m["state"] != "approved" || m["approval_kind"] != "independent" || m["script_author_approved"] != true {
		t.Fatalf("approved summary = %s %v", data, err)
	}
	noSecrets(data)
	// A catalog revision has no digest.
	m, data, err = call(summary, fmt.Sprintf(`{"scope_id":%q,"revision_id":%q}`, f.scope, *job.Revision))
	if err != nil || m["task_kind"] != "catalog" || m["script_digest"] != nil || m["run_as"] != "catalog" || m["concurrency_policy"] != "skip" {
		t.Fatalf("catalog summary = %s %v", data, err)
	}

	// Foreign scope: denied by the scope check; a foreign revision asked through an own scope is not found.
	foreignJob := uuid.New()
	mustExec(`INSERT INTO cronhub.jobs(id,scope_id,env,slug,version,created_by,created_at,create_reason) VALUES($1,$2,'test','foreign-job',1,$3,now(),'t')`, foreignJob, foreignScope, f.owner)
	foreignRev := uuid.New()
	mustExec(`INSERT INTO cronhub.job_revisions(id,job_id,revision_number,task_kind,script_version_id,script_digest,policy_id,policy_version,schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason)
 VALUES($1,$2,1,'script',$3,$4,'standard','1',NULL,NULL,'manual','pinned',ARRAY[$5::uuid],$6,now(),'t')`,
		foreignRev, foreignJob, foreignVersions[0], digest(fmt.Sprintf("%s foreign 1", secretContent)), f.runner, f.owner)
	if _, _, err := call(summary, fmt.Sprintf(`{"scope_id":%q,"revision_id":%q}`, foreignScope, foreignRev)); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("foreign scope err = %v", err)
	}
	for _, id := range []uuid.UUID{foreignRev, uuid.New()} {
		if _, _, err := call(summary, fmt.Sprintf(`{"scope_id":%q,"revision_id":%q}`, f.scope, id)); err == nil || errors.Is(err, module.ErrPermissionDenied) || !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("foreign or missing revision err = %v, want not found", err)
		}
	}

	// Strict argument decoding.
	s, r := f.scope.String(), scriptRev.String()
	for _, raw := range []string{`{}`, `{"scope_id":"` + s + `","limit":51}`, `{"scope_id":"` + s + `","limit":-1}`, `{"scope_id":"` + s + `","after":"bad slug"}`,
		`{"scope_id":"` + s + `","after":"../x"}`, `{"scope_id":"` + s + `","x":1}`, `{"scope_id":"` + s + `","scope_id":"` + s + `"}`,
		`{"scope_id":"` + s + `","limit":"2"}`, `{"scope_id":"` + strings.ToUpper(s) + `"}`, `{"scope_id":"` + s + `"} {}`, `null`, `[]`} {
		if err := list.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("list_scripts accepted %s", raw)
		}
	}
	for _, raw := range []string{`{}`, `{"scope_id":"` + s + `"}`, `{"revision_id":"` + r + `"}`, `{"scope_id":"` + s + `","revision_id":"` + r + `","job_id":"` + job.ID.String() + `"}`,
		`{"scope_id":"` + s + `","revision_id":"nope"}`, `{"scope_id":"` + s + `","revision_id":"` + r + `","revision_id":"` + r + `"}`, `{"scope_id":"` + s + `","revision_id":"` + uuid.Nil.String() + `"}`} {
		if err := summary.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("get_revision_summary accepted %s", raw)
		}
	}
}
