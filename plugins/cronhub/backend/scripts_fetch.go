package backend

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// fetchScriptSQL reads the code of a script version for runner $4 of scope $2 and environment $3, and only when the
// runner is meant to run it (managed-scripts.md 6.5, threat T8). The version must be pinned by one of:
//
//	(a) the active revision of a live, not paused job of the runner's scope and environment that targets the runner
//	    and that the runner is eligible for as the claim requires it (managed_script/1, and profile.root for a root
//	    revision; the revocation is answered separately below): what it may claim, and what a Local runner fetches
//	    before it acknowledges the offer;
//	(b) the revision of an attempt of the runner that is not finished (a claim in hand, a run in flight, also after
//	    the job moved on to another revision: the run drains);
//	(c) the revision of a Local schedule the runner still owns inside its window (stopped_at IS NULL and valid_until
//	    in the future), so a runner that lost its cache during a handover can fetch again until it stops; an expired
//	    window grants nothing.
//
// Nothing else matches: another runner's job, another scope (the script row is in the caller's scope too), a version
// that no such revision pins (approved or drafted but not published, a newer version of the same script) and a version
// that does not exist give the same "no row", answered 404 not_found with the same body, so a runner learns nothing
// about versions it may not read. The revoked flag is only looked at after that, so 409 script_revoked is answered
// only to a runner that may read the version. Archiving a script does not stop its published revisions, so an
// archived script is fetched like any other.
const fetchScriptSQL = `SELECT v.id,encode(v.sha256,'hex'),v.interpreter,v.parameters,octet_length(v.content),convert_from(v.content,'UTF8'),
 EXISTS(SELECT FROM cronhub.script_version_revocations rv WHERE rv.script_version_id=v.id)
 FROM cronhub.script_versions v JOIN cronhub.scripts s ON s.id=v.script_id
 WHERE v.id=$1 AND s.scope_id=$2 AND (
   EXISTS(SELECT FROM cronhub.job_revisions r JOIN cronhub.jobs j ON j.active_revision_id=r.id
          JOIN cronhub.runner_bindings b ON b.runner_id=$4
          WHERE r.script_version_id=v.id AND j.scope_id=$2 AND j.env=$3 AND j.archived_at IS NULL AND j.pause_requested_at IS NULL
            AND $4=ANY(r.target_ids) AND coalesce(` + scriptRunnerReadySQL + `,false))
   OR EXISTS(SELECT FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id
             JOIN cronhub.job_revisions r ON r.id=t.revision_id
             WHERE t.runner_id=$4 AND t.scope_id=$2 AND a.finished_at IS NULL AND r.script_version_id=v.id)
   OR EXISTS(SELECT FROM cronhub.schedule_assignments sa JOIN cronhub.job_revisions r ON r.id=sa.revision_id
             WHERE sa.runner_id=$4 AND sa.stopped_at IS NULL AND sa.valid_until>clock_timestamp() AND r.script_version_id=v.id))`

// fetchScript answers POST /cronhub/runners/{runner_id}/scripts/{script_version_id}: the version's content with its
// digest, interpreter and parameters contract, as JSON (the content is valid UTF-8 by construction, section 6.1).
// The runner hashes the content and compares it with the digest of its claim or grant before anything runs. A fetch
// is not audited (heartbeat class, section 6.5); a refused one is logged with the runner and the version (never
// content), since a runner asking for code it may not read is a signal.
func (p *Plugin) fetchScript(ctx context.Context, tx pgx.Tx, m machineMessage, scope uuid.UUID, env string, version uuid.UUID) (any, error) {
	var (
		id                      uuid.UUID
		digest, interp, content string
		params                  json.RawMessage
		size                    int
		revoked                 bool
	)
	err := tx.QueryRow(ctx, fetchScriptSQL, version, scope, env, m.Runner).Scan(&id, &digest, &interp, &params, &size, &content, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		if p.deps.Log != nil {
			// Keys from the Webkit log allowlist (anything else is logged as [FILTERED]): actor is the runner, target_id
			// the version it asked for.
			p.deps.Log.Warn("cronhub: script fetch refused", "reason", "not_readable", "actor", m.Runner.String(), "target_id", version.String())
		}
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	if revoked {
		return nil, errScriptRevoked()
	}
	return map[string]any{"protocol_version": 1, "script_version_id": id, "sha256": digest, "interpreter": interp,
		"parameters": params, "size": size, "content": content}, nil
}
