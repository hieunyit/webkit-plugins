package backend

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/calendar"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/plugins/cronhub/backend/internal/scripts"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

// refErrors reports each malformed catalog/policy reference as its own field error.
// Offline validity bounds in seconds: the plan's 4 hours for a low-risk task (line 38) and a floor that leaves room
// for the runner's sync interval and its safety margin.
const (
	offlineMinSeconds = 300
	offlineMaxSeconds = 14400

	// localCapability is what a runner advertises in its heartbeat when it can own a schedule offline.
	localCapability = "local_schedule/1"

	// Run maximum of a revision (managed-scripts.md 2.1): 60 s to the platform cap of 6 h (ledger.MaxAttemptCeiling,
	// the same bounds as the job_revisions CHECK and the workspace max_run_cap_seconds).
	maxRunMinSeconds = 60
	maxRunMaxSeconds = int(ledger.MaxAttemptCeiling / time.Second)
	// longRunCapability is what a runner advertises when it has slots, the claim-time ceiling and drain. A runner
	// without it accepts a revision only when max_run_seconds is exactly longRunThresholdSeconds (the old 1 h limit):
	// its own catalog timeout runs up to 1 h from the start and it does not know the ceiling, so a longer value could
	// outlive its timeout and a shorter one would end its lease (lease_limit_reached, SIGKILL, unknown) before it.
	longRunCapability = "long_run/1"
	// cancelSignalCapability: the runner reads cancel_requested in check replies (a strict decoder would refuse it).
	cancelSignalCapability  = "cancel_signal/1"
	longRunThresholdSeconds = int(ledger.LongRunThreshold / time.Second)
)

func refErrors(c changeRequest) []apierr.FieldError {
	var errs []apierr.FieldError
	for _, f := range []struct{ pointer, value string }{
		{"/catalog_id", c.CatalogID}, {"/catalog_version", c.CatalogVersion}, {"/policy_id", c.PolicyID}, {"/policy_version", c.PolicyVersion},
	} {
		switch {
		case f.value == "":
			errs = append(errs, apierr.Field(f.pointer, apierr.FieldRequired, "This field is required"))
		case !ident.MatchString(f.value):
			errs = append(errs, apierr.Field(f.pointer, apierr.FieldInvalidFormat, "Must start with a letter or digit and contain only letters, digits, '.', '_' or '-' (max 128)"))
		}
	}
	return errs
}

// requestErrors validates the request fields of a job revision.
func requestErrors(c change) []apierr.FieldError {
	var errs []apierr.FieldError
	switch c.TaskKind {
	case "", taskKindCatalog:
		errs = refErrors(c.changeRequest)
		// run_as for a catalog entry (its account comes from the machine catalog) is not offered yet.
		for _, f := range []struct {
			pointer string
			set     bool
		}{{"/script_version_id", c.ScriptVersionID != nil}, {"/run_as", c.RunAs != ""}, {"/arguments", c.Arguments != nil}} {
			if f.set {
				errs = append(errs, apierr.Field(f.pointer, apierr.FieldInvalidFormat, "Only a script revision (task_kind script) takes this field"))
			}
		}
	case taskKindScript:
		ref := c.changeRequest
		ref.CatalogID, ref.CatalogVersion = "x", "x" // a script revision has no catalog entry; the policy stays required
		errs = refErrors(ref)
		for _, f := range []struct {
			pointer string
			set     bool
		}{{"/catalog_id", c.CatalogID != ""}, {"/catalog_version", c.CatalogVersion != ""}} {
			if f.set {
				errs = append(errs, apierr.Field(f.pointer, apierr.FieldInvalidFormat, "A script revision has no catalog entry"))
			}
		}
		if c.ScriptVersionID == nil || *c.ScriptVersionID == uuid.Nil {
			errs = append(errs, apierr.Field("/script_version_id", apierr.FieldRequired, "A script revision names the script version it runs"))
		}
		switch {
		case c.RunAs == "":
			errs = append(errs, apierr.Field("/run_as", apierr.FieldRequired, "A script revision names the account it runs as"))
		case c.RunAs == runAsCatalog || !runAsName.MatchString(c.RunAs):
			errs = append(errs, apierr.Field("/run_as", apierr.FieldInvalidFormat, "run_as is an account name: lowercase letters, digits, '_' or '-', at most 32, starting with a letter or '_'"))
		}
		if len(c.Arguments) > scripts.MaxParameters {
			errs = append(errs, apierr.Field("/arguments", apierr.FieldTooLong, "At most 32 arguments"))
		}
	default:
		errs = append(errs, apierr.Field("/task_kind", apierr.FieldNotInEnum, "task_kind must be catalog or script"))
	}
	switch {
	case len(c.TargetIDs) == 0:
		errs = append(errs, apierr.Field("/target_ids", apierr.FieldRequired, "At least one target is required"))
	case len(c.TargetIDs) > 128:
		errs = append(errs, apierr.Field("/target_ids", apierr.FieldTooLong, "At most 128 targets"))
	default:
		seen := make(map[uuid.UUID]bool, len(c.TargetIDs))
		for i, id := range c.TargetIDs {
			pointer := "/target_ids/" + strconv.Itoa(i)
			if id == uuid.Nil {
				errs = append(errs, apierr.Field(pointer, apierr.FieldInvalidFormat, "Target ID must not be the nil UUID"))
			} else if seen[id] {
				errs = append(errs, apierr.Field(pointer, apierr.FieldDuplicate, "Duplicate target"))
			}
			seen[id] = true
		}
	}
	switch c.Mode {
	case governance.Manual:
		if c.Schedule != "" {
			errs = append(errs, apierr.Field("/schedule", apierr.FieldInvalidFormat, "Manual jobs have no schedule"))
		}
		if c.Timezone != "" {
			errs = append(errs, apierr.Field("/timezone", apierr.FieldInvalidFormat, "Manual jobs have no timezone"))
		}
	case governance.Central, governance.Local:
		if _, err := calendar.Parse(c.Schedule, c.Timezone); err != nil {
			errs = append(errs, apierr.Field("/schedule", apierr.FieldInvalidFormat, "Invalid schedule or timezone"))
		}
	default:
		errs = append(errs, apierr.Field("/mode", apierr.FieldNotInEnum, "Mode must be manual, central or local"))
	}
	switch ttl := c.OfflineTTLSeconds; {
	case c.Mode == governance.Local && ttl == nil:
		errs = append(errs, apierr.Field("/offline_ttl_seconds", apierr.FieldRequired, "A local job needs its offline validity in seconds"))
	case c.Mode == governance.Local && (*ttl < offlineMinSeconds || *ttl > offlineMaxSeconds):
		errs = append(errs, apierr.Field("/offline_ttl_seconds", apierr.FieldOutOfRange, "Offline validity must be between 300 and 14400 seconds"))
	case c.Mode != governance.Local && ttl != nil:
		errs = append(errs, apierr.Field("/offline_ttl_seconds", apierr.FieldInvalidFormat, "Only a local job has an offline validity"))
	}
	if m := c.MaxRunSeconds; m != nil && (*m < maxRunMinSeconds || *m > maxRunMaxSeconds) {
		errs = append(errs, apierr.Field("/max_run_seconds", apierr.FieldOutOfRange, "Maximum run time must be between 60 and 21600 seconds"))
	}
	if m := c.MemoryMax.Bytes; m != nil {
		switch {
		case !memoryMaxInRange(*m):
			errs = append(errs, apierr.Field("/memory_max", apierr.FieldOutOfRange, "Memory limit must be between 64 MiB and 1 TiB (67108864 to 1099511627776 bytes)"))
		case c.taskKind() != taskKindScript:
			errs = append(errs, apierr.Field("/memory_max", apierr.FieldInvalidFormat, "Only a script revision (task_kind script) takes a memory limit"))
		}
	}
	if c.op == "create_job" {
		if !ident.MatchString(c.Slug) {
			errs = append(errs, apierr.Field("/slug", apierr.FieldInvalidFormat, "Invalid slug"))
		}
		if !ident.MatchString(c.Env) || c.Env != strings.ToLower(c.Env) {
			errs = append(errs, apierr.Field("/env", apierr.FieldInvalidFormat, "Environment must be lowercase letters, digits, '.', '_' or '-'"))
		}
	}
	return errs
}
func changeSettings(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	if errs := refErrors(c.changeRequest); len(errs) > 0 {
		return changed{}, apierr.Validation(errs...)
	}
	if m := c.OfflineMaxSeconds; m != nil && (*m < 0 || *m > offlineMaxSeconds) {
		return changed{}, invalidField("/offline_max_seconds", apierr.FieldOutOfRange, "Offline maximum must be between 0 (off) and 14400 seconds")
	}
	// The workspace cap on max_run_seconds (D6, default 21600). Lowering it never touches a running attempt or a
	// stored revision: a stored revision above the new cap can no longer be approved, published, rolled back to or run
	// (409), the same rule as offline_max_seconds.
	if m := c.MaxRunCapSeconds; m != nil && (*m < maxRunMinSeconds || *m > maxRunMaxSeconds) {
		return changed{}, invalidField("/max_run_cap_seconds", apierr.FieldOutOfRange, "Maximum run time cap must be between 60 and 21600 seconds")
	}
	// Tightening or loosening it never touches a published job; approve and publish read it (control_approval.go).
	if v := c.SelfApproval; v != nil && !slices.Contains(selfApprovalValues, *v) {
		return changed{}, invalidField("/self_approval", apierr.FieldNotInEnum, "self_approval must be one of "+strings.Join(selfApprovalValues, ", "))
	}
	var version governance.Version
	var err error
	// The audit entry records the old and the new value. A workspace without a row has the default.
	previous, current := selfApprovalAllowed, ""
	if c.version == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO cronhub.scope_settings(scope_id,version,catalog_id,catalog_version,policy_id,policy_version,offline_max_seconds,max_run_cap_seconds,self_approval)
 VALUES($1,1,$2,$3,$4,$5,coalesce($6,0),coalesce($7::int,$8::int),coalesce($9::text,$10::text)) ON CONFLICT DO NOTHING RETURNING version,self_approval`, c.scope, c.CatalogID, c.CatalogVersion, c.PolicyID, c.PolicyVersion, c.OfflineMaxSeconds, c.MaxRunCapSeconds, maxRunMaxSeconds, c.SelfApproval, selfApprovalAllowed).Scan(&version, &current)
	} else {
		err = tx.QueryRow(ctx, `SELECT self_approval FROM cronhub.scope_settings WHERE scope_id=$1 AND version=$2 FOR NO KEY UPDATE`, c.scope, c.version).Scan(&previous)
		if err == nil {
			err = tx.QueryRow(ctx, `UPDATE cronhub.scope_settings SET version=version+1,catalog_id=$2,catalog_version=$3,policy_id=$4,policy_version=$5,
 offline_max_seconds=coalesce($7,offline_max_seconds),max_run_cap_seconds=coalesce($8,max_run_cap_seconds),self_approval=coalesce($9,self_approval) WHERE scope_id=$1 AND version=$6 RETURNING version,self_approval`,
				c.scope, c.CatalogID, c.CatalogVersion, c.PolicyID, c.PolicyVersion, c.version, c.OfflineMaxSeconds, c.MaxRunCapSeconds, c.SelfApproval).Scan(&version, &current)
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = governance.ErrStaleVersion
	}
	return changed{ID: c.scope, Version: version, audit: map[string]any{"self_approval": current, "previous_self_approval": previous}}, err
}

// checkTargets validates a revision against the workspace settings and its targets. For a new revision (create_job,
// revise) it also fills in the default max_run_seconds, min(21600, workspace max_run_cap_seconds) (D9).
func checkTargets(ctx context.Context, tx pgx.Tx, c *change) error {
	var matching bool
	var offlineMax, maxRunCap int
	kind := c.taskKind()
	if kind == taskKindScript && c.pin == nil {
		return errInput // the caller reads the pinned version first
	}
	err := tx.QueryRow(ctx, `SELECT policy_id=$4 AND policy_version=$5 AND ($6='`+taskKindScript+`' OR (catalog_id=$2 AND catalog_version=$3)),offline_max_seconds,max_run_cap_seconds,self_approval
 FROM cronhub.scope_settings WHERE scope_id=$1 FOR SHARE`, c.scope, c.CatalogID, c.CatalogVersion, c.PolicyID, c.PolicyVersion, kind).Scan(&matching, &offlineMax, &maxRunCap, &c.selfApproval)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !matching) {
		return governance.ErrConflict
	}
	if err != nil {
		return err
	}
	written := c.op == "create_job" || c.op == "revise"
	// Offline is off by default (plan line 38): a Local revision needs the workspace opt-in to cover its window.
	// The stored revision keeps its window, so a later opt-out makes publishing it a state conflict.
	if c.Mode == governance.Local && (c.OfflineTTLSeconds == nil || *c.OfflineTTLSeconds > offlineMax) {
		if written {
			return invalidField("/offline_ttl_seconds", apierr.FieldOutOfRange, "The workspace settings do not allow this offline validity (offline_max_seconds)")
		}
		return governance.ErrConflict
	}
	if c.MaxRunSeconds == nil {
		if !written {
			return governance.ErrConflict // a stored revision always has its value; never invent one for it
		}
		// The default is min(21600, max_run_cap_seconds) (D9), lowered to what every target accepts: its advertised
		// machine cap for a long_run/1 runner, and exactly 3600 as soon as one target lacks long_run/1 (even under a
		// lower workspace cap, which is then refused below rather than given to a runner that cannot honour it). So a
		// fleet of older runners, and a client that does not know the field yet, keep writing revisions as before; an
		// explicit value is checked strictly below.
		var older bool
		var accepted int
		if err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(NOT b.capabilities @> ARRAY[$4::text] OR ($6::text='local' AND NOT b.capabilities @> ARRAY[$7::text])),false),
 coalesce(min(CASE WHEN jsonb_typeof(b.profile->'max_run_seconds')='number' THEN least(floor((b.profile->>'max_run_seconds')::numeric),$5::int)::int ELSE $5::int END),$5::int)
 FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.scope_id=$1 AND r.env=$2 AND r.id=ANY($3::uuid[])`,
			c.scope, c.Env, c.TargetIDs, longRunCapability, maxRunMaxSeconds, string(c.Mode), localOverlapCapability).Scan(&older, &accepted); err != nil {
			return err
		}
		def := max(maxRunMinSeconds, min(maxRunCap, accepted))
		if older {
			def = longRunThresholdSeconds
		}
		c.MaxRunSeconds = &def
	}
	maxRun := *c.MaxRunSeconds
	if maxRun > maxRunCap {
		if written {
			return invalidField("/max_run_seconds", apierr.FieldOutOfRange, fmt.Sprintf("The workspace settings allow at most %d seconds (max_run_cap_seconds)", maxRunCap))
		}
		return governance.ErrConflict
	}
	// Claims and starts lock the binding and revalidate the catalog. Keep
	// this lookup read-only to preserve the lock order with those requests.
	// A target fails for the first reason that applies: not an eligible runner, (script revisions) no managed_script/1,
	// the interpreter or the account not advertised in its heartbeat profile (root: profile.root true), no long_run/1
	// for a value other than exactly 3600, or an advertised machine cap (heartbeat profile max_run_seconds, when
	// present) below the value. The profile is advisory: the runner re-checks its own opt-in at every start (4.2).
	// A Local grant that depends on the overlap policy, or on a run maximum other than 3600 s that the catalog grant
	// cannot carry, needs a runner that advertises local_overlap/1 (managed-scripts.md 3.3, PR R2).
	needsOverlap := c.Mode == governance.Local && (c.ConcurrencyPolicy != policySkip || (kind == taskKindCatalog && maxRun != longRunThresholdSeconds))
	var interpreter string
	if c.pin != nil {
		interpreter = c.pin.interpreter
	}
	rows, err := tx.Query(ctx, `SELECT t.i-1,CASE WHEN b.runner_id IS NULL THEN 'target'
 WHEN $13='`+taskKindScript+`' AND NOT b.capabilities @> ARRAY[$16::text] THEN 'script'
 WHEN $13='`+taskKindScript+`' AND NOT coalesce(b.profile->'interpreters' ? $14,false) THEN 'interpreter'
 WHEN $13='`+taskKindScript+`' AND NOT (CASE WHEN $15='`+runAsRoot+`' THEN coalesce(b.profile @> '{"root":true}'::jsonb,false) ELSE coalesce(b.profile->'accounts' ? $15,false) END) THEN 'run_as'
 WHEN $17::bool AND NOT b.capabilities @> ARRAY[$18::text] THEN 'local_overlap'
 WHEN $19::bool AND NOT b.capabilities @> ARRAY[$20::text] THEN 'memory'
 WHEN $10::int<>$11::int AND NOT b.capabilities @> ARRAY[$12::text] THEN 'long_run' ELSE 'machine_cap' END,
 CASE WHEN jsonb_typeof(b.profile->'max_run_seconds')='number' THEN least(floor((b.profile->>'max_run_seconds')::numeric),1000000000)::bigint END
 FROM unnest($3::uuid[]) WITH ORDINALITY AS t(id,i)
 LEFT JOIN LATERAL (SELECT b.runner_id,b.capabilities,b.profile FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id
 WHERE r.scope_id=$1 AND r.env=$2 AND r.id=t.id AND b.disabled_at IS NULL AND b.revoked_at IS NULL
 AND ($13='`+taskKindScript+`' OR b.catalog @> jsonb_build_array(jsonb_build_object('task_id',$4::text,'task_version',$5::text,'policy_id',$6::text,'policy_version',$7::text)))
 AND ($8::text<>'local' OR b.capabilities @> ARRAY[$9::text])) b ON true
 WHERE b.runner_id IS NULL OR ($10::int<>$11::int AND NOT b.capabilities @> ARRAY[$12::text]) OR ($17::bool AND NOT b.capabilities @> ARRAY[$18::text])
 OR ($19::bool AND NOT b.capabilities @> ARRAY[$20::text])
 OR ($13='`+taskKindScript+`' AND NOT (coalesce(b.capabilities @> ARRAY[$16::text],false) AND coalesce(b.profile->'interpreters' ? $14,false)
     AND CASE WHEN $15='`+runAsRoot+`' THEN coalesce(b.profile @> '{"root":true}'::jsonb,false) ELSE coalesce(b.profile->'accounts' ? $15,false) END))
 OR CASE WHEN jsonb_typeof(b.profile->'max_run_seconds')='number' THEN (b.profile->>'max_run_seconds')::numeric<$10::int ELSE false END
 ORDER BY t.i`, c.scope, c.Env, c.TargetIDs, c.CatalogID, c.CatalogVersion, c.PolicyID, c.PolicyVersion, string(c.Mode), localCapability,
		maxRun, longRunThresholdSeconds, longRunCapability, kind, interpreter, c.RunAs, managedScriptCapability, needsOverlap, localOverlapCapability, c.memory != nil, memoryMaxCapability)
	if err != nil {
		return err
	}
	defer rows.Close()
	var invalid targetErrors
	for rows.Next() {
		var e targetError
		if err = rows.Scan(&e.index, &e.reason, &e.machineCap); err != nil {
			return err
		}
		invalid = append(invalid, e)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(invalid) > 0 {
		return invalid
	}
	return nil
}

// targetErrors lists the target_ids that cannot take the revision: not an enabled runner of this scope and environment
// advertising the task and policy (reason target), no long_run/1 for a run above 1 h (long_run), or a machine cap
// below max_run_seconds (machine_cap). The request that submitted them answers 422 with /target_ids/<i> or
// /max_run_seconds; a stored revision whose runners changed since is a state conflict (409).
type targetErrors []targetError

type targetError struct {
	index      int
	reason     string
	machineCap *int64
}

func (e targetErrors) Error() string { return "invalid revision targets" }

// taskKind is the revision's task kind, catalog when the request leaves it out (older clients).
func (c change) taskKind() string {
	if c.TaskKind == "" {
		return taskKindCatalog
	}
	return c.TaskKind
}

func (e targetErrors) validation() error {
	errs := make([]apierr.FieldError, len(e))
	for n, t := range e {
		pointer := "/target_ids/" + strconv.Itoa(t.index)
		switch t.reason {
		case "local_overlap":
			errs[n] = apierr.Field(pointer, apierr.FieldInvalidFormat, "This runner does not advertise local_overlap/1: a Local revision may only use the skip policy and a maximum run time of exactly 3600 seconds on it")
		case "memory":
			errs[n] = apierr.Field("/memory_max", apierr.FieldInvalidFormat, fmt.Sprintf("Target %d does not advertise memory_max/1: it cannot apply a per-job memory limit (update the runner, or send memory_max null to clear a limit this revision inherited)", t.index))
		case "long_run":
			errs[n] = apierr.Field(pointer, apierr.FieldInvalidFormat, "This runner does not advertise long_run/1: its maximum run time must be exactly 3600 seconds")
		case "script":
			errs[n] = apierr.Field(pointer, apierr.FieldInvalidFormat, "This runner does not advertise managed_script/1: it cannot run managed scripts")
		case "interpreter":
			errs[n] = apierr.Field("/script_version_id", apierr.FieldInvalidFormat, fmt.Sprintf("Target %d does not offer the interpreter of this script version", t.index))
		case "run_as":
			errs[n] = apierr.Field("/run_as", codeRunAsNotOffered, fmt.Sprintf("Target %d does not offer this account", t.index))
		case "machine_cap":
			limit := int64(0)
			if t.machineCap != nil {
				limit = *t.machineCap
			}
			msg := fmt.Sprintf("Target %d allows runs of at most %d seconds", t.index, limit)
			if limit < maxRunMinSeconds {
				msg = fmt.Sprintf("Target %d advertises a maximum run time of %d seconds, below the 60-second minimum: raise execution.max_run_seconds on that machine", t.index, limit)
			}
			errs[n] = apierr.Field("/max_run_seconds", apierr.FieldOutOfRange, msg)
		default:
			errs[n] = apierr.Field(pointer, apierr.FieldInvalidFormat, "Not an enabled runner of this scope and environment that advertises the task and policy")
		}
	}
	return apierr.Validation(errs...)
}

// stored converts a target failure of an already stored revision into a state conflict.
func stored(err error) error {
	var te targetErrors
	if errors.As(err, &te) {
		return governance.ErrConflict
	}
	return err
}

func lockJob(ctx context.Context, tx pgx.Tx, c *change) (*uuid.UUID, error) {
	var ver governance.Version
	var active *uuid.UUID
	err := tx.QueryRow(ctx, `SELECT version,env,active_revision_id FROM cronhub.jobs WHERE scope_id=$1 AND id=$2 AND archived_at IS NULL FOR UPDATE`, c.scope, c.id).Scan(&ver, &c.Env, &active)
	if err == nil && ver != c.version {
		return nil, governance.ErrStaleVersion
	}
	return active, err
}
func writeRevision(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	if errs := requestErrors(c); len(errs) > 0 {
		return changed{}, apierr.Validation(errs...)
	}
	inheritedPolicy, inheritedParallel := policySkip, 1
	if c.MemoryMax.Set {
		c.memory = c.MemoryMax.Bytes
	}
	if c.op == "create_job" {
		c.id = uuid.New()
		_, err := tx.Exec(ctx, `INSERT INTO cronhub.jobs(id,scope_id,env,slug,created_by,created_at,create_reason) VALUES($1,$2,$3,$4,$5,$6,$7)`, c.id, c.scope, c.Env, c.Slug, c.actor, c.now, c.Reason)
		if err != nil {
			return changed{}, err
		}
	} else {
		if _, err := lockJob(ctx, tx, &c); err != nil {
			return changed{}, err
		}
		// A revision that does not name max_run_seconds keeps the latest revision's value (a client that does not
		// know the field must not reset it); it is then checked like an explicit value.
		if c.MaxRunSeconds == nil {
			var inherited int
			if err := tx.QueryRow(ctx, `SELECT max_run_seconds FROM cronhub.job_revisions WHERE job_id=$1 ORDER BY revision_number DESC LIMIT 1`, c.id).Scan(&inherited); err != nil {
				return changed{}, err
			}
			c.MaxRunSeconds = &inherited
		}
		// The same for memory_max (absent: keep the latest revision's value, null: back to the machine default). A
		// catalog revision has none, so a value inherited from an older script revision is not carried over to it.
		if !c.MemoryMax.Set && c.taskKind() == taskKindScript {
			var inherited *int64
			if err := tx.QueryRow(ctx, `SELECT memory_max FROM cronhub.job_revisions WHERE job_id=$1 ORDER BY revision_number DESC LIMIT 1`, c.id).Scan(&inherited); err != nil {
				return changed{}, err
			}
			c.memory = inherited
		}
		// The same for the overlap policy: a client that does not know it keeps the latest revision's pair.
		if err := tx.QueryRow(ctx, `SELECT concurrency_policy,max_parallel FROM cronhub.job_revisions WHERE job_id=$1 ORDER BY revision_number DESC LIMIT 1`, c.id).Scan(&inheritedPolicy, &inheritedParallel); err != nil {
			return changed{}, err
		}
	}
	if errs := resolvePolicy(&c, inheritedPolicy, inheritedParallel); len(errs) > 0 {
		return changed{}, apierr.Validation(errs...)
	}
	var arguments map[string]any
	if c.taskKind() == taskKindScript {
		var err error
		if arguments, err = pinScript(ctx, tx, &c); err != nil {
			return changed{}, err
		}
	}
	if err := checkTargets(ctx, tx, &c); err != nil {
		var te targetErrors
		if errors.As(err, &te) {
			err = te.validation()
		}
		return changed{}, err
	}
	targetMode := governance.Pinned
	if len(c.TargetIDs) > 1 {
		targetMode = governance.FanOut
	}
	return insertSubmittedRevision(ctx, tx, c, targetMode, nil, arguments)
}

// pinScript reads the script version a new revision names (in the caller's scope, script row share-locked against a
// concurrent archive) and validates the arguments against its contract. The digest is the server's: the revision
// pins (script_version_id, script_digest), and the composite foreign key keeps the pair true.
func pinScript(ctx context.Context, tx pgx.Tx, c *change) (map[string]any, error) {
	pin, err := loadScriptPin(ctx, tx, c.scope, *c.ScriptVersionID, true)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, invalidField("/script_version_id", apierr.FieldInvalidFormat, "Not a script version of this workspace")
	}
	if err != nil {
		return nil, err
	}
	switch {
	case pin.revoked:
		return nil, errScriptRevoked()
	case pin.archived:
		return nil, apierr.New(codeScriptArchived).WithDetail("An archived script cannot be used by a new revision")
	}
	arguments, errs := revisionArgumentErrors(pin, c.Arguments, c.RunAs, c.Mode)
	if len(errs) > 0 {
		return nil, apierr.Validation(errs...)
	}
	c.pin = &pin
	return arguments, nil
}

// loadStoredScript reads the script part of a stored revision into c (approve, publish, run, rollback). A revoked
// version stops every one of them (section 6.7); an archived script does not, since archiving only stops new revisions.
func loadStoredScript(ctx context.Context, tx pgx.Tx, c *change, revision uuid.UUID) (revisionScript, error) {
	rs, err := loadRevisionScript(ctx, tx, revision)
	if err != nil || rs.kind != taskKindScript {
		return rs, err
	}
	pin, err := loadScriptPin(ctx, tx, c.scope, *rs.version, false)
	if err != nil {
		return rs, err
	}
	if pin.revoked {
		return rs, errScriptRevoked()
	}
	c.TaskKind, c.RunAs, c.ScriptVersionID, c.pin = rs.kind, rs.runAs, rs.version, &pin
	return rs, nil
}

// scriptAudit is the run_as and script_version_id of a revision write or transition (section 4.3).
func scriptAudit(c change) map[string]any {
	if c.taskKind() != taskKindScript || c.ScriptVersionID == nil {
		return nil
	}
	out := map[string]any{"run_as": c.RunAs, "script_version_id": c.ScriptVersionID.String()}
	if c.pin != nil {
		out["script_digest"] = hexDigest(c.pin.digest)
	}
	return out
}

func rollbackRevision(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	if _, err := lockJob(ctx, tx, &c); err != nil {
		return changed{}, err
	}
	var published bool
	var targetMode governance.TargetMode
	err := tx.QueryRow(ctx, `SELECT coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.mode,r.target_mode,r.target_ids,
 coalesce(r.schedule,''),coalesce(r.timezone,''),p.revision_id IS NOT NULL,r.offline_ttl_seconds,r.max_run_seconds,r.concurrency_policy,r.max_parallel,r.memory_max
 FROM cronhub.job_revisions r LEFT JOIN cronhub.job_publications p ON p.job_id=r.job_id AND p.revision_id=r.id
 WHERE r.job_id=$1 AND r.id=$2`, c.id, c.revision).
		Scan(&c.CatalogID, &c.CatalogVersion, &c.Mode, &targetMode, &c.TargetIDs, &c.Schedule, &c.Timezone, &published, &c.OfflineTTLSeconds, &c.MaxRunSeconds, &c.ConcurrencyPolicy, &c.MaxParallel, &c.memory)
	if err != nil {
		return changed{}, err
	}
	if !published {
		return changed{}, governance.ErrConflict
	}
	err = tx.QueryRow(ctx, `SELECT policy_id,policy_version FROM cronhub.scope_settings WHERE scope_id=$1 FOR SHARE`, c.scope).
		Scan(&c.PolicyID, &c.PolicyVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return changed{}, governance.ErrConflict
	}
	if err != nil {
		return changed{}, err
	}
	// A rollback re-pins the source revision's script version, digest, account and arguments (section 6.4) and goes
	// through approval again. A revoked version or an archived script cannot come back.
	rs, err := loadStoredScript(ctx, tx, &c, c.revision)
	if err != nil {
		return changed{}, err
	}
	if c.pin != nil && c.pin.archived {
		return changed{}, apierr.New(codeScriptArchived).WithDetail("An archived script cannot be used by a new revision")
	}
	if err = checkTargets(ctx, tx, &c); err != nil {
		return changed{}, stored(err)
	}
	return insertSubmittedRevision(ctx, tx, c, targetMode, &c.revision, rs.arguments)
}

func insertSubmittedRevision(ctx context.Context, tx pgx.Tx, c change, targetMode governance.TargetMode, source *uuid.UUID, arguments map[string]any) (changed, error) {
	rid := uuid.New()
	if c.MaxRunSeconds == nil || c.MaxParallel == nil || c.ConcurrencyPolicy == "" {
		return changed{}, errInput // checkTargets and resolvePolicy fill them in; never fall back to the column defaults silently
	}
	// A catalog revision keeps the column defaults (task_kind catalog, run_as catalog, arguments {}).
	kind, runAs, args := taskKindCatalog, runAsCatalog, "{}"
	var version *uuid.UUID
	var digest []byte
	if c.taskKind() == taskKindScript {
		if c.pin == nil {
			return changed{}, errInput
		}
		kind, runAs, args, version, digest = taskKindScript, c.RunAs, canonicalJSON(arguments), &c.pin.versionID, c.pin.digest
	}
	_, err := tx.Exec(ctx, `INSERT INTO cronhub.job_revisions(id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason,rollback_of_id,offline_ttl_seconds,max_run_seconds,concurrency_policy,max_parallel,
 task_kind,script_version_id,script_digest,run_as,arguments,memory_max)
 VALUES($1,$2,(SELECT coalesce(max(revision_number),0)+1 FROM cronhub.job_revisions WHERE job_id=$2),nullif($3,''),nullif($4,''),$5,$6,nullif($7,''),nullif($8,''),$9,$10,$11,$12,$13,$14,$15,$16,$17,
 $18,$19,$20,$21,$22,$23,$24::jsonb,$25)`,
		rid, c.id, c.CatalogID, c.CatalogVersion, c.PolicyID, c.PolicyVersion, c.Schedule, c.Timezone, c.Mode, targetMode, c.TargetIDs, c.actor, c.now, c.Reason, source, c.OfflineTTLSeconds, *c.MaxRunSeconds, c.ConcurrencyPolicy, *c.MaxParallel,
		kind, version, digest, runAs, args, c.memory)
	if err != nil {
		return changed{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,$4,$5)`, c.id, rid, c.actor, c.now, c.Reason)
	if err != nil {
		return changed{}, err
	}
	if c.op != "create_job" {
		if _, err = tx.Exec(ctx, "UPDATE cronhub.jobs SET version=version+1 WHERE id=$1", c.id); err != nil {
			return changed{}, err
		}
	}
	return changed{ID: c.id, Revision: &rid, Version: c.version + 1, audit: scriptAudit(c)}, nil
}
func transitionJob(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	active, err := lockJob(ctx, tx, &c)
	if err != nil {
		return changed{}, err
	}
	if c.op == "pause" {
		tag, err := tx.Exec(ctx, `UPDATE cronhub.jobs SET version=version+1,pause_requested_by=$2,pause_requested_at=$3,pause_reason=$4 WHERE id=$1 AND pause_requested_at IS NULL`, c.id, c.actor, c.now, c.Reason)
		if err == nil && tag.RowsAffected() != 1 {
			err = governance.ErrConflict
		}
		return changed{ID: c.id, Version: c.version + 1}, err
	}
	if c.op == "resume" {
		return resumeJob(ctx, tx, c)
	}
	if c.op == "run" {
		if active == nil {
			return changed{}, governance.ErrConflict
		}
		c.revision = *active
	}
	var author uuid.UUID
	var kind string
	var authored *bool
	err = tx.QueryRow(ctx, `SELECT created_by,coalesce(catalog_id,''),coalesce(catalog_version,''),policy_id,policy_version,target_ids,mode,offline_ttl_seconds,max_run_seconds,concurrency_policy,max_parallel,memory_max FROM cronhub.job_revisions WHERE id=$1 AND job_id=$2`, c.revision, c.id).Scan(&author, &c.CatalogID, &c.CatalogVersion, &c.PolicyID, &c.PolicyVersion, &c.TargetIDs, &c.Mode, &c.OfflineTTLSeconds, &c.MaxRunSeconds, &c.ConcurrencyPolicy, &c.MaxParallel, &c.memory)
	if err != nil {
		return changed{}, err
	}
	rs, err := loadStoredScript(ctx, tx, &c, c.revision)
	if err != nil {
		return changed{}, err
	}
	if c.op == "run" && rs.kind != taskKindScript && c.Arguments != nil {
		return changed{}, invalidField("/arguments", apierr.FieldInvalidFormat, "Only a script job takes arguments")
	}
	if err = checkTargets(ctx, tx, &c); err != nil {
		return changed{}, stored(err)
	}
	switch c.op {
	case "approve":
		// D4 (revised): anyone holding cronhub:approve may approve their own revision, unless the workspace setting
		// self_approval asks for a second person. The permission was checked inside this transaction by humanChange, so a
		// grant revoked mid-flow is 403 before anything is written. The label is computed here, after the revision row was
		// read, and the database CHECK keeps it true.
		if err = requireIndependentApprover(ctx, tx, c, rs, author, c.actor); err != nil {
			return changed{}, err
		}
		kind = approvalIndependent
		if author == c.actor {
			kind = approvalSelf
		}
		var own bool
		if own, err = introducesOwnScript(ctx, tx, c.id, c.revision, c.actor); err != nil {
			return changed{}, err
		}
		authored = &own
		_, err = tx.Exec(ctx, `INSERT INTO cronhub.job_approvals(job_id,revision_id,revision_author,decision,decided_by,decided_at,reason,approval_kind,script_author_approved) VALUES($1,$2,$3,'approve',$4,$5,$6,$7,$8)`, c.id, c.revision, author, c.actor, c.now, c.Reason, kind, own)
	case "publish":
		// The approval label rides on the publish audit entry, so the publish record alone shows when one person did everything.
		var own bool
		if kind, own, err = publishLabels(ctx, tx, c.id, c.revision); err != nil {
			return changed{}, err
		}
		authored = &own
		var newer bool
		err = tx.QueryRow(ctx, `SELECT coalesce((SELECT revision_number FROM cronhub.job_revisions WHERE id=$1),0)<(SELECT revision_number FROM cronhub.job_revisions WHERE id=$2)`, active, c.revision).Scan(&newer)
		if err != nil {
			return changed{}, err
		}
		if !newer {
			return changed{}, governance.ErrConflict
		}
		if err = requirePublishableApproval(ctx, tx, c, rs, author); err != nil {
			return changed{}, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO cronhub.job_publications(job_id,revision_id,published_by,published_at,reason) VALUES($1,$2,$3,$4,$5)`, c.id, c.revision, c.actor, c.now, c.Reason)
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE cronhub.jobs SET active_revision_id=$2,pause_requested_by=NULL,pause_requested_at=NULL,pause_reason=NULL WHERE id=$1`, c.id, c.revision)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO cronhub.schedule_cursors(job_id,checked_at) VALUES($1,$2) ON CONFLICT(job_id) DO UPDATE SET checked_at=greatest(cronhub.schedule_cursors.checked_at,excluded.checked_at)`, c.id, c.now)
		}
	case "run":
		// A Manual request follows the overlap policy of its revision per target (managed-scripts.md 3.2); see manualRun.
		return manualRun(ctx, tx, c, rs)
	}
	if err != nil {
		return changed{}, err
	}
	audit := scriptAudit(c)
	if rs.kind != taskKindScript {
		// The approve and publish audit of a catalog revision record which targets would run its entry as root, as
		// their last heartbeat said (section 4.3): an empty list is a recorded "none reported".
		var root []string
		if err = tx.QueryRow(ctx, `SELECT coalesce(array_agg(b.runner_id::text ORDER BY b.runner_id),'{}') FROM cronhub.job_revisions r
 JOIN cronhub.runner_bindings b ON b.runner_id=ANY(r.target_ids) WHERE r.id=$1 AND `+catalogRootSQL, c.revision).Scan(&root); err != nil {
			return changed{}, err
		}
		audit = map[string]any{"root_target_ids": root}
	}
	_, err = tx.Exec(ctx, "UPDATE cronhub.jobs SET version=version+1 WHERE id=$1", c.id)
	return changed{ID: c.id, Revision: &c.revision, Version: c.version + 1, ApprovalKind: kind, ScriptAuthorApproved: authored, audit: audit}, err
}

// manualRun records a Manual run of the published revision. For a script job the Manual values are validated against
// the published version's contract (section 6.3), stored on the execution with their digest and the effective
// arguments digest, and audited. The values are part of the request fingerprint (humanChange), so the same
// Idempotency-Key with other values is 422 idempotency_key_reused; a replay that reaches the ledger is compared too.
func manualRun(ctx context.Context, tx pgx.Tx, c change, rs revisionScript) (changed, error) {
	var manual map[string]any
	if rs.kind == taskKindScript {
		var errs []apierr.FieldError
		if manual, _, errs = manualArgumentErrors(*c.pin, rs.arguments, c.Arguments, rs.runAs); len(errs) > 0 {
			return changed{}, apierr.Validation(errs...)
		}
	}
	// The job row is locked, so the overlap count cannot interleave with a scheduler tick or another request for this
	// job. A replay (same idempotency key) created nothing and is not evaluated again.
	ref := ledger.Revision{ScopeID: c.scope, JobID: c.id, RevisionID: c.revision, Mode: c.Mode}
	id, created, err := ledger.Record(ctx, tx, ledger.Request{Revision: ref, ActorID: c.actor, Key: c.key, Ready: c.TargetIDs,
		NotAfter: queueNotAfter(c.ConcurrencyPolicy, c.now, *c.MaxRunSeconds)}, c.now)
	if err == nil && created {
		_, err = ingestOverlap(ctx, tx, ref, id, c.now)
	}
	if err != nil || rs.kind != taskKindScript {
		return changed{ID: id, Revision: &c.revision, Version: c.version}, err
	}
	digest, err := argumentsDigest(manual)
	if err != nil {
		return changed{}, err
	}
	if created {
		err = stampExecution(ctx, tx, id, manual, true)
	} else {
		var same bool
		if err = tx.QueryRow(ctx, `SELECT arguments_digest IS NOT DISTINCT FROM $2 FROM cronhub.job_executions WHERE id=$1`, id, digest).Scan(&same); err == nil && !same {
			err = errIdempotencyReused
		}
	}
	if err != nil {
		return changed{}, err
	}
	audit := scriptAudit(c)
	if manual == nil {
		manual = map[string]any{}
	}
	audit["arguments"] = manual
	audit["arguments_digest"] = hexDigest(digest)
	return changed{ID: id, Revision: &c.revision, Version: c.version, audit: audit}, nil
}

// publishLabels returns the stored approval_kind of a revision and script_author_approved recomputed for the approver
// against the revision that is active now (an approval made while another version was active may introduce a script
// only at publish, for example after a rollback). The approval-time label stays on the approval row.
func publishLabels(ctx context.Context, tx pgx.Tx, jobID, revision uuid.UUID) (kind string, authored bool, err error) {
	var approver uuid.UUID
	err = tx.QueryRow(ctx, `SELECT approval_kind,decided_by FROM cronhub.job_approvals WHERE job_id=$1 AND revision_id=$2 AND decision='approve'`, jobID, revision).Scan(&kind, &approver)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	authored, err = introducesOwnScript(ctx, tx, jobID, revision, approver)
	return kind, authored, err
}

const (
	approvalIndependent = "independent"
	approvalSelf        = "self"
)

// introducesOwnScript reports whether the approver authored a script version that the revision introduces, meaning a
// version different from the one in the job's active revision (docs/architecture/managed-scripts.md section 6.4). It is
// a label only. A catalog revision introduces no script.
func introducesOwnScript(ctx context.Context, tx pgx.Tx, jobID, revision, approver uuid.UUID) (bool, error) {
	var authored bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT v.created_by=$3 AND v.id IS DISTINCT FROM act.script_version_id
 FROM cronhub.job_revisions r JOIN cronhub.script_versions v ON v.id=r.script_version_id
 LEFT JOIN cronhub.jobs j ON j.id=r.job_id LEFT JOIN cronhub.job_revisions act ON act.id=j.active_revision_id
 WHERE r.job_id=$1 AND r.id=$2),false)`, jobID, revision, approver).Scan(&authored)
	return authored, err
}

// resumeJob lifts a pause (plugin-cronhub.md line 39: pause is a central request, confirmed per machine). The job row is
// already locked by lockJob, so a concurrent pause, resume or publish serializes behind it and sees the new version.
//
// Decisions, all aimed at the single-owner rule (one owner per schedule, no duplicate runs; line 41):
//   - Ticks that fell inside the pause are skipped, never replayed: the schedule cursor jumps to the resume instant (never
//     backwards: a Local release may have set a future cursor), so the scheduler starts from the next minute. A pause is a deliberate stop, not a misfire (misfire defaults to skip,
//     line 47), and no execution or "missed" record is created for it; the audit chain carries the pause and the resume.
//   - Attempts are left exactly as they are. Queued attempts the pause cancelled stay cancelled, a running attempt (a
//     pause never interrupts one) keeps its lease, and an unknown attempt stays unknown until an operator reconciles it
//     (lines 48 and 62), so the runner it holds still blocks new ticks as skipped_overlap.
//   - Ownership rows (schedule_assignments) and the active revision are not touched, and only a paused job can resume:
//     any other state is 409.
func resumeJob(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	tag, err := tx.Exec(ctx, `UPDATE cronhub.jobs SET version=version+1,pause_requested_by=NULL,pause_requested_at=NULL,pause_reason=NULL WHERE id=$1 AND pause_requested_at IS NOT NULL`, c.id)
	if err == nil && tag.RowsAffected() != 1 {
		err = governance.ErrConflict
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE cronhub.schedule_cursors SET checked_at=greatest(checked_at,$2) WHERE job_id=$1`, c.id, c.now)
	}
	return changed{ID: c.id, Version: c.version + 1}, err
}
func cancelAttempt(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	var addr ledger.Address
	var ver governance.Version
	var status ledger.Status
	var due *time.Time
	err := tx.QueryRow(ctx, `SELECT t.execution_id,t.revision_id,t.runner_id,t.id,t.env,a.version,a.status,e.scheduled_for_utc
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id JOIN cronhub.job_executions e ON e.id=t.execution_id
 WHERE a.id=$1 AND t.scope_id=$2 FOR UPDATE OF a`, c.id, c.scope).Scan(&addr.ExecutionID, &addr.RevisionID, &addr.RunnerID, &addr.TargetID, &addr.Environment, &ver, &status, &due)
	if err != nil {
		return changed{}, err
	}
	if ver != c.version {
		return changed{}, governance.ErrStaleVersion
	}
	addr.AttemptID = c.id
	addr.ScopeID = c.scope
	next := ledger.CancelRequested
	if status == ledger.Queued || status == ledger.Claimed {
		next = ledger.Cancelled
	}
	// A tick recorded up to dispatchSkewTolerance early is cancelled at its tick: an event may not precede its execution.
	at := c.now
	if due != nil && due.After(at) {
		at = *due
	}
	_, err = ledger.Ingest(ctx, tx, addr, ledger.Event{Status: next, At: at, SourceID: c.key}, at)
	return changed{ID: c.id, Version: ver + 1}, err
}

// reconcileOutcomes are the outcomes an operator may record for an attempt left unknown. Unknown is
// only an observation of missing evidence (docs/plans/plugin-cronhub.md §2.3, line 62), so the
// operator's decision is the evidence that makes the attempt terminal and frees the runner.
var reconcileOutcomes = []string{string(ledger.Succeeded), string(ledger.Failed), string(ledger.TimedOut), string(ledger.Cancelled)}

// reconcileAttempt records the authorized decision for an unknown attempt (docs/plans/cronhub-acceptance.md
// line 13: "ghi bằng chứng đối soát và quyết định của người có quyền trước khi cho phép thao tác mới").
// It runs through the same ledger transition as every other event, so history is kept, a never-started
// attempt can only be cancelled, and a later runner result is rejected by the terminal state (409).
func reconcileAttempt(ctx context.Context, tx pgx.Tx, c change) (changed, error) {
	if !slices.Contains(reconcileOutcomes, c.Outcome) {
		code := apierr.FieldNotInEnum
		if c.Outcome == "" {
			code = apierr.FieldRequired
		}
		return changed{}, invalidField("/outcome", code, "Outcome must be one of "+strings.Join(reconcileOutcomes, ", "))
	}
	var addr ledger.Address
	var ver governance.Version
	var status ledger.Status
	err := tx.QueryRow(ctx, `SELECT t.execution_id,t.revision_id,t.runner_id,t.id,t.env,a.version,a.status
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 WHERE a.id=$1 AND t.scope_id=$2 FOR UPDATE OF a`, c.id, c.scope).Scan(&addr.ExecutionID, &addr.RevisionID, &addr.RunnerID, &addr.TargetID, &addr.Environment, &ver, &status)
	if err != nil {
		return changed{}, err
	}
	if ver != c.version {
		return changed{}, governance.ErrStaleVersion
	}
	if status != ledger.Unknown {
		return changed{}, governance.ErrConflict
	}
	addr.AttemptID = c.id
	addr.ScopeID = c.scope
	if _, err = ledger.Ingest(ctx, tx, addr, ledger.Event{Status: ledger.Status(c.Outcome), At: c.now, SourceID: c.key}, c.now); err != nil {
		return changed{}, err
	}
	return changed{ID: c.id, Version: ver + 1, Outcome: c.Outcome}, nil
}
