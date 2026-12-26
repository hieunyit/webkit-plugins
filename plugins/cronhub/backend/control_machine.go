package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

// capabilityName is "name/version", what a runner advertises in its heartbeat.
var capabilityName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}/[0-9]{1,3}$`)

type taskRef struct {
	TaskID        string `json:"task_id"`
	TaskVersion   string `json:"task_version"`
	PolicyID      string `json:"policy_id"`
	PolicyVersion string `json:"policy_version"`
}

// heartbeatTask is one catalog entry of a heartbeat. Root says the runner runs this entry as uid 0 through its
// launcher (managed-scripts.md 4.3). It is advisory, like profile.root: the runner holds runner.json and a compromised
// runner can lie. A server before this field refuses the member (strict decoding), and the runner then repeats the
// heartbeat without it (api_linux.go, protoRootCatalog). Only true is stored, and only from a heartbeat that carries
// catalog_root/1 (the runner sends both together), so the catalog of a runner without root entries is exactly what it
// was before the field existed.
//
// Digest is the hex SHA-256 of the entry's executable (catalog_digest/1, managed-scripts.md 4.3), advisory in the same
// way. It is stored only from a heartbeat that carries catalog_digest/1, so an entry is either digested by a runner
// that says it digests every entry it can read, or not digested at all.
type heartbeatTask struct {
	taskRef
	Root   bool   `json:"root,omitempty"`
	Digest string `json:"sha256,omitempty"`
}

// executableDigest is the shape of heartbeatTask.Digest: lowercase hex of a SHA-256, so the code reference built from
// it can never contain a separator of the reference.
var executableDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

type machineMessage struct {
	Tasks    []heartbeatTask `json:"tasks,omitempty"`
	Sequence *int            `json:"seq,omitempty"`
	// RenewalNo is the lease-renewal fence: one more than the last renewal the server accepted for the attempt.
	RenewalNo *int          `json:"renewal_no,omitempty"`
	Protocol  int           `json:"protocol_version"`
	Runner    uuid.UUID     `json:"runner_id"`
	Scope     uuid.UUID     `json:"scope_id"`
	Env       string        `json:"environment"`
	Execution uuid.UUID     `json:"execution_id,omitempty"`
	Target    uuid.UUID     `json:"target_id,omitempty"`
	Attempt   uuid.UUID     `json:"attempt_id,omitempty"`
	Revision  uuid.UUID     `json:"revision_id,omitempty"`
	Event     uuid.UUID     `json:"event_id,omitempty"`
	Status    ledger.Status `json:"status,omitempty"`
	ExitCode  *int          `json:"exit_code,omitempty"`
	Log       string        `json:"log,omitempty"`
	Truncated bool          `json:"log_truncated,omitempty"`
	// Reason says why a result or Local report is what it is (managed-scripts.md 4.4, 4.5); see reasonErrors. It is
	// optional and omitted when empty, so a message without it keeps the fingerprint it had before the field existed.
	Reason string `json:"reason,omitempty"`
	// RunAs is what a started catalog tick of a Local report actually was, "root" or "catalog" (local_run_as/1,
	// managed-scripts.md 4.3). It is read only from a runner that advertises the capability, and is not part of the
	// report fingerprint (localReport).
	RunAs string `json:"run_as,omitempty"`
	// Local mode (docs/architecture/local-mode.md): sync carries holdings, report carries the tick and its instants,
	// heartbeat carries capabilities.
	Capabilities []string       `json:"capabilities,omitempty"`
	Holdings     []localHolding `json:"holdings,omitempty"`
	Job          uuid.UUID      `json:"job_id,omitempty"`
	ScheduledFor *time.Time     `json:"scheduled_for,omitempty"`
	StartedAt    *time.Time     `json:"started_at,omitempty"`
	FinishedAt   *time.Time     `json:"finished_at,omitempty"`
	// Profile is what the runner tells about itself in a heartbeat (slots, machine run cap), stored in
	// runner_bindings.profile. HeldAttempts is the claim request's list of attempts the runner already holds, and
	// Attempts the batched check's addressing (managed-scripts.md 3.4).
	Profile      *runnerProfile  `json:"profile,omitempty"`
	HeldAttempts []string        `json:"held_attempt_ids,omitempty"`
	Attempts     []attemptTarget `json:"attempts,omitempty"`
}

// runnerProfile is the heartbeat profile (managed-scripts.md 4.2). R1 sends slots and max_run_seconds; the
// managed-script and root fields (B6 accepts them, R3 and R4 send them) tell what the machine offers: the account
// names a revision may run_as, whether root is opted in, the interpreters, and the state of the launcher. All of it
// is advisory: the runner re-checks its own configuration at every start.
type runnerProfile struct {
	Slots          *int     `json:"slots,omitempty"`
	MaxRunSeconds  *int     `json:"max_run_seconds,omitempty"`
	Accounts       []string `json:"accounts,omitempty"`
	Root           *bool    `json:"root,omitempty"`
	Interpreters   []string `json:"interpreters,omitempty"`
	ManagedScripts *bool    `json:"managed_scripts,omitempty"`
	Launcher       *bool    `json:"launcher,omitempty"`
	// RootWithheld says why a machine that opted in to root and whose launcher works offers none (managed-scripts.md
	// 4.3): memory_cap_unknown, deny_root or root_dir_refused. Stored only from a heartbeat that carries
	// root_withheld/1 (heartbeatProfile), so its absence in a stored profile means "not told" unless the capability is there.
	RootWithheld string `json:"root_withheld,omitempty"`
	// RootWithheldTasks are the root catalog entries the machine does not advertise because root is withheld: they
	// have left the heartbeat's catalog, so this is how the incident sees a root catalog job that targets the runner.
	// Stored with root_withheld, validated like tasks.
	RootWithheldTasks []taskRef `json:"root_withheld_tasks,omitempty"`
}

// rootWithheldReasons are the values of profile.root_withheld.
var rootWithheldReasons = []string{"memory_cap_unknown", "deny_root", "root_dir_refused"}

// maxProfileAccounts bounds profile.accounts.
const maxProfileAccounts = 32

// attemptTarget addresses one attempt in a batched check (the same ids as the path and body of a single check).
type attemptTarget struct {
	Attempt   uuid.UUID `json:"attempt_id"`
	Execution uuid.UUID `json:"execution_id"`
	Target    uuid.UUID `json:"target_id"`
	Revision  uuid.UUID `json:"revision_id"`
}

const (
	// slotsCapability is advertised by a runner that can hold several Central attempts and sends held_attempt_ids
	// and the batched check (managed-scripts.md 3.4). Without it the server assumes one slot.
	slotsCapability = "slots/1"
	// maxRunnerSlots bounds profile.slots, held_attempt_ids and one batched check.
	maxRunnerSlots = 16
	// maxMachineRunSeconds is the platform cap (ledger.MaxAttemptCeiling) a machine may advertise.
	maxMachineRunSeconds = 21600
)

func (m machineMessage) address() ledger.Address {
	return ledger.Address{ScopeID: m.Scope, ExecutionID: m.Execution, RevisionID: m.Revision, RunnerID: m.Runner, TargetID: m.Target, AttemptID: m.Attempt, Environment: m.Env}
}
func (p *Plugin) machineRoutes(router module.Router) {
	for _, op := range []string{"heartbeat", "claim", "start", "check", "renew", "result", "log"} {
		path := "/cronhub/runners/{runner_id}/"
		if op != "heartbeat" && op != "claim" {
			path += "attempts/{attempt_id}/"
		}
		router.POST(path+op, p.machine(op), module.MachineOnly("cronhub:runner"), module.Summary("Runner "+op))
	}
	// One request for every attempt a runner holds (managed-scripts.md 3.4). The literal segment does not clash with
	// the {attempt_id} routes: those have one more segment.
	router.POST("/cronhub/runners/{runner_id}/attempts/check", p.machine("attempts_check"), module.MachineOnly("cronhub:runner"), module.Summary("Runner batched check"))
	for _, op := range []string{"sync", "report"} {
		router.POST("/cronhub/runners/{runner_id}/local/"+op, p.machine("local_"+op), module.MachineOnly("cronhub:runner"), module.Summary("Runner local "+op))
	}
	// The code of a script version the runner is meant to run (managed-scripts.md 6.5), docs in scripts_fetch.go.
	router.POST("/cronhub/runners/{runner_id}/scripts/{script_version_id}", p.machine("script_fetch"), module.MachineOnly("cronhub:runner"), module.Summary("Runner script fetch"))
}

// machineErrors checks the envelope of a runner message against the route (protocol 1, ids, addressing).
func machineErrors(m machineMessage, op string, r *http.Request) []apierr.FieldError {
	var errs []apierr.FieldError
	if m.Protocol != 1 {
		errs = append(errs, apierr.Field("/protocol_version", apierr.FieldNotInEnum, "Only protocol version 1 is supported"))
	}
	if m.Scope == uuid.Nil {
		errs = append(errs, apierr.Field("/scope_id", apierr.FieldRequired, "scope_id is required"))
	}
	if m.Runner == uuid.Nil || m.Runner.String() != r.PathValue("runner_id") {
		errs = append(errs, apierr.Field("/runner_id", apierr.FieldInvalidFormat, "runner_id must match the path"))
	}
	if m.Env == "" {
		errs = append(errs, apierr.Field("/environment", apierr.FieldRequired, "environment is required"))
	}
	if op == "script_fetch" {
		// The version is addressed by the path only; the body is the bare envelope.
		if id, err := uuid.Parse(r.PathValue("script_version_id")); err != nil || id == uuid.Nil || id.String() != r.PathValue("script_version_id") {
			errs = append(errs, apierr.Field("/script_version_id", apierr.FieldInvalidFormat, "script_version_id must be a canonical lowercase UUID"))
		}
		// Strict envelope: any other member of the machine message (attempt addressing, tasks, capabilities, profile,
		// log, ...) is refused, so a fetch can never be mistaken for, or smuggle, another message.
		var members map[string]json.RawMessage
		data, _ := json.Marshal(m)
		_ = json.Unmarshal(data, &members)
		for _, k := range sortedKeys(members) {
			switch k {
			case "protocol_version", "runner_id", "scope_id", "environment":
			default:
				if string(members[k]) == `"`+uuid.Nil.String()+`"` {
					continue // uuid.UUID is an array: omitempty keeps an absent id as the nil UUID
				}
				errs = append(errs, apierr.Field("/"+k, apierr.FieldUnknownField, "A fetch carries only protocol_version, runner_id, scope_id and environment"))
			}
		}
		return errs
	}
	errs = append(errs, reasonErrors(m, op)...)
	errs = append(errs, runAsErrors(m, op)...)
	if op == "heartbeat" || op == "claim" || op == "attempts_check" || op == "local_sync" || op == "local_report" {
		return errs
	}
	if m.Attempt == uuid.Nil || m.Attempt.String() != r.PathValue("attempt_id") {
		errs = append(errs, apierr.Field("/attempt_id", apierr.FieldInvalidFormat, "attempt_id must match the path"))
	}
	for _, f := range []struct {
		pointer string
		id      uuid.UUID
	}{{"/execution_id", m.Execution}, {"/target_id", m.Target}, {"/revision_id", m.Revision}} {
		if f.id == uuid.Nil {
			errs = append(errs, apierr.Field(f.pointer, apierr.FieldRequired, "This field is required"))
		}
	}
	return errs
}

// Reasons of a result or Local report (managed-scripts.md 4.4 and 4.5).
const (
	reasonKillSwitch          = "kill_switch"
	reasonDraining            = "draining"
	reasonLauncherUnavailable = "launcher_unavailable"
	reasonConfigRefused       = "config_refused"
)

// reasonErrors validates the optional reason: only the ops result and local_report carry one, the value is one of the
// four, and the combination with the status is one the runner can send: kill_switch with failed or policy_denied,
// launcher_unavailable and config_refused with policy_denied, draining only on a Local report with skipped_overlap or missed. An empty
// reason is always fine.
func reasonErrors(m machineMessage, op string) []apierr.FieldError {
	if m.Reason == "" {
		return nil
	}
	if op != "result" && op != "local_report" {
		return []apierr.FieldError{apierr.Field("/reason", apierr.FieldUnknownField, "reason is only allowed on a result or a Local report")}
	}
	ok := false
	switch m.Reason {
	case reasonKillSwitch:
		ok = m.Status == ledger.Failed || m.Status == ledger.PolicyDenied
	case reasonLauncherUnavailable, reasonConfigRefused:
		ok = m.Status == ledger.PolicyDenied
	case reasonDraining:
		ok = op == "local_report" && (m.Status == ledger.SkippedOverlap || m.Status == ledger.Missed)
	default:
		return []apierr.FieldError{apierr.Field("/reason", apierr.FieldNotInEnum, "reason must be one of kill_switch, draining, launcher_unavailable, config_refused")}
	}
	if !ok {
		return []apierr.FieldError{apierr.Field("/reason", apierr.FieldInvalidFormat, "This reason does not go with this status or route")}
	}
	return nil
}

// runAsErrors validates the optional run_as of a Local report (local_run_as/1): only the route local_report takes it,
// the value is root or catalog, and only a tick that started has something to say about how it ran.
func runAsErrors(m machineMessage, op string) []apierr.FieldError {
	if m.RunAs == "" {
		return nil
	}
	switch {
	case op != "local_report":
		return []apierr.FieldError{apierr.Field("/run_as", apierr.FieldUnknownField, "run_as is only allowed on a Local report")}
	case m.RunAs != runAsRoot && m.RunAs != runAsCatalog:
		return []apierr.FieldError{apierr.Field("/run_as", apierr.FieldNotInEnum, "run_as must be root or catalog")}
	case !contains(localStarted, m.Status):
		return []apierr.FieldError{apierr.Field("/run_as", apierr.FieldInvalidFormat, "run_as goes only with an outcome that started")}
	}
	return nil
}

func (p *Plugin) machine(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var m machineMessage
		if err := decodeBody(w, r, &m, 400000); err != nil {
			controlError(w, r, err)
			return
		}
		if errs := machineErrors(m, op, r); len(errs) > 0 {
			controlError(w, r, apierr.Validation(errs...))
			return
		}
		if p.deps.Tx == nil || p.deps.Machines == nil || p.deps.Audit == nil {
			controlError(w, r, errUnavailable)
			return
		}
		ctx := r.Context()
		// Only a service account reaches a MachineOnly route: the host promoted the verified credential to its account
		// (one active credential per account). The binding lookup is keyed by it, so before the gate a credential never
		// locks, reads or writes another runner's rows, and another runner's ids answer exactly like unknown ones (the
		// 404 of the lookup, no oracle).
		actor, ok := module.ActorFrom(ctx)
		if !ok || actor.SubjectType != "service_account" || actor.ID == uuid.Nil {
			controlError(w, r, module.ErrPermissionDenied)
			return
		}
		var reply any
		// renewed is the credential generation a first transaction learned from the gate when it differed from the
		// binding (a credential renewal): the request then runs once more and moves the attempts first.
		var renewed int64
		var err error
		for try := 0; try < 2; try++ {
			reply = nil
			m := m // claimAttempt fills the attempt ids of its copy
			err = p.hostTx(ctx, func(tx pgx.Tx) error {
				var scope, sa uuid.UUID
				var env string
				var generation int64
				err := tx.QueryRow(ctx, `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id
 WHERE r.id=$1 AND r.scope_id=$2 AND r.env=$3 AND b.service_account_id=$4 AND b.revoked_at IS NULL AND b.disabled_at IS NULL FOR UPDATE OF b`, m.Runner, m.Scope, m.Env, actor.ID).Scan(&scope, &env, &sa, &generation)
				if err != nil {
					return err
				}
				intent := module.MachineIntent{Permission: "cronhub:runner", RunnerID: m.Runner, Scope: module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: scope}, Env: env, Protocol: "1"}
				if renewed != 0 && renewed != generation {
					if renewed < generation {
						return module.ErrPermissionDenied
					}
					// Credential renewal (the gate refuses an older generation, so renewed > generation here). The
					// authority of an attempt follows the lineage of the credential (managed-scripts.md 2.3): the
					// runner's attempts in flight under the generation the binding knew move to the renewed one in the
					// same transaction, so a renewal in the middle of a long run keeps the run. Re-enroll, revoke and
					// disable go through changeRunner instead, which never takes this path, so their stale attempts
					// stay stale and are revoked. These writes are behind the gate at the end of this transaction.
					if _, err = tx.Exec(ctx, `UPDATE cronhub.online_claims c SET generation=$3
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 WHERE c.attempt_id=a.id AND t.runner_id=$1 AND c.generation=$2 AND a.lease_until IS NOT NULL
 AND a.status IN ('claimed','running','cancel_requested')`, m.Runner, generation, renewed); err != nil {
						return err
					}
					if _, err = tx.Exec(ctx, `UPDATE cronhub.runner_bindings SET generation=$2 WHERE runner_id=$1`, m.Runner, renewed); err != nil {
						return err
					}
					generation = renewed
				}
				var evidence bool
				var notes []auditNote
				switch op {
				case "heartbeat":
					if len(m.Tasks) > 128 {
						return invalidField("/tasks", apierr.FieldTooLong, "At most 128 tasks")
					}
					// The same reference twice is refused whatever its root flags say, so an entry is root or not, never both.
					seen := make(map[taskRef]bool, len(m.Tasks))
					for i, entry := range m.Tasks {
						task := entry.taskRef
						if seen[task] {
							return invalidField("/tasks/"+strconv.Itoa(i), apierr.FieldDuplicate, "Duplicate task")
						}
						if !ident.MatchString(task.TaskID) || !ident.MatchString(task.TaskVersion) || !ident.MatchString(task.PolicyID) || !ident.MatchString(task.PolicyVersion) {
							return invalidField("/tasks/"+strconv.Itoa(i), apierr.FieldInvalidFormat, "Invalid task or policy reference")
						}
						if entry.Digest != "" && !executableDigest.MatchString(entry.Digest) {
							return invalidField("/tasks/"+strconv.Itoa(i)+"/sha256", apierr.FieldInvalidFormat, "sha256 is 64 lowercase hexadecimal characters")
						}
						seen[task] = true
					}
					// A digest counts only from a runner that says it digests every entry it can read
					// (catalog_digest/1), like the root marks: a stepped-down heartbeat never leaves a stale digest.
					if !slices.Contains(m.Capabilities, catalogDigestCapability) {
						for i := range m.Tasks {
							m.Tasks[i].Digest = ""
						}
					}
					// A root mark counts only from a runner that says it marks every root entry (catalog_root/1): a
					// target is then either reported (marks trusted as the runner's claim) or unreported, never both.
					if !slices.Contains(m.Capabilities, catalogRootCapability) {
						for i := range m.Tasks {
							m.Tasks[i].Root = false
						}
					}
					catalog, e := json.Marshal(m.Tasks)
					if e != nil {
						return e
					}
					if m.Tasks == nil {
						catalog = []byte("[]")
					}
					if len(m.Capabilities) > 16 {
						return invalidField("/capabilities", apierr.FieldTooLong, "At most 16 capabilities")
					}
					for i, c := range m.Capabilities {
						if !capabilityName.MatchString(c) {
							return invalidField("/capabilities/"+strconv.Itoa(i), apierr.FieldInvalidFormat, "Invalid capability")
						}
					}
					caps := m.Capabilities
					if caps == nil {
						caps = []string{}
					}
					profile, e := heartbeatProfile(m.Profile, m.Capabilities)
					if e != nil {
						return e
					}
					// One statement for the three binding columns, and only when one of them differs (the common heartbeat
					// changes none: the statement then matches no row). A heartbeat without a profile (an older runner)
					// clears it, so a downgrade never leaves a stale slot count.
					if _, e = tx.Exec(ctx, `UPDATE cronhub.runner_bindings SET catalog=$2, capabilities=$3, profile=$4
 WHERE runner_id=$1 AND (catalog IS DISTINCT FROM $2 OR capabilities IS DISTINCT FROM $3 OR profile IS DISTINCT FROM $4)`, m.Runner, catalog, caps, profile); e != nil {
						return e
					}
					_, err = tx.Exec(ctx, `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1`, m.Runner)
				case "local_sync", "local_report":
					var now time.Time
					if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
						return err
					}
					if op == "local_sync" {
						reply, notes, err = localSync(ctx, tx, m, scope, env, generation, now)
					} else {
						reply, notes, err = localReport(ctx, tx, m, scope, env, now)
					}
					if err == nil && op == "local_sync" {
						_, err = tx.Exec(ctx, `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1`, m.Runner)
					}
				case "claim":
					reply, evidence, err = claimAttempt(ctx, tx, &m, generation)
				case "attempts_check":
					reply, err = checkAttempts(ctx, tx, m, generation)
				case "script_fetch":
					reply, err = p.fetchScript(ctx, tx, m, scope, env, uuid.MustParse(r.PathValue("script_version_id")))
				default:
					reply, evidence, err = machineAttempt(ctx, tx, m, op, generation)
				}
				if err != nil {
					return err
				}
				if evidence {
					changes := map[string]any{"runner_id": m.Runner.String(), "generation": generation, "revision_id": m.Revision.String()}
					if op == "start" {
						extra, e := machineScriptAudit(ctx, tx, m.Revision, m.Runner, "")
						if e != nil {
							return e
						}
						maps.Copy(changes, extra)
					}
					err = p.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: "cronhub.machine_" + op, TargetType: "attempt", TargetID: m.Attempt, Scope: &intent.Scope, Changes: changes})
					if err != nil {
						return err
					}
				}
				for _, n := range notes {
					changes := map[string]any{"runner_id": m.Runner.String(), "generation": generation, "revision_id": n.rev.String(), "job_id": n.job.String()}
					if n.target != uuid.Nil {
						changes["attempt_id"] = n.target.String()
					}
					maps.Copy(changes, n.extra)
					if err = p.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: n.action, TargetType: "job", TargetID: n.job, Scope: &intent.Scope, Changes: changes}); err != nil {
						return err
					}
				}
				// The final and only authorization gate (module.Machines: after every domain and audit write, right
				// before commit). Its row locks hold until commit, so a revocation cannot slip between check and
				// commit, and a refusal rolls back every write above. The host authenticated this credential for this
				// request and the binding lookup is keyed by its account, so what ran before is the caller's own runner.
				ref, e := p.deps.Machines.RequireInTx(ctx, tx, intent)
				if e != nil {
					return e
				}
				if ref.Scope != intent.Scope || ref.RunnerID != m.Runner || ref.ServiceAccountID != sa || ref.Env != env || ref.Generation < generation {
					return module.ErrPermissionDenied
				}
				if ref.Generation != generation {
					return errCredentialRenewed{generation: ref.Generation}
				}
				return nil
			})
			var rn errCredentialRenewed
			if !errors.As(err, &rn) {
				break
			}
			if try == 0 {
				renewed = rn.generation
				continue
			}
			err = module.ErrPermissionDenied // the generation moved again during the second transaction
		}
		if err != nil {
			controlError(w, r, err)
			return
		}
		if reply == nil {
			w.WriteHeader(204)
			return
		}
		if op == "script_fetch" {
			w.Header().Set("Cache-Control", "no-store")
		}
		writeJSON(w, 200, reply)
	}
}

// errCredentialRenewed: the gate verified a newer credential generation than the binding knew (a renewal). The
// transaction rolls back and machine runs the request once more with that generation.
type errCredentialRenewed struct{ generation int64 }

func (errCredentialRenewed) Error() string { return "cronhub: machine credential renewed" }

// claimQuery is the claim statement. Planning cost: the 9-table join is expensive to plan. Webkit pools default to
// force_custom_plan (re-planned on every call, ~28 ms); plugin transactions run with plan_cache_mode=auto (plancache.go),
// where a generic plan is adopted after a few calls (~0.05 ms). It is split by a materialized candidate list so that
// plan, custom or generic, stays small. The fence keeps the planner from joining
// all nine tables in one search: cand is the keyed part (this runner's targets, only their queued/claimed attempts), the
// outer query reaches every other table by primary key (docs/load/claim-plan-2026-12-24.md).
//
// The outer query repeats the status and lease predicate on purpose. cand is read from the statement snapshot; when
// FOR UPDATE finds the row changed by a transaction that committed after that snapshot, PostgreSQL re-evaluates the
// outer plan with the locked tables at their latest version and the other tables as already read. Without the repeat
// the stale candidate would pass and the runner could be offered (or replayed) an attempt that is no longer
// queued or claimed for it. clock_timestamp() is evaluated in cand and again in the outer query; the outer one is
// never earlier, so it is the stricter of the two for the upper bounds (deadline, minute); for the lower bound (scheduled_for_utc<=clock_timestamp()) the cand copy is the stricter, and the outer one can only be later, so a tick that became due between the two reads is still offered.
//
// Not before the tick: dispatch records a tick up to dispatchSkewTolerance before its minute (control_scheduler.go), so a
// queued scheduled attempt is claimable only once scheduled_for_utc<=clock_timestamp(), in both the candidate and the
// recheck. Manual runs have no scheduled_for_utc and are unaffected; Local attempts never reach this query (r.mode<>'local').
//
// Overlap policy (managed-scripts.md 3.2 and 3.3), queued attempts only: the claim deadline is not_after when set, the
// tick's minute otherwise; an unknown attempt of the same (job, runner) blocks the claim (every policy); and the attempt
// is claimed only when fewer than max_parallel other unfinished attempts of that (job, runner) are leased or older
// than it, which is "no earlier unfinished attempt" under skip and queue (max_parallel is 1). These read other rows,
// serialized with every other claim of the runner by the binding row lock, so they sit in the outer query with the
// recheck of the locked row. They read unf, the runner's unfinished attempts, computed once: asking per candidate for the
// (job, runner) pair walks the pair's whole history (docs/load/claim-plan-2026-12-24.md, B3 section). A variable so a test can add a synchronization hook to cand.
//
// mine is the runner's open attempts (migrations 00032-00034: attempts.runner_id and the partial index attempts_open_by_runner),
// read once and used for the candidate list, the unfinished list and the lease count, so none of them walks the status index
// of the whole table or the runner's target history. The second branch (runner_id IS NULL) keeps an open attempt written by a
// replica on the previous build visible; the target's runner is still checked against $1 everywhere (t.runner_id, ot.runner_id),
// so a NULL row of another runner is never offered. A later release drops that branch and makes the column NOT NULL.
var claimQuery = `WITH mine AS MATERIALIZED (
 SELECT id,target_id,status,lease_until,not_after FROM cronhub.execution_attempts WHERE runner_id=$1 AND finished_at IS NULL
 UNION ALL
 SELECT id,target_id,status,lease_until,not_after FROM cronhub.execution_attempts WHERE runner_id IS NULL AND finished_at IS NULL),
cand AS MATERIALIZED (
 SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc
 FROM mine a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id
 WHERE t.runner_id=$1 AND t.scope_id=$2 AND t.env=$3 AND a.status IN ('queued','claimed')
 AND ((a.status='queued' AND (e.scheduled_for_utc IS NULL OR e.scheduled_for_utc<=clock_timestamp())
      AND CASE WHEN a.not_after IS NOT NULL THEN a.not_after>clock_timestamp()
                                  ELSE (e.scheduled_for_utc IS NULL OR e.scheduled_for_utc>=date_trunc('minute',clock_timestamp())) END)
      OR (a.status='claimed' AND a.lease_until>clock_timestamp()))),
unf AS MATERIALIZED (
 SELECT oa.id,oa.status,oa.lease_until,ot.job_id,oe.created_at
 FROM mine oa JOIN cronhub.execution_targets ot ON ot.id=oa.target_id
 JOIN cronhub.job_executions oe ON oe.id=ot.execution_id
 WHERE ot.runner_id=$1)
SELECT c.execution_id,c.target_id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::text],a.lease_until,r.task_kind,
 c.job_id,c.scheduled_for_utc,b.capabilities && ARRAY[$9::text,$10::text]
 FROM cand c JOIN cronhub.execution_attempts a ON a.id=c.attempt_id
 JOIN cronhub.job_revisions r ON r.id=c.revision_id
 JOIN cronhub.jobs j ON j.id=c.job_id
 JOIN cronhub.runner_bindings b ON b.runner_id=$1
 JOIN cronhub.scope_settings s ON s.scope_id=c.scope_id AND ` + settingsMatchSQL + `
 LEFT JOIN cronhub.online_claims oc ON oc.attempt_id=a.id
 WHERE ((a.status='queued' AND (c.scheduled_for_utc IS NULL OR c.scheduled_for_utc<=clock_timestamp())
      AND CASE WHEN a.not_after IS NOT NULL THEN a.not_after>clock_timestamp()
                                  ELSE (c.scheduled_for_utc IS NULL OR c.scheduled_for_utc>=date_trunc('minute',clock_timestamp())) END)
      OR (a.status='claimed' AND oc.generation=$4 AND a.lease_until>clock_timestamp()))
 AND j.active_revision_id=r.id AND j.pause_requested_at IS NULL AND j.archived_at IS NULL AND r.mode<>'local'
 AND ` + taskOfferedSQL + `
 AND (r.max_run_seconds=$5 OR b.capabilities @> ARRAY[$6::text]) AND r.max_run_seconds<=s.max_run_cap_seconds
 AND (a.status<>'claimed' OR a.id::text<>ALL($7::text[]))
 AND (a.status<>'queued' OR (
      NOT EXISTS (SELECT FROM unf WHERE unf.job_id=c.job_id AND unf.id<>a.id
                  AND (unf.status='unknown' OR (unf.status<>'claimed' AND unf.lease_until IS NOT NULL AND unf.lease_until<=clock_timestamp())))
      AND (SELECT count(*) FROM unf WHERE unf.job_id=c.job_id AND unf.id<>a.id
                  AND (unf.lease_until IS NOT NULL OR (unf.created_at,unf.id)<(c.created_at,a.id)))<r.max_parallel))
 AND (SELECT count(*) FROM mine other JOIN cronhub.execution_targets ot ON ot.id=other.target_id
                JOIN cronhub.job_revisions orev ON orev.id=ot.revision_id
                WHERE ot.runner_id=$1 AND other.lease_until IS NOT NULL AND other.id<>a.id AND orev.mode<>'local')<$8::int
 ORDER BY c.created_at,a.id LIMIT 1 FOR UPDATE OF a,j SKIP LOCKED FOR SHARE OF s SKIP LOCKED`

// heartbeatProfile validates the heartbeat profile and returns the JSON stored in runner_bindings.profile ({} when
// the runner sent none). root_withheld is validated whatever the capabilities, and stored only when caps holds
// root_withheld/1: like the root marks and digests of the catalog, a reason counts only from a runner that says it
// reports it, so a stepped-down heartbeat never leaves a stale one.
func heartbeatProfile(p *runnerProfile, caps []string) ([]byte, error) {
	if p == nil {
		return []byte("{}"), nil
	}
	var errs []apierr.FieldError
	out := map[string]any{}
	if p.Slots != nil {
		if *p.Slots < 1 || *p.Slots > maxRunnerSlots {
			errs = append(errs, apierr.Field("/profile/slots", apierr.FieldOutOfRange, "slots must be between 1 and "+strconv.Itoa(maxRunnerSlots)))
		}
		out["slots"] = *p.Slots
	}
	if p.MaxRunSeconds != nil {
		if *p.MaxRunSeconds < 60 || *p.MaxRunSeconds > maxMachineRunSeconds {
			errs = append(errs, apierr.Field("/profile/max_run_seconds", apierr.FieldOutOfRange, "max_run_seconds must be between 60 and "+strconv.Itoa(maxMachineRunSeconds)))
		}
		out["max_run_seconds"] = *p.MaxRunSeconds
	}
	if p.Accounts != nil {
		if len(p.Accounts) > maxProfileAccounts {
			errs = append(errs, apierr.Field("/profile/accounts", apierr.FieldTooLong, "At most 32 accounts"))
		}
		seen := map[string]bool{}
		for i, a := range p.Accounts {
			// root is offered by profile.root, never by the list; catalog is the reserved run_as of catalog revisions.
			if !runAsName.MatchString(a) || a == runAsCatalog || a == runAsRoot || seen[a] {
				errs = append(errs, apierr.Field("/profile/accounts/"+strconv.Itoa(i), apierr.FieldInvalidFormat, "Each account is a distinct non-root account name"))
			}
			seen[a] = true
		}
		out["accounts"] = p.Accounts
	}
	if p.Interpreters != nil {
		seen := map[string]bool{}
		for i, name := range p.Interpreters {
			if !slices.Contains(scriptInterpreters(), name) || seen[name] {
				errs = append(errs, apierr.Field("/profile/interpreters/"+strconv.Itoa(i), apierr.FieldNotInEnum, "Each interpreter is a distinct one of bash, sh, python3"))
			}
			seen[name] = true
		}
		out["interpreters"] = p.Interpreters
	}
	if p.RootWithheld != "" {
		if !slices.Contains(rootWithheldReasons, p.RootWithheld) {
			errs = append(errs, apierr.Field("/profile/root_withheld", apierr.FieldNotInEnum, "root_withheld must be one of memory_cap_unknown, deny_root, root_dir_refused"))
		} else if slices.Contains(caps, rootWithheldCapability) {
			out["root_withheld"] = p.RootWithheld
			if len(p.RootWithheldTasks) > 0 {
				out["root_withheld_tasks"] = p.RootWithheldTasks
			}
		}
	}
	if len(p.RootWithheldTasks) > 128 {
		errs = append(errs, apierr.Field("/profile/root_withheld_tasks", apierr.FieldTooLong, "At most 128 tasks"))
	}
	if p.RootWithheldTasks != nil && p.RootWithheld == "" {
		errs = append(errs, apierr.Field("/profile/root_withheld_tasks", apierr.FieldInvalidFormat, "root_withheld_tasks needs root_withheld"))
	}
	seenTask := map[taskRef]bool{}
	for i, t := range p.RootWithheldTasks {
		if !ident.MatchString(t.TaskID) || !ident.MatchString(t.TaskVersion) || !ident.MatchString(t.PolicyID) || !ident.MatchString(t.PolicyVersion) {
			errs = append(errs, apierr.Field("/profile/root_withheld_tasks/"+strconv.Itoa(i), apierr.FieldInvalidFormat, "Invalid task or policy reference"))
		} else if seenTask[t] {
			errs = append(errs, apierr.Field("/profile/root_withheld_tasks/"+strconv.Itoa(i), apierr.FieldDuplicate, "Duplicate task"))
		}
		seenTask[t] = true
	}
	for name, v := range map[string]*bool{"root": p.Root, "managed_scripts": p.ManagedScripts, "launcher": p.Launcher} {
		if v != nil {
			out[name] = *v
		}
	}
	if len(errs) > 0 {
		return nil, apierr.Validation(errs...)
	}
	return json.Marshal(out)
}

// runnerSlots is how many Central attempts the runner may hold a lease for at once: the heartbeat profile's slots
// when it advertises slots/1, otherwise exactly 1 (an older runner keeps today's one-attempt rule).
func runnerSlots(ctx context.Context, tx pgx.Tx, runner uuid.UUID) (int, error) {
	var slots int
	err := tx.QueryRow(ctx, `SELECT CASE WHEN capabilities @> ARRAY[$2::text] AND jsonb_typeof(profile->'slots')='number'
 THEN least(greatest(floor((profile->>'slots')::numeric),1),$3::numeric)::int ELSE 1 END
 FROM cronhub.runner_bindings WHERE runner_id=$1`, runner, slotsCapability, maxRunnerSlots).Scan(&slots)
	return slots, err
}

// heldAttemptIDs validates held_attempt_ids of a claim: at most min(slots, 16) distinct UUIDs.
func heldAttemptIDs(ids []string, slots int) ([]string, error) {
	if len(ids) > min(slots, maxRunnerSlots) {
		return nil, invalidField("/held_attempt_ids", apierr.FieldTooLong, "At most one entry per slot")
	}
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for i, id := range ids {
		parsed, err := uuid.Parse(id)
		if err != nil || parsed == uuid.Nil || seen[parsed.String()] {
			return nil, invalidField("/held_attempt_ids/"+strconv.Itoa(i), apierr.FieldInvalidFormat, "Each entry must be a distinct attempt UUID")
		}
		seen[parsed.String()] = true
		out = append(out, parsed.String())
	}
	return out, nil
}

func claimAttempt(ctx context.Context, tx pgx.Tx, m *machineMessage, generation int64) (any, bool, error) {
	var task, taskVersion, policy, pv, kind string
	var maxRun int
	var longRun, managed bool
	var job uuid.UUID
	var scheduledFor *time.Time
	var previousLease *time.Time
	slots, err := runnerSlots(ctx, tx, m.Runner)
	if err != nil {
		return nil, false, err
	}
	held, err := heldAttemptIDs(m.HeldAttempts, slots)
	if err != nil {
		return nil, false, err
	}
	// Replay a lost claim response for the same credential generation until start is accepted, but only for a claimed
	// attempt the runner does not list in held_attempt_ids (the ones it holds are not lost), and claim at most one
	// attempt per request. The runner holds at most `slots` attempts with a lease (an unknown attempt keeps its
	// slot until it is reconciled): more are refused here, whatever the runner thinks it may take. Local attempts
	// hold no slot (managed-scripts.md 3.4): a Local report that is unknown keeps a lease but is not a Central run.
	// The statement is claimQuery (planning cost and the outer re-check are explained there).
	err = tx.QueryRow(ctx, claimQuery, m.Runner, m.Scope, m.Env, generation, longRunThresholdSeconds, longRunCapability, held, slots, managedScriptCapability, taskLauncherCapability).
		Scan(&m.Execution, &m.Target, &m.Attempt, &m.Revision, &task, &taskVersion, &policy, &pv, &maxRun, &longRun, &previousLease, &kind, &job, &scheduledFor, &managed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var now time.Time
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return nil, false, err
	}
	until := now.Add(2 * time.Minute)
	if previousLease != nil {
		until = *previousLease
		if !now.Before(until) {
			return nil, false, nil
		}
	} else {
		if _, err = ledger.Ingest(ctx, tx, m.address(), ledger.Event{SourceID: uuid.New(), Status: ledger.Claimed, At: now, LeaseUntil: until}, now); err != nil {
			return nil, false, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO cronhub.online_claims(attempt_id,generation) VALUES($1,$2)`, m.Attempt, generation); err != nil {
			return nil, false, err
		}
	}
	reply := map[string]any{"protocol_version": 1, "runner_id": m.Runner, "scope_id": m.Scope, "environment": m.Env, "execution_id": m.Execution, "target_id": m.Target, "attempt_id": m.Attempt, "revision_id": m.Revision, "task_id": task, "task_version": taskVersion, "policy_id": policy, "policy_version": pv, "expires_at": until}
	if managed {
		// The launcher checks allow_root.job_ids against the job (managed-scripts.md 4.1): a managed_script/1 or
		// task_launcher/1 runner (root catalog tasks need it without managed scripts) gets job_id (and scheduled_for for a scheduled tick) on every claim, catalog or script. Any other runner keeps exactly the older shape (it decodes
		// strictly).
		reply["job_id"] = job
		if scheduledFor != nil {
			// The tick of a scheduled run (a Manual run has none); the runner exports it to the script.
			reply["scheduled_for"] = scheduledFor.UTC()
		}
	}
	if kind == taskKindScript {
		// Only a managed_script/1 runner is offered a script revision (taskOfferedSQL), so only it sees these fields;
		// a catalog claim keeps exactly the older shape. The script has no catalog entry.
		d, err := loadScriptDelivery(ctx, tx, m.Revision, m.Execution)
		if err != nil {
			return nil, false, err
		}
		delete(reply, "task_id")
		delete(reply, "task_version")
		maps.Copy(reply, d.fields())
	}
	if longRun {
		if err = addCeiling(ctx, tx, reply, m.Attempt, now); err != nil {
			return nil, false, err
		}
		reply["max_run_seconds"] = maxRun
	}
	return reply, previousLease == nil, nil
}

// addCeiling adds ceiling_remaining_seconds to a claim reply (start and check compute it in machineAttempt's own
// query) (managed-scripts.md 2.1): the server
// ceiling counts from the claim and the runner's timer from the start, so the runner kills the task at the earlier of
// its own maximum and the ceiling minus 60 s on its own clock. Only a runner that advertises long_run/1 gets the
// field (and max_run_seconds in the claim): an older runner decodes these replies strictly and would refuse an
// unknown field, and it is never given a run longer than its own 1 h timeout anyway.
func addCeiling(ctx context.Context, tx pgx.Tx, reply map[string]any, attempt uuid.UUID, now time.Time) error {
	ceiling, err := ledger.Ceiling(ctx, tx, attempt)
	if err == nil {
		reply["ceiling_remaining_seconds"] = remainingSeconds(ceiling, now)
	}
	return err
}

// checkAttempts answers a batched check (managed-scripts.md 3.4): one reply per attempt the runner holds, each the
// same answer a single check would give, in one transaction. An attempt that does not exist for this runner
// answers canceled with code not_found, like the 404 of a single check (the runner then treats the lease as lost).
func checkAttempts(ctx context.Context, tx pgx.Tx, m machineMessage, generation int64) (any, error) {
	if m.Attempt != uuid.Nil || m.Target != uuid.Nil || m.Execution != uuid.Nil || m.Revision != uuid.Nil {
		return nil, invalidField("/attempts", apierr.FieldInvalidFormat, "Address attempts only inside attempts[]")
	}
	if len(m.Attempts) < 1 || len(m.Attempts) > maxRunnerSlots {
		return nil, invalidField("/attempts", apierr.FieldOutOfRange, "Between 1 and "+strconv.Itoa(maxRunnerSlots)+" attempts")
	}
	seen := make(map[uuid.UUID]bool, len(m.Attempts))
	for i, a := range m.Attempts {
		if a.Attempt == uuid.Nil || a.Execution == uuid.Nil || a.Target == uuid.Nil || a.Revision == uuid.Nil || seen[a.Attempt] {
			return nil, invalidField("/attempts/"+strconv.Itoa(i), apierr.FieldInvalidFormat, "Each entry needs distinct, non-empty attempt, execution, target and revision ids")
		}
		seen[a.Attempt] = true
	}
	// Attempts are locked in id order, whatever the request order, so two batches that overlap (a retry, a second
	// request) never wait for each other in opposite orders. The answers keep the request order.
	order := slices.Clone(m.Attempts)
	slices.SortFunc(order, func(a, b attemptTarget) int { return bytes.Compare(a.Attempt[:], b.Attempt[:]) })
	byID := make(map[uuid.UUID]map[string]any, len(order))
	for _, a := range order {
		one := m
		one.Attempt, one.Execution, one.Target, one.Revision = a.Attempt, a.Execution, a.Target, a.Revision
		reply, _, err := machineAttempt(ctx, tx, one, "check", generation)
		if errors.Is(err, pgx.ErrNoRows) {
			byID[a.Attempt] = map[string]any{"attempt_id": a.Attempt, "canceled": true, "code": "not_found"}
			continue
		}
		if err != nil {
			return nil, err
		}
		item := reply.(map[string]any)
		item["attempt_id"] = a.Attempt
		byID[a.Attempt] = item
	}
	replies := make([]map[string]any, 0, len(m.Attempts))
	for _, a := range m.Attempts {
		replies = append(replies, byID[a.Attempt])
	}
	return map[string]any{"protocol_version": 1, "attempts": replies}, nil
}

// remainingSeconds is the whole number of seconds from now to an instant on the server clock, never negative. The
// runner adds it to its own clock, so the two clocks need not agree (like remaining_seconds of a renewal).
func remainingSeconds(at, now time.Time) int {
	return max(0, int(at.Sub(now)/time.Second))
}
func machineAttempt(ctx context.Context, tx pgx.Tx, m machineMessage, op string, generation int64) (any, bool, error) {
	var st ledger.Status
	var until time.Time
	var started, allowed, longRun, rootScript, cancelSignal bool
	// The current lease is the attempt's own; the claim event keeps only the original grant (renewals move it).
	//
	// Drain, not kill (managed-scripts.md 2.4): once an attempt has started, a pause, the publication of another
	// revision (which also clears a pause), a change of the runner's advertised catalog or capabilities no longer
	// revoke it; it runs to its own max_run_seconds. What still revokes a started attempt: archiving the job, a change
	// of the workspace catalog or policy reference (deliberate: what a workspace trusts is a security decision), and a
	// stale credential generation (re-enroll, revoke, disable; a renewal moves the attempt along, see machine). An
	// explicit cancel is a status change and is refused below whatever this says. Before the start the rule stays
	// strict, like claimAttempt: a claimed attempt of a paused or superseded job is never started.
	var ceiling time.Time
	err := tx.QueryRow(ctx, `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10::text],
 lease.occurred_at+make_interval(secs=>least(r.max_run_seconds,$11::int)+$12::int),
 coalesce(j.archived_at IS NULL AND c.generation=$8 AND `+settingsMatchSQL+` AND `+notRevokedSQL+`
 AND (a.started_at IS NOT NULL OR (j.active_revision_id IS NOT DISTINCT FROM t.revision_id AND j.pause_requested_at IS NULL
  AND `+taskOfferedSQL+`
  AND (r.max_run_seconds=$9 OR b.capabilities @> ARRAY[$10::text]) AND r.max_run_seconds<=s.max_run_cap_seconds)),false),
 r.task_kind='`+taskKindScript+`' AND r.run_as='`+runAsRoot+`',
 b.capabilities @> ARRAY[$13::text]
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id JOIN cronhub.jobs j ON j.id=t.job_id
 JOIN cronhub.job_revisions r ON r.id=t.revision_id JOIN cronhub.scope_settings s ON s.scope_id=t.scope_id
 JOIN cronhub.runner_bindings b ON b.runner_id=t.runner_id JOIN cronhub.online_claims c ON c.attempt_id=a.id
 JOIN cronhub.execution_events lease ON lease.attempt_id=a.id AND lease.status='claimed'
 WHERE (a.id,t.id,t.runner_id,t.execution_id,t.revision_id,t.scope_id,t.env)=($1,$2,$3,$4,$5,$6,$7)
 FOR UPDATE OF a FOR SHARE OF j,s`, m.Attempt, m.Target, m.Runner, m.Execution, m.Revision, m.Scope, m.Env, generation, longRunThresholdSeconds, longRunCapability,
		int(ledger.MaxAttemptCeiling/time.Second), int(ledger.CeilingGrace/time.Second), cancelSignalCapability).Scan(&st, &until, &started, &longRun, &ceiling, &allowed, &rootScript, &cancelSignal)
	if err != nil {
		return nil, false, err
	}
	var now time.Time
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return nil, false, err
	}
	if op == "log" {
		if m.Event == uuid.Nil || m.Sequence == nil || *m.Sequence < 0 || *m.Sequence > 255 || len(m.Log) == 0 || len(m.Log) > 65536 || strings.ContainsRune(m.Log, 0) {
			return nil, false, errInput
		}
		var same bool
		err := tx.QueryRow(ctx, `SELECT seq=$3 AND output=$4 FROM cronhub.attempt_log_chunks WHERE attempt_id=$1 AND event_id=$2`, m.Attempt, m.Event, *m.Sequence, m.Log).Scan(&same)
		if err == nil {
			if !same {
				return nil, false, ledger.ErrConflict
			}
			return nil, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, false, err
		}
		if !now.Before(until) || (st != ledger.Running && st != ledger.CancelRequested) {
			return nil, false, ledger.ErrConflict
		}
		var used int
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(octet_length(output)),0) FROM cronhub.attempt_log_chunks WHERE attempt_id=$1`, m.Attempt).Scan(&used); err != nil {
			return nil, false, err
		}
		if used+len(m.Log) > 65536 {
			return nil, false, errInput
		}
		_, err = tx.Exec(ctx, `INSERT INTO cronhub.attempt_log_chunks VALUES($1,$2,$3,$4)`, m.Attempt, m.Event, *m.Sequence, m.Log)
		return nil, false, err
	}
	if op == "renew" {
		// A repeat of an accepted renewal is answered from the ledger, so only a first request needs the gates below.
		if m.Event == uuid.Nil || m.RenewalNo == nil || *m.RenewalNo < 1 {
			return nil, false, errInput
		}
		// The authorization gate comes before the ledger replay on purpose: a replay of an accepted renewal that arrives
		// after the job was archived answers lease_revoked instead of the stored reply. The runner treats every refusal as
		// the loss of the attempt (it kills the process and reports unknown), so the stored reply would not help it either.
		if !allowed {
			return nil, false, ledger.ErrLeaseRevoked
		}
		expires, err := ledger.Renew(ctx, tx, m.address(), m.Event, *m.RenewalNo, now)
		if err != nil {
			return nil, false, err
		}
		return map[string]any{"expires_at": expires, "remaining_seconds": max(0, int(expires.Sub(now).Seconds())), "renewal_no": *m.RenewalNo}, false, nil
	}
	if op == "check" || op == "start" {
		if op == "start" && m.Event == uuid.Nil {
			return nil, false, errInput
		}
		canceled := !allowed || !now.Before(until) || (st != ledger.Claimed && st != ledger.Running)
		reply := map[string]any{"canceled": canceled, "expires_at": until}
		if longRun {
			reply["ceiling_remaining_seconds"] = remainingSeconds(ceiling, now)
		}
		if op == "check" && cancelSignal {
			// An explicit operator cancel only (managed-scripts.md 2.4): canceled is also true for a revocation, an
			// expired lease and an attempt that already ended. Sent only to a runner that advertises cancel_signal/1,
			// because an older runner decodes check replies strictly.
			reply["cancel_requested"] = st == ledger.CancelRequested
		}
		if op == "check" || canceled {
			return reply, false, nil
		}
		if st == ledger.Running {
			var replay bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM cronhub.execution_events WHERE attempt_id=$1 AND source_id=$2 AND status='running')`, m.Attempt, m.Event).Scan(&replay)
			if err == nil && !replay {
				err = ledger.ErrConflict
			}
			return reply, false, err
		}
		ok, err := ledger.Ingest(ctx, tx, m.address(), ledger.Event{SourceID: m.Event, Status: ledger.Running, At: now}, now)
		if err == nil && ok {
			// The first start of this code, account and arguments as root on this runner opens root_new_digest (4.3):
			// a root script revision, or a catalog entry this runner advertises as root.
			if rootScript {
				err = recordRootStart(ctx, tx, m.Runner, m.Attempt, m.Execution, now)
			} else {
				err = recordRootCatalogStart(ctx, tx, m.Runner, m.Attempt, m.Revision, now, "")
			}
		}
		return reply, ok, err
	}
	if m.Event == uuid.Nil || len(m.Log) > 65536 || (m.ExitCode != nil && (*m.ExitCode < math.MinInt32 || *m.ExitCode > math.MaxInt32)) {
		return nil, false, errInput
	}
	switch m.Status {
	case ledger.Succeeded, ledger.Failed, ledger.TimedOut, ledger.Cancelled, ledger.PolicyDenied, ledger.Unknown:
	default:
		return nil, false, errInput
	}
	data, _ := json.Marshal(m)
	fp := sha256.Sum256(data)
	var replay bool
	err = tx.QueryRow(ctx, `SELECT source_id=$2 AND fingerprint=$3 FROM cronhub.attempt_results
 WHERE attempt_id=$1 AND (source_id=$2 OR (status='unknown')=($4='unknown'))
 ORDER BY (source_id=$2) DESC LIMIT 1`, m.Attempt, m.Event, fp[:], m.Status).Scan(&replay)
	if err == nil {
		if !replay {
			return nil, false, ledger.ErrConflict
		}
		return nil, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, err
	}
	next := m.Status
	switch {
	case m.Status == ledger.Unknown && st == ledger.Unknown:
		next = ""
	case !started && st == ledger.Cancelled && (m.Status == ledger.Cancelled || m.Status == ledger.PolicyDenied || m.Status == ledger.Unknown):
		// The host closed an offer before authorizing start. Acknowledge
		// the runner's local receipt without replacing that outcome.
		next = ""
	case m.Status == ledger.Unknown && st == ledger.Claimed && !now.Before(until):
		next = ledger.Cancelled
	}
	if next != "" {
		_, err = ledger.Ingest(ctx, tx, m.address(), ledger.Event{SourceID: m.Event, Status: next, At: now}, now)
		if err != nil {
			return nil, false, err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO cronhub.attempt_results(attempt_id,source_id,status,fingerprint,exit_code,output,truncated,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, m.Attempt, m.Event, m.Status, fp[:], m.ExitCode, strings.ReplaceAll(m.Log, "\x00", "?"), m.Truncated, nilIfEmpty(m.Reason))
	return nil, true, err
}

// nilIfEmpty stores an absent optional text as NULL.
func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
