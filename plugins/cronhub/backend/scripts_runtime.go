package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/scripts"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

// Managed scripts at run time (PR B6, docs/architecture/managed-scripts.md sections 4.3 and 6.3-6.7): the revision
// that pins a script version, the arguments it fixes, what the runner receives, who may fetch the code, the effective
// arguments of each execution and the first root starts.

const (
	// managedScriptCapability is what a runner advertises when it can run managed scripts (R3 and later). A runner
	// without it never receives a script revision: not as a target, not in a claim, not in a Local grant.
	managedScriptCapability = "managed_script/1"
	// catalogRootCapability is advertised by a runner that marks its root catalog entries in the heartbeat
	// (tasks[].root, managed-scripts.md 4.3). Without it, an entry without the flag may still run as root.
	catalogRootCapability = "catalog_root/1"
	// catalogDigestCapability is advertised by a runner that sends the SHA-256 of the executable of every catalog entry
	// it can read (tasks[].sha256, managed-scripts.md 4.3). Without it a digest in a heartbeat is dropped.
	catalogDigestCapability = "catalog_digest/1"
	// rootWithheldCapability is advertised by a runner that tells why it withholds root (profile.root_withheld,
	// managed-scripts.md 4.3). Without it the member is validated but not stored, and the incident SQL (incidents.go)
	// spells the name as a literal.
	rootWithheldCapability = "root_withheld/1"
	// localRunAsCapability is advertised by a runner whose Local report of a started catalog tick carries run_as (root
	// or catalog): the center then decides root from the report and not from the catalog it holds at report time.
	localRunAsCapability = "local_run_as/1"
	// taskLauncherCapability is advertised by a runner whose cronhub-task-launcher works (R4), whatever its managed
	// script settings or kill switches: such a runner may run root catalog tasks through the launcher and needs the
	// claim's job_id for allow_root.job_ids. Older runners never advertise it and keep the strict older claim shape.
	taskLauncherCapability = "task_launcher/1"
	// catalogLauncherCapability is advisory (runner-privilege.md 2.5, Q6): a runner advertises it whenever its catalog
	// model is "launcher", whether or not the launcher is up. task_launcher/1 keeps meaning "launcher reachable", so
	// catalog_launcher/1 without task_launcher/1 is "catalog through the launcher, launcher down". The server stores it
	// like any capability and offers nothing on it; the incident SQL (incidents.go) spells both names as literals.
	catalogLauncherCapability = "catalog_launcher/1"

	taskKindCatalog = "catalog"
	taskKindScript  = "script"
	// runAsCatalog is the run_as of a catalog revision: the account of the catalog entry, as before 0.6.
	runAsCatalog = "catalog"
	// runAsRoot is the reserved account that resolves to 0:0 only through the machine opt-in (allow_root, section 4.1).
	runAsRoot = "root"

	// codeRunAsNotOffered is the field code of /run_as when a target does not advertise the account (section 7).
	codeRunAsNotOffered = "run_as_not_offered"

	// rootCodeRefPrefix marks a script digest in root_first_starts.code_ref; rootCatalogRefPrefix a catalog entry
	// (catalogCodeRefSQL).
	rootCodeRefPrefix    = "sha256:"
	rootCatalogRefPrefix = "catalog:"
	// rootDigestSeparator joins a catalog reference and the SHA-256 of its executable.
	rootDigestSeparator = "#sha256:"
)

// catalogEntrySQL is the reference of the catalog entry of revision r, as an element of runner_bindings.catalog.
const catalogEntrySQL = `jsonb_build_object('task_id',r.catalog_id,'task_version',r.catalog_version,'policy_id',r.policy_id,'policy_version',r.policy_version)`

// catalogMarkSQL holds when the binding b advertises the entry of revision r with root true in its last heartbeat
// (managed-scripts.md 4.3). Advisory like profile.root: the runner holds runner.json, so a compromised runner can hide
// a root entry; an older runner never sends the flag.
const catalogMarkSQL = `b.catalog @> jsonb_build_array(jsonb_set(` + catalogEntrySQL + `,'{root}','true'))`

// catalogRootSQL holds when revision r is a catalog revision whose entry the binding b advertises with root true in
// its last heartbeat. Never NULL (a missing binding row of a LEFT JOIN is false).
const catalogRootSQL = `coalesce(r.task_kind='` + taskKindCatalog + `' AND ` + catalogMarkSQL + `,false)`

// rootCatalogSQL is catalogRootSQL with the answer of the report when there is one: runAs is the SQL text of the
// run_as a Local report carried ("" when it carried none, or the runner lacks local_run_as/1). A start is root when
// the report says root OR the catalog marks the entry at that moment (owner decision 2026-12-25, OR semantics): the
// report closes the gap of a mark that disappeared, and a report that says "catalog" never hides a start the catalog
// still marks (the disagreement is audited, localReport).
func rootCatalogSQL(runAs string) string {
	return `coalesce(r.task_kind='` + taskKindCatalog + `' AND (` + runAs + `='` + runAsRoot + `' OR ` + catalogMarkSQL + `),false)`
}

// catalogDigestSQL is the executable digest the binding b advertises for the entry of revision r, NULL without one.
const catalogDigestSQL = `(SELECT e->>'sha256' FROM jsonb_array_elements(b.catalog) e WHERE e @> ` + catalogEntrySQL + ` AND e ? 'sha256' LIMIT 1)`

// catalogCodeRefSQL is the code reference of catalog revision r in root_first_starts:
// "catalog:<task_id>@<task_version>/<policy_id>@<policy_version>", followed by "#sha256:<hex>" when the runner
// advertised the digest of the entry's executable (catalog_digest/1). Identifiers match ident, which has no '@', '/',
// ':' or '#', and the digest is validated hex, so the reference is unambiguous, cannot start like a script reference
// ("sha256:") and cannot be forged by a task id. Without a digest the reference is the one of earlier releases: a
// runner that lacks the capability keeps its code references as they were. A changed executable under the same version
// is new code only for a runner that digests.
const catalogCodeRefSQL = `'` + rootCatalogRefPrefix + `'||r.catalog_id||'@'||r.catalog_version||'/'||r.policy_id||'@'||r.policy_version||coalesce('` + rootDigestSeparator + `'||` + catalogDigestSQL + `,'')`

// emptyArgumentsDigest is the effective_args_digest of a catalog root start: a catalog entry takes no arguments from
// the center, so it is the digest of the empty argument object, exactly what argumentsDigest gives a script run
// without values.
var emptyArgumentsDigest = sha256.Sum256([]byte("{}"))

// runAsName is the shape of an account name a revision may name: a POSIX-style user name.
var runAsName = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// The eligibility fragments below are used as booleans in WHERE clauses, in join conditions and in selected columns
// that Go scans into bool. Each one is NULL-safe (coalesce(..., false) or IS NULL tests): a NULL there would be
// scanned as an error (a rolled-back dispatch pass or a 500 on check) instead of "not eligible". runner_bindings
// columns may be missing entirely in a LEFT JOIN, and profile keys are optional (a heartbeat without a profile
// clears it to {}).

// scriptRunnerReadySQL is the runner half of scriptOfferedSQL: the binding b advertises managed_script/1 and, for a root
// revision r, reports profile.root true and, for a revision with a memory_max, advertises memory_max/1 (an older runner
// decodes a claim strictly and would refuse the field, or ignore the limit). Not NULL-safe on its own (see scriptOfferedSQL).
const scriptRunnerReadySQL = `b.capabilities @> ARRAY['` + managedScriptCapability + `']
 AND (r.run_as<>'` + runAsRoot + `' OR b.profile @> '{"root":true}'::jsonb)
 AND (r.memory_max IS NULL OR b.capabilities @> ARRAY['` + memoryMaxCapability + `'])`

// scriptOfferedSQL holds when the runner binding b may run the script revision r: it advertises managed_script/1,
// root only with profile.root true (the machine's opt-in as it reports it; the runner re-checks at start), and the
// pinned version is not revoked (section 6.7).
const scriptOfferedSQL = `coalesce(` + scriptRunnerReadySQL + `
 AND NOT EXISTS(SELECT FROM cronhub.script_version_revocations rv WHERE rv.script_version_id=r.script_version_id),false)`

// taskOfferedSQL is the per-runner half of the eligibility of revision r for binding b: a catalog revision needs its
// (task, policy) entry in the runner's advertised catalog, a script revision needs scriptOfferedSQL. A script
// revision has no catalog entry (catalog_id is NULL), so the catalog half alone would never match it.
const taskOfferedSQL = `coalesce(CASE WHEN r.task_kind='` + taskKindScript + `' THEN ` + scriptOfferedSQL + `
 ELSE b.catalog @> jsonb_build_array(jsonb_build_object('task_id',r.catalog_id,'task_version',r.catalog_version,'policy_id',r.policy_id,'policy_version',r.policy_version)) END,false)`

// settingsMatchSQL is the workspace half (section 6.8): the settings s still name the revision's policy, and its
// catalog entry for a catalog revision. A script revision has no catalog half.
const settingsMatchSQL = `coalesce((s.policy_id,s.policy_version)=(r.policy_id,r.policy_version)
 AND (r.task_kind='` + taskKindScript + `' OR (s.catalog_id,s.catalog_version)=(r.catalog_id,r.catalog_version)),false)`

// notRevokedSQL holds unless revision r pins a revoked version. Unlike taskOfferedSQL it also applies to an attempt
// that already started: a revoke kills a running Central attempt (lease_revoked), section 6.7. Never NULL.
const notRevokedSQL = `(r.script_version_id IS NULL OR NOT EXISTS(SELECT FROM cronhub.script_version_revocations rv WHERE rv.script_version_id=r.script_version_id))`

// scriptPin is the script version a revision pins, as the server read it.
type scriptPin struct {
	versionID, scriptID uuid.UUID
	number, size        int
	digest              []byte
	interpreter         string
	contract            []scripts.Param
	archived, revoked   bool
}

// loadScriptPin reads a version of the caller's scope. A version of another scope is "not found", like a missing one.
// lock takes a share lock on the script row, so an archive cannot commit between the check and the revision insert.
func loadScriptPin(ctx context.Context, tx pgx.Tx, scope, version uuid.UUID, lock bool) (scriptPin, error) {
	p := scriptPin{versionID: version}
	q := `SELECT s.id,v.version_number,octet_length(v.content),v.sha256,v.interpreter,v.parameters,s.archived_at IS NOT NULL,
 EXISTS(SELECT FROM cronhub.script_version_revocations rv WHERE rv.script_version_id=v.id)
 FROM cronhub.script_versions v JOIN cronhub.scripts s ON s.id=v.script_id WHERE v.id=$1 AND s.scope_id=$2`
	if lock {
		q += ` FOR SHARE OF s`
	}
	var params []byte
	err := tx.QueryRow(ctx, q, version, scope).Scan(&p.scriptID, &p.number, &p.size, &p.digest, &p.interpreter, &params, &p.archived, &p.revoked)
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(params, &p.contract); err != nil {
		return p, err
	}
	return p, nil
}

func errScriptRevoked() error {
	return apierr.New(codeScriptRevoked).WithDetail("The script version this revision pins is revoked")
}

// decodeArgument decodes one JSON value keeping integers exact (UseNumber) and refusing trailing data.
func decodeArgument(raw json.RawMessage) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if d.More() {
		return nil, errors.New("trailing data")
	}
	return v, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// checkValues validates raw argument values against the contract and returns them in canonical form (string, int64,
// bool). manualOnly refuses a parameter that is not marked manual (Manual run values, section 6.3). root applies the
// fixed safe set to every string. Every value also passes the text rules and the blocking tier of the secret guard:
// parameters are not for secrets, and a value is shown to every reader of the revision or the execution.
func checkValues(contract []scripts.Param, raw map[string]json.RawMessage, root, manualOnly bool) (map[string]any, []apierr.FieldError) {
	byName := make(map[string]scripts.Param, len(contract))
	for _, p := range contract {
		byName[p.Name] = p
	}
	out := make(map[string]any, len(raw))
	var errs []apierr.FieldError
	for _, name := range sortedKeys(raw) {
		pointer := "/arguments/" + name
		p, ok := byName[name]
		if !ok {
			errs = append(errs, apierr.Field(pointer, apierr.FieldUnknownField, "The script version has no parameter with this name"))
			continue
		}
		if manualOnly && !p.Manual {
			errs = append(errs, apierr.Field(pointer, apierr.FieldInvalidFormat, "This parameter is fixed by the revision and cannot be set for a Manual run"))
			continue
		}
		v, err := decodeArgument(raw[name])
		if err != nil || v == nil {
			errs = append(errs, apierr.Field(pointer, apierr.FieldInvalidFormat, "The value must be a string, an integer or a boolean"))
			continue
		}
		if err := scripts.ValidateValue(p, v, root); err != nil {
			errs = append(errs, apierr.Field(pointer, apierr.FieldInvalidFormat, "The value "+err.Error()))
			continue
		}
		if s, isString := v.(string); isString {
			if fe := scripts.TextError(pointer, s); fe != nil {
				errs = append(errs, *fe)
				continue
			}
			if scripts.ContainsBlocking(s) {
				errs = append(errs, apierr.Field(pointer, codeScriptSecret, "A parameter value must not carry a secret"))
				continue
			}
		}
		out[name] = scripts.Canonical(p, v)
	}
	return out, errs
}

// effectiveArguments merges what one run receives: the version's defaults, then the revision values, then the Manual
// values. A parameter with no value at all is absent (the script sees no variable for it).
func effectiveArguments(contract []scripts.Param, revision, manual map[string]any) map[string]any {
	out := make(map[string]any, len(contract))
	for _, p := range contract {
		switch {
		case manual[p.Name] != nil:
			out[p.Name] = manual[p.Name]
		case revision[p.Name] != nil:
			out[p.Name] = scripts.Canonical(p, revision[p.Name])
		case p.Default != nil:
			out[p.Name] = scripts.Canonical(p, p.Default)
		}
	}
	return out
}

// argumentsDigest is the SHA-256 of the canonical JSON of a value map: keys sorted (encoding/json sorts map keys),
// integers as base-10 integers, no insignificant whitespace. It is effective_args_digest for the effective map and
// arguments_digest for the Manual values.
func argumentsDigest(values map[string]any) ([]byte, error) {
	if values == nil {
		values = map[string]any{}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	return sum[:], nil
}

// canonicalJSON is the stored and digested form of a value map.
func canonicalJSON(values map[string]any) string {
	if values == nil {
		return "{}"
	}
	data, _ := json.Marshal(values)
	return string(data)
}

// decodeStoredArguments reads a jsonb value map written by this code (canonical values) back with exact integers.
func decodeStoredArguments(data []byte) (map[string]any, error) {
	if len(data) == 0 {
		return nil, nil
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var out map[string]any
	if err := d.Decode(&out); err != nil {
		return nil, err
	}
	for k, v := range out {
		if n, ok := v.(json.Number); ok {
			i, err := n.Int64()
			if err != nil {
				return nil, fmt.Errorf("argument %s: %w", k, err)
			}
			out[k] = i
		}
	}
	return out, nil
}

// revisionArgumentErrors validates the arguments of a script revision (section 6.3) and returns them canonical.
//
//   - Each value matches its parameter; unknown names are refused.
//   - Every required parameter has a value for a scheduled run: from the revision or the default. A Manual job may leave
//     a required parameter that is marked manual to the run.
//   - Root (run_as root): every string the script would receive from the revision or a default matches the fixed safe
//     set too, and so must the default of a Manual string parameter (scripts.RootErrors). A Manual value is checked
//     the same way when the run is requested.
func revisionArgumentErrors(pin scriptPin, raw map[string]json.RawMessage, runAs string, mode governance.Mode) (map[string]any, []apierr.FieldError) {
	root := runAs == runAsRoot
	values, errs := checkValues(pin.contract, raw, root, false)
	for i, p := range pin.contract {
		_, given := values[p.Name]
		if _, bad := raw[p.Name]; bad && !given {
			continue // already reported
		}
		if p.Required && !given && p.Default == nil && !(mode == governance.Manual && p.Manual) {
			errs = append(errs, apierr.Field("/arguments/"+p.Name, apierr.FieldRequired, "This parameter needs a value (the revision fixes it for every run)"))
		}
		// A Manual string default is checked by scripts.RootErrors below, whatever the revision gives.
		if root && !given && !p.Manual && p.Default != nil {
			if s, ok := p.Default.(string); ok && !scripts.RootSafeString.MatchString(s) {
				errs = append(errs, apierr.Field(fmt.Sprintf("/parameters/%d", i), apierr.FieldInvalidFormat,
					"A script that runs as root only receives strings matching ^[A-Za-z0-9._:/@+-]{1,256}$; this default does not"))
			}
		}
	}
	if root {
		errs = append(errs, scripts.RootErrors(pin.contract)...)
		// Every enum value can reach the script (as the revision value, the default or a Manual choice), so a root
		// revision needs all of them inside the safe set.
		for i, p := range pin.contract {
			if p.Type != scripts.TypeEnum {
				continue
			}
			for j, v := range p.Values {
				if !scripts.RootSafeString.MatchString(v) {
					errs = append(errs, apierr.Field(fmt.Sprintf("/parameters/%d/values/%d", i, j), apierr.FieldInvalidFormat,
						"A script that runs as root only receives strings matching ^[A-Za-z0-9._:/@+-]{1,256}$; this enum value does not"))
				}
			}
		}
	}
	return values, errs
}

// manualArgumentErrors validates the Manual values of a run against the published version and returns them canonical
// with the effective map. Only parameters marked manual may be given; afterwards every required parameter must have a
// value.
func manualArgumentErrors(pin scriptPin, revision map[string]any, raw map[string]json.RawMessage, runAs string) (manual, effective map[string]any, errs []apierr.FieldError) {
	manual, errs = checkValues(pin.contract, raw, runAs == runAsRoot, true)
	if len(errs) > 0 {
		return nil, nil, errs
	}
	effective = effectiveArguments(pin.contract, revision, manual)
	for _, p := range pin.contract {
		if p.Required && effective[p.Name] == nil {
			errs = append(errs, apierr.Field("/arguments/"+p.Name, apierr.FieldRequired, "This parameter needs a value for this run"))
		}
	}
	return manual, effective, errs
}

// revisionScript is the script part of a stored revision.
type revisionScript struct {
	kind, runAs string
	version     *uuid.UUID
	digest      []byte
	arguments   map[string]any
}

func loadRevisionScript(ctx context.Context, tx pgx.Tx, revision uuid.UUID) (revisionScript, error) {
	var s revisionScript
	var args []byte
	err := tx.QueryRow(ctx, `SELECT task_kind,run_as,script_version_id,script_digest,arguments FROM cronhub.job_revisions WHERE id=$1`, revision).
		Scan(&s.kind, &s.runAs, &s.version, &s.digest, &args)
	if err == nil {
		s.arguments, err = decodeStoredArguments(args)
	}
	return s, err
}

// stampExecution records the arguments of a new script execution (sections 4.3 and 6.1): the effective arguments
// digest always, and for a Manual run the Manual values and their digest. A catalog execution is left as it was
// (all three NULL). Computed once, when the execution is created (dispatch, Manual run, the first Local report).
func stampExecution(ctx context.Context, tx pgx.Tx, execution uuid.UUID, manual map[string]any, isManual bool) error {
	var kind string
	var revArgs, params []byte
	err := tx.QueryRow(ctx, `SELECT r.task_kind,r.arguments,coalesce(v.parameters,'[]'::jsonb) FROM cronhub.job_executions e
 JOIN cronhub.job_revisions r ON r.id=e.revision_id LEFT JOIN cronhub.script_versions v ON v.id=r.script_version_id WHERE e.id=$1`, execution).
		Scan(&kind, &revArgs, &params)
	if err != nil || kind != taskKindScript {
		return err
	}
	var contract []scripts.Param
	if err = json.Unmarshal(params, &contract); err != nil {
		return err
	}
	revision, err := decodeStoredArguments(revArgs)
	if err != nil {
		return err
	}
	effective, err := argumentsDigest(effectiveArguments(contract, revision, manual))
	if err != nil {
		return err
	}
	if !isManual {
		_, err = tx.Exec(ctx, `UPDATE cronhub.job_executions SET effective_args_digest=$2 WHERE id=$1 AND effective_args_digest IS NULL`, execution, effective)
		return err
	}
	digest, err := argumentsDigest(manual)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE cronhub.job_executions SET arguments=$2::jsonb,arguments_digest=$3,effective_args_digest=$4 WHERE id=$1`,
		execution, canonicalJSON(manual), digest, effective)
	return err
}

// scriptDelivery is what a runner receives for a script revision (claim reply and Local grant; the wire contract of
// R3, documented in docs/architecture/managed-scripts.md section 6.5): the pinned version, the account and the
// effective arguments of this execution (without an execution: the revision's, as for a Local tick).
type scriptDelivery struct {
	VersionID   uuid.UUID
	SHA256      string
	Interpreter string
	Size        int
	RunAs       string
	Arguments   map[string]any
	// MemoryMax is the revision's memory limit in bytes (nil: the machine default). Sent only when set, and only to a
	// runner that advertises memory_max/1; covered by the Local snapshot digest.
	MemoryMax *int64
}

func (d scriptDelivery) fields() map[string]any {
	args := d.Arguments
	if args == nil {
		args = map[string]any{}
	}
	out := map[string]any{
		"task_kind": taskKindScript,
		"script":    map[string]any{"version_id": d.VersionID, "sha256": d.SHA256, "interpreter": d.Interpreter, "size": d.Size},
		"run_as":    d.RunAs,
		"arguments": args,
	}
	if d.MemoryMax != nil {
		out["memory_max"] = *d.MemoryMax
	}
	return out
}

func loadScriptDelivery(ctx context.Context, tx pgx.Tx, revision, execution uuid.UUID) (scriptDelivery, error) {
	var d scriptDelivery
	var revArgs, params, manualArgs []byte
	err := tx.QueryRow(ctx, `SELECT r.script_version_id,encode(r.script_digest,'hex'),v.interpreter,octet_length(v.content),r.run_as,r.arguments,v.parameters,
 (SELECT e.arguments FROM cronhub.job_executions e WHERE e.id=$2),r.memory_max
 FROM cronhub.job_revisions r JOIN cronhub.script_versions v ON v.id=r.script_version_id WHERE r.id=$1`, revision, execution).
		Scan(&d.VersionID, &d.SHA256, &d.Interpreter, &d.Size, &d.RunAs, &revArgs, &params, &manualArgs, &d.MemoryMax)
	if err != nil {
		return d, err
	}
	var contract []scripts.Param
	if err = json.Unmarshal(params, &contract); err != nil {
		return d, err
	}
	rev, err := decodeStoredArguments(revArgs)
	if err != nil {
		return d, err
	}
	manual, err := decodeStoredArguments(manualArgs)
	if err != nil {
		return d, err
	}
	d.Arguments = effectiveArguments(contract, rev, manual)
	if execution != uuid.Nil {
		// Guard for execution paths that do not stamp (a future rerun, a row written by older code): what is delivered
		// must be what effective_args_digest says, and the root first start needs the digest. Every path that creates
		// a script execution should call stampExecution itself (ADR 6.9); this only fills a missing digest, from the
		// same values it delivers, and never changes a stamped one.
		digest, err := argumentsDigest(d.Arguments)
		if err != nil {
			return d, err
		}
		if _, err = tx.Exec(ctx, `UPDATE cronhub.job_executions SET effective_args_digest=$2 WHERE id=$1 AND effective_args_digest IS NULL`, execution, digest); err != nil {
			return d, err
		}
	}
	return d, nil
}

// recordRootStart keeps the first start of (runner, code, run_as, effective arguments) for the root_new_digest
// incident (section 4.3), in the transaction of the Central start or the Local report. A repeat changes nothing.
// at is the server instant the center learned of the start (for Local, the report, which can come hours later).
func recordRootStart(ctx context.Context, tx pgx.Tx, runner, attempt, execution uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO cronhub.root_first_starts(runner_id,code_ref,run_as,effective_args_digest,first_started_at,attempt_id)
 SELECT $1,'`+rootCodeRefPrefix+`'||encode(r.script_digest,'hex'),r.run_as,e.effective_args_digest,$4,$2
 FROM cronhub.job_executions e JOIN cronhub.job_revisions r ON r.id=e.revision_id
 WHERE e.id=$3 AND r.task_kind='`+taskKindScript+`' AND r.run_as='`+runAsRoot+`' AND e.effective_args_digest IS NOT NULL
 ON CONFLICT DO NOTHING`, runner, attempt, execution, at)
	return err
}

// recordRootCatalogStart is recordRootStart for a catalog revision (section 4.3): it keeps the first start of
// (runner, catalog code reference, root, digest of no arguments) when the runner's stored catalog advertises the
// revision's entry as root, and does nothing otherwise (a non-root entry, a script revision, an older runner).
//
// runAs is what a Local report said the run was ("root", "catalog", or "" for the catalog mark of the moment).
func recordRootCatalogStart(ctx context.Context, tx pgx.Tx, runner, attempt, revision uuid.UUID, at time.Time, runAs string) error {
	// Two starts of one runner must not both see "no digested reference yet" and both become the silent baseline. Every
	// machine request already holds this binding row FOR UPDATE from its gate to the commit (machine), which serializes
	// them; taking it here makes the rule hold for any caller, and costs nothing when it is held already. The plugin
	// role cannot use advisory locks, so a row lock is the tool (incidents.go says the same).
	if _, err := tx.Exec(ctx, `SELECT FROM cronhub.runner_bindings WHERE runner_id=$1 FOR UPDATE`, runner); err != nil {
		return err
	}
	// Silent baseline: the first digested reference of an entry whose bare reference this runner already started as
	// root is the upgrade of the runner to catalog_digest/1, not new code. It is written (so the key is known and a
	// step down and up does not repeat it) with a NULL attempt_id, which the incident pass does not join. A brand-new
	// entry, and a second digested reference of the same entry (a changed executable), keep their attempt and alert.
	_, err := tx.Exec(ctx, `WITH c AS (SELECT `+catalogCodeRefSQL+` AS ref
 FROM cronhub.job_revisions r JOIN cronhub.runner_bindings b ON b.runner_id=$1
 WHERE r.id=$3 AND `+rootCatalogSQL("$6::text")+`)
 INSERT INTO cronhub.root_first_starts(runner_id,code_ref,run_as,effective_args_digest,first_started_at,attempt_id)
 SELECT $1,c.ref,'`+runAsRoot+`',$5,$4,
  CASE WHEN position('`+rootDigestSeparator+`' in c.ref)>0
        AND EXISTS(SELECT FROM cronhub.root_first_starts o WHERE o.runner_id=$1 AND o.run_as='`+runAsRoot+`' AND o.effective_args_digest=$5
                   AND o.code_ref=split_part(c.ref,'`+rootDigestSeparator+`',1))
        AND NOT EXISTS(SELECT FROM cronhub.root_first_starts o WHERE o.runner_id=$1 AND o.run_as='`+runAsRoot+`' AND o.effective_args_digest=$5
                   AND starts_with(o.code_ref,split_part(c.ref,'`+rootDigestSeparator+`',1)||'`+rootDigestSeparator+`'))
       THEN NULL::uuid ELSE $2::uuid END
 FROM c ON CONFLICT DO NOTHING`, runner, attempt, revision, at, emptyArgumentsDigest[:], runAs)
	return err
}

// machineScriptAudit returns the root and script fields of a machine audit entry (section 4.3): run_as and
// script_digest for a script revision; run_as root and code_ref for a catalog revision whose entry the runner
// advertises as root; nil for any other catalog revision (the entry's own account, as before).
func machineScriptAudit(ctx context.Context, tx pgx.Tx, revision, runner uuid.UUID, runAsReport string) (map[string]any, error) {
	var kind, runAs string
	var digest, codeRef *string
	err := tx.QueryRow(ctx, `SELECT r.task_kind,r.run_as,encode(r.script_digest,'hex'),CASE WHEN `+rootCatalogSQL("$3::text")+` THEN `+catalogCodeRefSQL+` END
 FROM cronhub.job_revisions r LEFT JOIN cronhub.runner_bindings b ON b.runner_id=$2 WHERE r.id=$1`, revision, runner, runAsReport).Scan(&kind, &runAs, &digest, &codeRef)
	if err != nil {
		return nil, err
	}
	if kind == taskKindCatalog && codeRef != nil {
		return map[string]any{"run_as": runAsRoot, "code_ref": *codeRef}, nil
	}
	if kind != taskKindScript || digest == nil {
		return nil, nil
	}
	return map[string]any{"run_as": runAs, "script_digest": *digest}, nil
}

func hexDigest(b []byte) string { return hex.EncodeToString(b) }

// scriptInterpreters is the closed interpreter set a profile may advertise.
func scriptInterpreters() []string { return scripts.Interpreters }
