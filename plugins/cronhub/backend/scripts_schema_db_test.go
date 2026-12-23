package backend

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Schema tests for migrations 00018 and 00019 (managed scripts, B1). They need WEBKIT_TEST_DB.

type schemaFixture struct {
	conn     *pgx.Conn
	scope    uuid.UUID
	job      uuid.UUID
	author   uuid.UUID
	approver uuid.UUID
	scriptID uuid.UUID
	version  uuid.UUID
	digest   []byte
	runner   uuid.UUID
}

func newSchemaFixture(t *testing.T) *schemaFixture {
	t.Helper()
	dsn := testdb.Reset(t)
	testdb.Seed(t, dsn)
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	f := &schemaFixture{
		conn: conn, scope: uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1"), job: uuid.New(),
		author: uuid.New(), approver: uuid.New(), scriptID: uuid.New(), version: uuid.New(),
		runner: uuid.MustParse("11111111-1111-1111-1111-111111111101"),
	}
	sum := sha256.Sum256([]byte("echo hi\n"))
	f.digest = sum[:]
	f.exec(t, `INSERT INTO cronhub.jobs(id,scope_id,env,slug,created_by,created_at,create_reason) VALUES($1,$2,'test','j',$3,now(),'t')`, f.job, f.scope, f.author)
	f.exec(t, `INSERT INTO cronhub.scripts(id,scope_id,slug,name,created_by,created_at,create_reason) VALUES($1,$2,'s','S',$3,now(),'t')`, f.scriptID, f.scope, f.author)
	f.exec(t, `INSERT INTO cronhub.script_versions(id,script_id,version_number,content,sha256,interpreter,created_by,created_at,reason)
 VALUES($1,$2,1,'echo hi'||chr(10)::bytea,$3,'bash',$4,now(),'t')`, f.version, f.scriptID, f.digest, f.author)
	return f
}

func (f *schemaFixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.conn.Exec(t.Context(), q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

// reject runs q in a transaction that is always rolled back and requires PostgreSQL to refuse it with the
// SQLSTATE code and, when given, the named constraint.
func (f *schemaFixture) reject(t *testing.T, code, constraint, q string, args ...any) {
	t.Helper()
	tx, err := f.conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(t.Context(), q, args...)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		t.Fatalf("statement was not refused by PostgreSQL (err=%v): %s", err, q)
	}
	if pg.Code != code || (constraint != "" && pg.ConstraintName != constraint) {
		t.Fatalf("got %s %q, want %s %q: %s", pg.Code, pg.ConstraintName, code, constraint, pg.Message)
	}
}

// accept runs q in a transaction that is rolled back and requires success.
func (f *schemaFixture) accept(t *testing.T, q string, args ...any) {
	t.Helper()
	tx, err := f.conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(t.Context(), q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

// revisionSQL inserts one central revision of job $1 by author $2. columns and values add the columns under test.
func revisionSQL(columns, catalogID, catalogVersion, values string) string {
	if columns != "" {
		columns, values = ","+columns, ","+values
	}
	return "INSERT INTO cronhub.job_revisions(id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version," +
		"schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason" + columns + ") " +
		"VALUES(gen_random_uuid(),$1,1," + catalogID + "," + catalogVersion + ",'p','1','* * * * *','UTC','central','pinned'," +
		"ARRAY[gen_random_uuid()],$2,now(),'t'" + values + ")"
}

func TestScriptVersionConstraints(t *testing.T) {
	f := newSchemaFixture(t)
	ins := `INSERT INTO cronhub.script_versions(id,script_id,version_number,content,sha256,interpreter,parameters,created_by,created_at,reason)
 VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6::jsonb,$7,now(),'t')`
	sum := func(b []byte) []byte { s := sha256.Sum256(b); return s[:] }
	body := []byte("echo x\n")

	f.accept(t, ins, f.scriptID, 2, body, sum(body), "python3", `[]`, f.author)
	f.reject(t, "23514", "script_versions_sha256_matches_content", ins, f.scriptID, 2, body, sum([]byte("other")), "sh", `[]`, f.author)
	f.reject(t, "23514", "", ins, f.scriptID, 2, body, sum(body), "perl", `[]`, f.author)
	f.reject(t, "23514", "", ins, f.scriptID, 2, []byte{}, sum([]byte{}), "sh", `[]`, f.author)
	big := make([]byte, 262145)
	f.reject(t, "23514", "", ins, f.scriptID, 2, big, sum(big), "sh", `[]`, f.author)
	max := make([]byte, 262144)
	f.accept(t, ins, f.scriptID, 2, max, sum(max), "sh", `[]`, f.author)
	f.reject(t, "23514", "", ins, f.scriptID, 2, body, sum(body), "sh", `{}`, f.author)
	f.reject(t, "23505", "script_versions_script_id_version_number_key", ins, f.scriptID, 1, body, sum(body), "sh", `[]`, f.author)

	// Parameters: at most 32 entries.
	many := "[" + strings.Repeat("{},", 32) + "{}]"
	f.reject(t, "23514", "", ins, f.scriptID, 2, body, sum(body), "sh", many, f.author)

	// A revocation needs a reason and a real version.
	rev := `INSERT INTO cronhub.script_version_revocations VALUES($1,$2,now(),$3)`
	f.accept(t, rev, f.version, f.author, "bad")
	f.reject(t, "23514", "", rev, f.version, f.author, "  ")
	f.reject(t, "23503", "", rev, uuid.New(), f.author, "bad")
}

func TestRevisionScriptReferenceConstraints(t *testing.T) {
	f := newSchemaFixture(t)
	cols := "task_kind,script_version_id,script_digest"
	wrong := make([]byte, 32)

	// A well-formed script revision and the default catalog revision are accepted.
	f.accept(t, revisionSQL(cols, "NULL", "NULL", "'script',$3,$4"), f.job, f.author, f.version, f.digest)
	f.accept(t, revisionSQL("", "'c'", "'1'", ""), f.job, f.author)

	// MATCH FULL: a half-NULL pair is refused, so the digest cannot be skipped.
	f.reject(t, "23503", "job_revisions_script_version_fk", revisionSQL("script_version_id", "'c'", "'1'", "$3"), f.job, f.author, f.version)
	f.reject(t, "23503", "job_revisions_script_version_fk", revisionSQL("script_digest", "'c'", "'1'", "$3"), f.job, f.author, f.digest)
	// A script kind with a half-NULL pair is refused by the CHECK (evaluated before the foreign key).
	f.reject(t, "23514", "job_revisions_script_ref", revisionSQL("task_kind,script_version_id", "NULL", "NULL", "'script',$3"), f.job, f.author, f.version)
	// A matching id with another digest, and an unknown id, are refused.
	f.reject(t, "23503", "job_revisions_script_version_fk", revisionSQL(cols, "NULL", "NULL", "'script',$3,$4"), f.job, f.author, f.version, wrong)
	f.reject(t, "23503", "job_revisions_script_version_fk", revisionSQL(cols, "NULL", "NULL", "'script',$3,$4"), f.job, f.author, uuid.New(), f.digest)
	// Kind and references must agree in both directions.
	f.reject(t, "23514", "job_revisions_script_ref", revisionSQL("script_version_id,script_digest", "'c'", "'1'", "$3,$4"), f.job, f.author, f.version, f.digest)
	f.reject(t, "23514", "job_revisions_script_ref", revisionSQL("task_kind", "NULL", "NULL", "'script'"), f.job, f.author)
	f.reject(t, "23514", "job_revisions_catalog_ref", revisionSQL("", "NULL", "NULL", ""), f.job, f.author)
	f.reject(t, "23514", "job_revisions_catalog_ref", revisionSQL("task_kind,script_version_id,script_digest", "'c'", "'1'", "'script',$3,$4"), f.job, f.author, f.version, f.digest)
	f.reject(t, "23514", "", revisionSQL("task_kind", "'c'", "'1'", "'other'"), f.job, f.author)

	// The referenced version cannot be deleted or have its digest or id changed.
	f.exec(t, revisionSQL(cols, "NULL", "NULL", "'script',$3,$4"), f.job, f.author, f.version, f.digest)
	f.reject(t, "23503", "", `DELETE FROM cronhub.script_versions WHERE id=$1`, f.version)
	f.reject(t, "23503", "", `UPDATE cronhub.script_versions SET id=gen_random_uuid() WHERE id=$1`, f.version)
	f.reject(t, "23514", "script_versions_sha256_matches_content", `UPDATE cronhub.script_versions SET sha256=$2 WHERE id=$1`, f.version, wrong)
	f.reject(t, "23503", "", `UPDATE cronhub.script_versions SET content='echo other'::bytea, sha256=sha256('echo other'::bytea) WHERE id=$1`, f.version)
}

func TestRevisionPolicyColumns(t *testing.T) {
	f := newSchemaFixture(t)
	rev := func(cols, vals string) string { return revisionSQL(cols, "'c'", "'1'", vals) }

	// Existing behaviour: defaults.
	f.accept(t, rev("", ""), f.job, f.author)
	for _, ok := range []string{"concurrency_policy,max_parallel|'parallel',2", "concurrency_policy,max_parallel|'parallel',8", "concurrency_policy,max_parallel|'queue',1", "max_run_seconds|60", "max_run_seconds|21600", "run_as|'root'", "run_as|'backup'", "arguments|'{\"a\":1}'"} {
		c, v, _ := strings.Cut(ok, "|")
		f.accept(t, rev(c, v), f.job, f.author)
	}
	for _, bad := range []string{
		"concurrency_policy,max_parallel|'parallel',1", "concurrency_policy,max_parallel|'skip',2", "concurrency_policy,max_parallel|'queue',3",
		"concurrency_policy,max_parallel|'parallel',9", "max_parallel|0", "concurrency_policy|'allow'",
		"max_run_seconds|59", "max_run_seconds|21601", "run_as|''", "run_as|'a b'", "arguments|'[]'", "arguments|'1'",
	} {
		c, v, _ := strings.Cut(bad, "|")
		f.reject(t, "23514", "", rev(c, v), f.job, f.author)
	}
	f.reject(t, "23514", "job_revisions_parallel_matches_policy", rev("concurrency_policy", "'parallel'"), f.job, f.author)
	f.reject(t, "23502", "", rev("run_as", "NULL"), f.job, f.author)
	f.reject(t, "23502", "", rev("max_parallel", "NULL"), f.job, f.author)
	f.reject(t, "23502", "", rev("concurrency_policy", "NULL"), f.job, f.author)

	// Defaults of a revision written by 0.5 code.
	f.exec(t, rev("", ""), f.job, f.author)
	var kind, runAs, policy string
	var maxRun, par int
	var args string
	err := f.conn.QueryRow(t.Context(), `SELECT task_kind,run_as,concurrency_policy,max_parallel,max_run_seconds,arguments::text FROM cronhub.job_revisions`).
		Scan(&kind, &runAs, &policy, &par, &maxRun, &args)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "catalog" || runAs != "catalog" || policy != "skip" || par != 1 || maxRun != 3600 || args != "{}" {
		t.Fatalf("defaults: %s %s %s %d %d %s", kind, runAs, policy, par, maxRun, args)
	}
}

func TestApprovalKindConstraints(t *testing.T) {
	f := newSchemaFixture(t)
	rev := uuid.New()
	f.exec(t, `INSERT INTO cronhub.job_revisions(id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason)
 VALUES($1,$2,1,'c','1','p','1','* * * * *','UTC','central','pinned',ARRAY[gen_random_uuid()],$3,now(),'t')`, rev, f.job, f.author)
	f.exec(t, `INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,now(),'t')`, f.job, rev, f.author)

	// The 00006 column CHECK is gone. Migration 00019 drops it by the exact name job_approvals_check without IF EXISTS,
	// so the schema reaching this point already proves that was its auto-assigned name.
	var n int
	if err := f.conn.QueryRow(t.Context(), `SELECT count(*) FROM pg_constraint WHERE conname='job_approvals_check'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("job_approvals_check still present: n=%d err=%v", n, err)
	}

	ins := `INSERT INTO cronhub.job_approvals(job_id,revision_id,revision_author,decision,decided_by,decided_at,reason,approval_kind,script_author_approved)
 VALUES($1,$2,$3,'approve',$4,now(),'t',$5,$6)`
	f.accept(t, ins, f.job, rev, f.author, f.approver, "independent", false)
	f.accept(t, ins, f.job, rev, f.author, f.author, "self", false)
	f.accept(t, ins, f.job, rev, f.author, f.approver, "independent", true)
	f.reject(t, "23514", "job_approvals_kind_matches_author", ins, f.job, rev, f.author, f.author, "independent", false)
	f.reject(t, "23514", "job_approvals_kind_matches_author", ins, f.job, rev, f.author, f.approver, "self", false)
	f.reject(t, "23514", "", ins, f.job, rev, f.author, f.author, "other", false)
	// The default label is independent, so the 0.5 INSERT form still works and cannot forge a self-approval.
	f.accept(t, `INSERT INTO cronhub.job_approvals VALUES($1,$2,$3,'approve',$4,now(),'t')`, f.job, rev, f.author, f.approver)
	f.reject(t, "23514", "job_approvals_kind_matches_author", `INSERT INTO cronhub.job_approvals VALUES($1,$2,$3,'approve',$3,now(),'t')`, f.job, rev, f.author)
}

func TestExecutionAndSettingsColumns(t *testing.T) {
	f := newSchemaFixture(t)
	var cap int
	f.exec(t, `INSERT INTO cronhub.scope_settings(scope_id,version,catalog_id,catalog_version,policy_id,policy_version) VALUES($1,1,'c','1','p','1')`, f.scope)
	if err := f.conn.QueryRow(t.Context(), `SELECT max_run_cap_seconds FROM cronhub.scope_settings`).Scan(&cap); err != nil || cap != 21600 {
		t.Fatalf("max_run_cap_seconds default = %d, %v", cap, err)
	}
	f.reject(t, "23514", "", `UPDATE cronhub.scope_settings SET max_run_cap_seconds=21601`)
	f.reject(t, "23514", "", `UPDATE cronhub.scope_settings SET max_run_cap_seconds=59`)
	f.accept(t, `UPDATE cronhub.scope_settings SET max_run_cap_seconds=60`)

	d := make([]byte, 32)
	first := `INSERT INTO cronhub.root_first_starts(runner_id,code_ref,run_as,effective_args_digest,first_started_at) VALUES($1,$2,'root',$3,now())`
	f.exec(t, first, f.runner, "sha", d)
	f.reject(t, "23505", "root_first_starts_pkey", first, f.runner, "sha", d)
	d2 := make([]byte, 32)
	d2[0] = 1
	f.accept(t, first, f.runner, "sha", d2)
	f.accept(t, first, f.runner, "sha2", d)
	f.reject(t, "23514", "", first, f.runner, "sha", []byte{1})
	f.reject(t, "23503", "", first, uuid.New(), "sha", d)
	// attempt_id has no foreign key: the row outlives attempt retention.
	f.accept(t, `INSERT INTO cronhub.root_first_starts VALUES($1,'sha3','root',$2,now(),gen_random_uuid())`, f.runner, d)

	f.exec(t, `INSERT INTO cronhub.runner_bindings(runner_id,service_account_id,generation) VALUES($1,gen_random_uuid(),1)`, f.runner)
	f.reject(t, "23514", "", `UPDATE cronhub.runner_bindings SET profile='[]'`)
	f.accept(t, `UPDATE cronhub.runner_bindings SET profile='{"slots":2}'`)
}

// The Down section of each migration must undo its Up section on a database with only 0.5-shaped data, and the
// Up section must apply again afterwards.
func TestScriptMigrationsDownAndUp(t *testing.T) {
	f := newSchemaFixture(t)
	sections := func(file string) (up, down string) {
		raw, err := os.ReadFile("migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		upPart, downPart, ok := strings.Cut(s, "-- +goose Down")
		if !ok {
			t.Fatalf("%s has no Down section", file)
		}
		return strings.TrimPrefix(upPart, "-- +goose Up"), downPart
	}
	up18, down18 := sections("00018_scripts.sql")
	up19, down19 := sections("00019_revision_script_columns.sql")
	// Roll back to a database with no script data (clean the fixture's own rows first).
	f.exec(t, `DELETE FROM cronhub.script_versions; DELETE FROM cronhub.scripts`)
	f.exec(t, down19)
	f.exec(t, down18)
	for _, tbl := range []string{"scripts", "script_versions", "script_version_revocations", "root_first_starts"} {
		var reg *string
		if err := f.conn.QueryRow(t.Context(), `SELECT to_regclass('cronhub.`+tbl+`')::text`).Scan(&reg); err != nil || reg != nil {
			t.Fatalf("%s still exists after Down (err=%v)", tbl, err)
		}
	}
	var cols int
	if err := f.conn.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns WHERE table_schema='cronhub' AND
 ((table_name='job_revisions' AND column_name IN ('task_kind','script_version_id','script_digest','run_as','arguments','max_run_seconds','concurrency_policy','max_parallel'))
 OR (table_name='job_approvals' AND column_name IN ('approval_kind','script_author_approved'))
 OR (table_name='job_executions' AND column_name IN ('arguments','arguments_digest','effective_args_digest'))
 OR (table_name='scope_settings' AND column_name='max_run_cap_seconds') OR (table_name='runner_bindings' AND column_name='profile'))`).Scan(&cols); err != nil || cols != 0 {
		t.Fatalf("columns remain after Down: %d %v", cols, err)
	}
	// The 00006 rule is back under its original name.
	var back int
	if err := f.conn.QueryRow(t.Context(), `SELECT count(*) FROM pg_constraint WHERE conname='job_approvals_check'`).Scan(&back); err != nil || back != 1 {
		t.Fatalf("decided_by check not restored: %d %v", back, err)
	}
	f.exec(t, up18)
	f.exec(t, up19)
}

func TestExecutionColumnChecksAreEnforced(t *testing.T) {
	f := newSchemaFixture(t)
	for _, name := range []string{"job_executions_arguments_object", "job_executions_arguments_digest_len", "job_executions_effective_args_digest_len"} {
		var n int
		if err := f.conn.QueryRow(t.Context(), `SELECT count(*) FROM pg_constraint WHERE conname=$1 AND NOT convalidated`, name).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s must exist as NOT VALID: n=%d err=%v", name, n, err)
		}
	}
	// CHECKs run before the foreign keys, so a bad value is refused with the constraint name even without a publication.
	ins := `INSERT INTO cronhub.job_executions(id,scope_id,env,job_id,revision_id,trigger_kind,actor_id,idempotency_key,created_at,%s)
 VALUES(gen_random_uuid(),$1,'test',$2,gen_random_uuid(),'manual',$3,gen_random_uuid(),now(),$4)`
	short := []byte{1, 2}
	f.reject(t, "23514", "job_executions_arguments_object", sprintf(ins, "arguments"), f.scope, f.job, f.author, `[]`)
	f.reject(t, "23514", "job_executions_arguments_digest_len", sprintf(ins, "arguments_digest"), f.scope, f.job, f.author, short)
	f.reject(t, "23514", "job_executions_effective_args_digest_len", sprintf(ins, "effective_args_digest"), f.scope, f.job, f.author, short)
	// A valid value passes the CHECKs and then meets the publication foreign key.
	f.reject(t, "23503", "", sprintf(ins, "effective_args_digest"), f.scope, f.job, f.author, make([]byte, 32))
}

func sprintf(format string, a ...any) string { return fmt.Sprintf(format, a...) }

func TestScriptTableConstraints(t *testing.T) {
	f := newSchemaFixture(t)
	scr := `INSERT INTO cronhub.scripts(id,scope_id,slug,name,created_by,created_at,create_reason,archived_by,archived_at,archive_reason)
 VALUES(gen_random_uuid(),$1,$2,'n',$3,now(),'t',$4,$5,$6)`
	f.accept(t, scr, f.scope, "other", f.author, nil, nil, nil)
	f.accept(t, scr, f.scope, "other", f.author, f.author, time.Now(), "why")
	f.reject(t, "23514", "", scr, f.scope, "other", f.author, f.author, nil, nil)
	f.reject(t, "23514", "", scr, f.scope, "other", f.author, nil, time.Now(), nil)
	f.reject(t, "23514", "", scr, f.scope, "  ", f.author, nil, nil, nil)
	f.reject(t, "23505", "scripts_scope_id_slug_key", scr, f.scope, "s", f.author, nil, nil, nil)
	f.accept(t, scr, uuid.New(), "s", f.author, nil, nil, nil) // slugs are unique per scope only

	// parent_version_id: same script only, and never itself.
	other := uuid.New()
	f.exec(t, `INSERT INTO cronhub.scripts(id,scope_id,slug,name,created_by,created_at,create_reason) VALUES($1,$2,'o','O',$3,now(),'t')`, other, f.scope, f.author)
	ins := `INSERT INTO cronhub.script_versions(id,script_id,version_number,content,sha256,interpreter,parent_version_id,created_by,created_at,reason)
 VALUES($1,$2,$3,'x'::bytea,sha256('x'::bytea),'sh',$4,$5,now(),'t')`
	f.accept(t, ins, uuid.New(), f.scriptID, 2, f.version, f.author)
	f.reject(t, "23503", "", ins, uuid.New(), other, 1, f.version, f.author)
	self := uuid.New()
	f.reject(t, "23514", "", ins, self, f.scriptID, 2, self, f.author)
}

func TestScriptMigrationDownRefusals(t *testing.T) {
	f := newSchemaFixture(t)
	down := func(file string) string {
		raw, err := os.ReadFile("migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		_, d, _ := strings.Cut(string(raw), "-- +goose Down")
		return d
	}
	down18, down19 := down("00018_scripts.sql"), down("00019_revision_script_columns.sql")

	// A script exists: 00018 Down refuses (SQLSTATE 23514) and nothing is dropped.
	f.reject(t, "23514", "scripts_down_requires_empty", down18)

	// A script revision exists: 00019 Down refuses at SET NOT NULL (23502).
	f.exec(t, revisionSQL("task_kind,script_version_id,script_digest", "NULL", "NULL", "'script',$3,$4"), f.job, f.author, f.version, f.digest)
	f.reject(t, "23502", "", down19)
	f.exec(t, `DELETE FROM cronhub.job_revisions`)

	// A self-approval exists: 00019 Down refuses when it restores job_approvals_check (23514).
	rev := uuid.New()
	f.exec(t, `INSERT INTO cronhub.job_revisions(id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason)
 VALUES($1,$2,1,'c','1','p','1','* * * * *','UTC','central','pinned',ARRAY[gen_random_uuid()],$3,now(),'t')`, rev, f.job, f.author)
	f.exec(t, `INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,now(),'t')`, f.job, rev, f.author)
	f.exec(t, `INSERT INTO cronhub.job_approvals(job_id,revision_id,revision_author,decision,decided_by,decided_at,reason,approval_kind) VALUES($1,$2,$3,'approve',$3,now(),'t','self')`, f.job, rev, f.author)
	f.reject(t, "23514", "job_approvals_check", down19)
}
