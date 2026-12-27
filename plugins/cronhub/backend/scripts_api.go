package backend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/scripts"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

// Quota per scope (docs/architecture/managed-scripts.md section 6.1).
const (
	maxScriptsPerScope  = 500
	maxVersionsPerScope = 20_000
	maxScriptBytesScope = 512 << 20
	maxWarningLines     = 50
)

// refuseForeignScriptFields keeps the script-only body fields out of every other operation, and the script-level
// fields out of a new version, so a typo is a 422 and not a silently ignored field.
func refuseForeignScriptFields(op string, c changeRequest) error {
	var field string
	switch {
	case op != "create_script" && op != "add_script_version" && c.Content != "":
		field = "/content"
	case op != "create_script" && op != "add_script_version" && c.Interpreter != "":
		field = "/interpreter"
	case op != "create_script" && op != "add_script_version" && len(c.Parameters) > 0:
		field = "/parameters"
	case op != "create_script" && op != "add_script_version" && c.AcknowledgeSecretWarning:
		field = "/acknowledge_secret_warning"
	case op != "create_script" && c.Description != "":
		field = "/description"
	case op == "add_script_version" && c.Slug != "":
		field = "/slug"
	case op == "add_script_version" && c.Name != "":
		field = "/name"
	}
	if field == "" && (op == "create_script" || op == "add_script_version" || op == "archive_script" || op == "revoke_script_version") {
		// Job fields do not apply to a script operation either.
		for _, f := range []struct {
			pointer string
			set     bool
		}{
			{"/env", c.Env != ""}, {"/catalog_id", c.CatalogID != ""}, {"/catalog_version", c.CatalogVersion != ""},
			{"/policy_id", c.PolicyID != ""}, {"/policy_version", c.PolicyVersion != ""}, {"/mode", c.Mode != ""},
			{"/target_ids", len(c.TargetIDs) > 0}, {"/schedule", c.Schedule != ""}, {"/timezone", c.Timezone != ""},
			{"/outcome", c.Outcome != ""}, {"/service_account_id", c.ServiceAccountID != nil},
			{"/offline_ttl_seconds", c.OfflineTTLSeconds != nil}, {"/offline_max_seconds", c.OfflineMaxSeconds != nil}, {"/self_approval", c.SelfApproval != nil},
			{"/concurrency_policy", c.ConcurrencyPolicy != ""}, {"/max_parallel", c.MaxParallel != nil},
			{"/slug", c.Slug != "" && op != "create_script"}, {"/name", c.Name != "" && op != "create_script"},
		} {
			if f.set {
				field = f.pointer
				break
			}
		}
	}
	if field == "" {
		// The script revision fields belong to the revision writes; arguments also to a Manual run.
		revision := op == "create_job" || op == "revise"
		switch {
		case !revision && c.TaskKind != "":
			field = "/task_kind"
		case !revision && c.ScriptVersionID != nil:
			field = "/script_version_id"
		case !revision && c.RunAs != "":
			field = "/run_as"
		case !revision && op != "run" && c.Arguments != nil:
			field = "/arguments"
		}
	}
	if field == "" {
		return nil
	}
	return invalidField(field, apierr.FieldUnknownField, "This field does not apply to this operation")
}

// preparedVersion is a validated script version, ready to insert.
type preparedVersion struct {
	content     string
	digest      [sha256.Size]byte
	interpreter string
	parameters  []scripts.Param
	audit       map[string]any
}

// prepareVersion validates everything a version carries and runs the two-tier secret guard. Field problems are one
// 422 validation_failed with a pointer each; the secret guard answers afterwards, so an author fixes the shape first.
func prepareVersion(c change) (preparedVersion, error) {
	v := preparedVersion{content: c.Content, interpreter: c.Interpreter}
	errs := scripts.ContentErrors(c.Content)
	switch {
	case c.Interpreter == "":
		errs = append(errs, apierr.Field("/interpreter", apierr.FieldRequired, "Interpreter is required"))
	case !scripts.ValidInterpreter(c.Interpreter):
		errs = append(errs, apierr.Field("/interpreter", apierr.FieldNotInEnum, "Interpreter must be one of "+strings.Join(scripts.Interpreters, ", ")))
	}
	params, perrs := scripts.Normalize(c.Parameters)
	// A secret in a parameter is the problem code of the guard, not a field error, once the shape is right.
	var secret *apierr.FieldError
	for i, fe := range perrs {
		if fe.Code == codeScriptSecret {
			secret = &perrs[i]
			continue
		}
		errs = append(errs, fe)
	}
	if len(errs) > 0 {
		return v, apierr.Validation(errs...)
	}
	if secret != nil {
		return v, apierr.New(codeScriptSecret).With("tier", scripts.TierBlocking).With("pointer", secret.Pointer).
			WithDetail("A parameter must not carry a secret: remove the value at " + secret.Pointer)
	}
	v.parameters = params
	blocking, warnings := scripts.Scan(c.Content)
	if len(blocking) > 0 {
		f := blocking[0]
		return v, apierr.New(codeScriptSecret).With("tier", scripts.TierBlocking).With("line", f.Line).With("kind", f.Kind).
			WithDetail(fmt.Sprintf("Line %d looks like a literal credential (%s). Remove it: scripts read secrets from machine-local files.", f.Line, f.Kind))
	}
	v.audit = map[string]any{}
	if len(warnings) > 0 {
		lines := make([]int, 0, min(len(warnings), maxWarningLines))
		for _, w := range warnings[:min(len(warnings), maxWarningLines)] {
			lines = append(lines, w.Line)
		}
		if !c.AcknowledgeSecretWarning {
			return v, apierr.New(codeScriptSecret).With("tier", scripts.TierWarning).With("lines", lines).
				WithDetail(fmt.Sprintf("Line %d looks like a password or token assignment. If it is legitimate (for example PASSWORD=$(cat /etc/...)), resend with acknowledge_secret_warning set to true; the acknowledgement is audited.", lines[0]))
		}
		v.audit["secret_warning_acknowledged"] = true
		v.audit["secret_warning_lines"] = lines
	}
	v.digest = sha256.Sum256([]byte(c.Content))
	v.audit["interpreter"] = c.Interpreter
	v.audit["size_bytes"] = len(c.Content)
	return v, nil
}

// reserveScriptQuota counts one more version (and scripts new scripts) against the scope. The upsert takes the row
// lock of the scope's counters, so concurrent writers of one scope serialize here and the limits hold exactly.
func reserveScriptQuota(ctx context.Context, tx pgx.Tx, scope uuid.UUID, newScripts, bytes int) error {
	var ok int
	err := tx.QueryRow(ctx, `INSERT INTO cronhub.script_quota AS q(scope_id,script_count,version_count,script_bytes) VALUES($1,$2,1,$3)
 ON CONFLICT (scope_id) DO UPDATE SET script_count=q.script_count+$2,version_count=q.version_count+1,script_bytes=q.script_bytes+$3
 WHERE q.script_count+$2<=$4 AND q.version_count+1<=$5 AND q.script_bytes+$3<=$6 RETURNING 1`,
		scope, newScripts, bytes, maxScriptsPerScope, maxVersionsPerScope, maxScriptBytesScope).Scan(&ok)
	if err == pgx.ErrNoRows {
		return apierr.New(codeScriptQuota).WithDetail("The workspace reached its script limit (500 scripts, 20000 versions or 512 MiB of content)")
	}
	return err
}

func insertScriptVersion(ctx context.Context, tx pgx.Tx, c change, v preparedVersion, number int, parent *uuid.UUID) (changed, error) {
	params, err := json.Marshal(v.parameters)
	if err != nil {
		return changed{}, err
	}
	if v.parameters == nil {
		params = []byte("[]")
	}
	id := uuid.New()
	// The digest is the server's: the client cannot send one. PostgreSQL re-checks it (CHECK sha256 = sha256(content)).
	_, err = tx.Exec(ctx, `INSERT INTO cronhub.script_versions(id,script_id,version_number,content,sha256,interpreter,parameters,parent_version_id,created_by,created_at,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, id, c.id, number, []byte(v.content), v.digest[:], v.interpreter, params, parent, c.actor, c.now, c.Reason)
	if err != nil {
		return changed{}, err
	}
	digest := hex.EncodeToString(v.digest[:])
	audit := map[string]any{"script_version_id": id.String(), "version_number": number, "sha256": digest}
	for k, val := range v.audit {
		audit[k] = val
	}
	return changed{ID: c.id, ScriptVersionID: &id, VersionNumber: number, SHA256: digest, audit: audit}, nil
}

// writeScript creates a script with its first version (create_script) or the next version of a script
// (add_script_version, If-Match "v<script version>").
func writeScript(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	var errs []apierr.FieldError
	if c.op == "create_script" {
		if !ident.MatchString(c.Slug) {
			errs = append(errs, apierr.Field("/slug", apierr.FieldInvalidFormat, "Slug must start with a letter or digit and contain only letters, digits, '.', '_' or '-' (max 128)"))
		}
		name := strings.TrimSpace(c.Name)
		switch {
		case name == "":
			errs = append(errs, apierr.Field("/name", apierr.FieldRequired, "Name is required"))
		case utf8.RuneCountInString(name) > 128 || strings.ContainsRune(name, 0):
			errs = append(errs, apierr.Field("/name", apierr.FieldTooLong, "Name must be at most 128 characters"))
		}
		if utf8.RuneCountInString(c.Description) > 1024 || strings.ContainsRune(c.Description, 0) {
			errs = append(errs, apierr.Field("/description", apierr.FieldTooLong, "Description must be at most 1024 characters"))
		}
		c.Name = name
		for _, f := range []struct{ pointer, value string }{{"/name", name}, {"/description", c.Description}} {
			if fe := scripts.TextError(f.pointer, f.value); fe != nil {
				errs = append(errs, *fe)
			}
		}
	}
	v, err := prepareVersion(c)
	if len(errs) > 0 {
		// Report the script-level problems together with the version's field problems when there are any.
		if fe, ok := apierr.As(err); ok && fe.Code == apierr.CodeValidationFailed {
			errs = append(errs, fe.Fields...)
		}
		return changed{}, apierr.Validation(errs...)
	}
	if err != nil {
		return changed{}, err
	}
	// The name and description are shown to every reader, so they get the blocking tier too.
	for _, f := range []struct{ pointer, value string }{{"/name", c.Name}, {"/description", c.Description}} {
		if c.op == "create_script" && scripts.ContainsBlocking(f.value) {
			return changed{}, apierr.New(codeScriptSecret).With("tier", scripts.TierBlocking).With("pointer", f.pointer).
				WithDetail("The " + strings.TrimPrefix(f.pointer, "/") + " must not carry a secret")
		}
	}
	if c.op == "create_script" {
		c.id = uuid.New()
		_, err = tx.Exec(ctx, `INSERT INTO cronhub.scripts(id,scope_id,slug,name,description,created_by,created_at,create_reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			c.id, c.scope, c.Slug, c.Name, c.Description, c.actor, c.now, c.Reason)
		if err != nil {
			return changed{}, err
		}
		if err = reserveScriptQuota(ctx, tx, c.scope, 1, len(c.Content)); err != nil {
			return changed{}, err
		}
		out, err := insertScriptVersion(ctx, tx, c, v, 1, nil)
		out.Version = 1
		return out, err
	}
	var ver governance.Version
	var archived bool
	err = tx.QueryRow(ctx, `SELECT version,archived_at IS NOT NULL FROM cronhub.scripts WHERE scope_id=$1 AND id=$2 FOR UPDATE`, c.scope, c.id).Scan(&ver, &archived)
	if err != nil {
		return changed{}, err // no row in the scope: 404
	}
	if ver != c.version {
		return changed{}, governance.ErrStaleVersion
	}
	if archived {
		return changed{}, apierr.New(codeScriptArchived).WithDetail("An archived script takes no new version")
	}
	var latestID uuid.UUID
	var latestNumber int
	var latestDigest []byte
	var latestInterpreter string
	var latestParams []byte
	err = tx.QueryRow(ctx, `SELECT id,version_number,sha256,interpreter,parameters FROM cronhub.script_versions WHERE script_id=$1 ORDER BY version_number DESC LIMIT 1`, c.id).
		Scan(&latestID, &latestNumber, &latestDigest, &latestInterpreter, &latestParams)
	if err != nil {
		return changed{}, err
	}
	// The digest covers the content only. A version that differs from the latest in interpreter or in the
	// parameters contract is a different version even with the same bytes, so only a full repeat is refused.
	if string(latestDigest) == string(v.digest[:]) && latestInterpreter == v.interpreter && sameContract(latestParams, v.parameters) {
		return changed{}, apierr.New(codeScriptUnchanged).WithDetail("The content, interpreter and parameters are identical to the latest version")
	}
	if err = reserveScriptQuota(ctx, tx, c.scope, 0, len(c.Content)); err != nil {
		return changed{}, err
	}
	out, err := insertScriptVersion(ctx, tx, c, v, latestNumber+1, &latestID)
	if err != nil {
		return changed{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE cronhub.scripts SET version=version+1 WHERE id=$1`, c.id); err != nil {
		return changed{}, err
	}
	out.Version = c.version + 1
	return out, nil
}

func sameContract(stored []byte, next []scripts.Param) bool {
	var a, b any
	if json.Unmarshal(stored, &a) != nil {
		return false
	}
	nb, err := json.Marshal(next)
	if err != nil || next == nil {
		nb = []byte("[]")
	}
	if json.Unmarshal(nb, &b) != nil {
		return false
	}
	return reflect.DeepEqual(a, b)
}

// archiveScript retires a script: no new revision may reference it (a later PR enforces that on the revision write)
// and it takes no new version. Published revisions keep running.
func archiveScript(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	var ver governance.Version
	var archived bool
	err := tx.QueryRow(ctx, `SELECT version,archived_at IS NOT NULL FROM cronhub.scripts WHERE scope_id=$1 AND id=$2 FOR UPDATE`, c.scope, c.id).Scan(&ver, &archived)
	if err != nil {
		return changed{}, err
	}
	if ver != c.version {
		return changed{}, governance.ErrStaleVersion
	}
	if archived {
		return changed{}, governance.ErrConflict
	}
	_, err = tx.Exec(ctx, `UPDATE cronhub.scripts SET version=version+1,archived_by=$2,archived_at=$3,archive_reason=$4 WHERE id=$1`, c.id, c.actor, c.now, c.Reason)
	return changed{ID: c.id, Version: c.version + 1}, err
}

// revokeScriptVersion is the irreversible emergency brake of section 6.7. It is not an approval and bumps no
// version: the script row is unchanged, only the version gains a revocation row.
func revokeScriptVersion(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	var versionID uuid.UUID
	var digest []byte
	var ver governance.Version
	err := tx.QueryRow(ctx, `SELECT v.id,v.sha256,s.version FROM cronhub.scripts s JOIN cronhub.script_versions v ON v.script_id=s.id AND v.version_number=$3
 WHERE s.scope_id=$1 AND s.id=$2`, c.scope, c.id, c.number).Scan(&versionID, &digest, &ver)
	if err != nil {
		return changed{}, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO cronhub.script_version_revocations(script_version_id,revoked_by,revoked_at,revoke_reason) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`,
		versionID, c.actor, c.now, c.Reason)
	if err != nil {
		return changed{}, err
	}
	if tag.RowsAffected() != 1 {
		return changed{}, apierr.New(codeScriptRevoked).WithDetail("The version is already revoked")
	}
	hexDigest := hex.EncodeToString(digest)
	return changed{ID: c.id, Version: ver, ScriptVersionID: &versionID, VersionNumber: c.number, SHA256: hexDigest,
		audit: map[string]any{"script_version_id": versionID.String(), "version_number": c.number, "sha256": hexDigest}}, nil
}
