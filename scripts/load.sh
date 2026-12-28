#!/usr/bin/env bash
# CH14 load, HA and rollback harness. Builds the real Webkit host at the ref pinned by plugins/cronhub/go.mod with the
# CronHub plugin, starts two replicas on one PostgreSQL and one Redis in a throwaway Compose project (direct TLS 1.3 +
# machine CA, certificates generated at run time), and drives N simulated hosts with cmd/cronhub-loadgen.
#
#   scripts/load.sh run  --hosts 100 [--duration 30m] [--warmup 3m] [--poll 5s] [--replicas 2] [--chaos SPEC] [--label L]
#   scripts/load.sh ha                  100 hosts, 12 minutes, one replica killed mid-burst and restarted
#   scripts/load.sh smoke               20 hosts, short, one replica (the CI-sized check)
#   scripts/load.sh incidents           1 000 hosts for a short run, then the CH12 incident-pass benchmark at 24 h volume
#   scripts/load.sh rollback            upgrade 0.4.x -> 0.5.0 on a populated database, then roll the plugin build back
#
# Common options: --keep (leave the stack running and print how to remove it), --out DIR.
# CRONHUB_LOAD_TAMPER_EVIDENCE=none|hash_chain (default none) sets Webkit's audit.tamper_evidence on every replica.
# CRONHUB_LOAD_WEBKIT_CPUS (3, per replica) and CRONHUB_LOAD_DB_CPUS (5) may not exceed the host's CPU count.
# Only the Compose project named below (default cronhub-ch14, plus -<mode>) is ever created or removed. Results go to
# plugins/cronhub/docs/load/results/<date>-<label>/ and contain no secrets.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
plugin_root="$repo_root/plugins/cronhub"
webkit_repo="${WEBKIT_REPO_URL:-https://github.com/hieunyit/webkit.git}"
cache_root="${CRONHUB_LOAD_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/cronhub-load}"
# shellcheck source=lib/webkit-ref.sh
source "$repo_root/scripts/lib/webkit-ref.sh"
# shellcheck source=lib/stage-webkit.sh
source "$repo_root/scripts/lib/stage-webkit.sh"
# shellcheck source=lib/e2e-certs.sh
source "$repo_root/scripts/lib/e2e-certs.sh"

mode="${1:-}"
[[ -n "$mode" ]] || { sed -n 2,18p "${BASH_SOURCE[0]}" >&2; exit 2; }
shift

hosts=100 duration=30m warmup=3m poll=5s replicas=2 chaos="" label="" keep=0 out_dir="" drain=6m
while [[ $# -gt 0 ]]; do
	case "$1" in
		--hosts) hosts="$2"; shift 2 ;;
		--duration) duration="$2"; shift 2 ;;
		--warmup) warmup="$2"; shift 2 ;;
		--poll) poll="$2"; shift 2 ;;
		--replicas) replicas="$2"; shift 2 ;;
		--chaos) chaos="$2"; shift 2 ;;
		--label) label="$2"; shift 2 ;;
		--out) out_dir="$2"; shift 2 ;;
		--drain) drain="$2"; shift 2 ;;
		--keep) keep=1; shift ;;
		*) echo "unknown option $1" >&2; exit 2 ;;
	esac
done

for tool in docker curl openssl git tar go; do
	command -v "$tool" >/dev/null 2>&1 || { echo "$tool is required." >&2; exit 1; }
done
export GOWORK=off

case "$mode" in
	run) : "${label:=load-${hosts}h}" ;;
	ha) hosts=100 duration=10m warmup=3m replicas=2; : "${label:=ha}" ;;
	smoke) hosts=20 duration=3m warmup=1m replicas=1 drain=4m; : "${label:=smoke}" ;;
	incidents) hosts=1000 duration=6m warmup=3m replicas=2; export CRONHUB_LOAD_LOADGEN_ARGS="-setup-only"; : "${label:=incidents}" ;;
	rollback) hosts=20 duration=9m warmup=1m replicas=1 drain=4m; : "${label:=rollback}" ;;
	*) echo "unknown mode $mode" >&2; exit 2 ;;
esac

export CRONHUB_LOAD_TAMPER_EVIDENCE="${CRONHUB_LOAD_TAMPER_EVIDENCE:-none}"
case "$CRONHUB_LOAD_TAMPER_EVIDENCE" in
	none|hash_chain) ;;
	*) echo "CRONHUB_LOAD_TAMPER_EVIDENCE must be none or hash_chain" >&2; exit 2 ;;
esac
export CRONHUB_LOAD_WEBKIT_CPUS="${CRONHUB_LOAD_WEBKIT_CPUS:-3}" CRONHUB_LOAD_DB_CPUS="${CRONHUB_LOAD_DB_CPUS:-5}"

project="${CRONHUB_LOAD_PROJECT:-cronhub-ch14}-${label}"
project="${project//[^a-z0-9-]/-}"
export WEBKIT_TEST_DB_PORT="${CRONHUB_LOAD_DB_PORT:-29632}"
export CRONHUB_LOAD_PORT1="${CRONHUB_LOAD_PORT1:-29643}" CRONHUB_LOAD_PORT2="${CRONHUB_LOAD_PORT2:-29644}"
export CRONHUB_TEST_MAILPIT_PORT="${CRONHUB_LOAD_MAILPIT_PORT:-29625}"

date_tag="$(date -u +%Y-%m-%d)"
results="${out_dir:-$plugin_root/docs/load/results/${date_tag}-${label}}"
tmp_root="$(mktemp -d "${TMPDIR:-/tmp}/cronhub-load.XXXXXX")"
certs_dir="$tmp_root/certs"
export CRONHUB_LOAD_CERTS="$certs_dir"
loadgen_bin="$tmp_root/cronhub-loadgen"
stack_started=0

compose_files=(-f "$repo_root/docker-compose.test.yml" -f "$repo_root/docker-compose.load.yml")
compose=(docker compose --project-name "$project" --project-directory "$repo_root" "${compose_files[@]}")

cleanup() {
	local status=$?
	if [[ "$keep" == 1 && "$stack_started" == 1 ]]; then
		printf 'Stack still running. Remove it with:\n  CRONHUB_LOAD_IMAGE=%s CRONHUB_LOAD_CERTS=%s WEBKIT_TEST_ROOT=%s %s down -v --remove-orphans\n' \
			"${CRONHUB_LOAD_IMAGE:-x}" "$certs_dir" "${WEBKIT_TEST_ROOT:-x}" "${compose[*]}"
		return
	fi
	if [[ "$stack_started" == 1 ]]; then
		if [[ "$status" != 0 ]]; then
			mkdir -p "$results"
			"${compose[@]}" logs --no-color --timestamps > "$results/compose.log" 2>&1 || true
		fi
		"${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
	fi
	rm -rf "$tmp_root"
}
trap cleanup EXIT

# build_image <plugin source dir> <tag-suffix>: stage Webkit at the pinned ref with that plugin tree and build the
# image once per (webkit ref, plugin tree, loadgen-independent) stamp. Sets CRONHUB_LOAD_IMAGE and WEBKIT_TEST_ROOT.
build_image() {
	local src="$1" suffix="$2" ref stamp stage
	webkit_resolve_ref "$src" >&2
	ref="$WEBKIT_RESOLVED_REF"
	stamp="$(cd "$src" && find . -type f ! -path './frontend/node_modules/*' ! -path './frontend/dist/*' ! -path './e2e/*' ! -path './docs/*' ! -path './cmd/cronhub-loadgen/*' \
		! -path './frontend/test-results*' ! -path './frontend/playwright-report/*' -print0 | sort -z | xargs -0 sha256sum | sha256sum | cut -c1-12)"
	stage="$cache_root/$ref-$stamp"
	export WEBKIT_TEST_ROOT="$stage/webkit"
	export CRONHUB_LOAD_IMAGE="cronhub-webkit-load:${ref}-${stamp}${suffix}"
	WEBKIT_REF_USED="$ref"
	if docker image inspect "$CRONHUB_LOAD_IMAGE" >/dev/null 2>&1; then
		echo "Image $CRONHUB_LOAD_IMAGE already built." >&2
		return
	fi
	if [[ ! -d "$stage/webkit" ]]; then
		mkdir -p "$stage"
		stage_webkit_host "$src" "$webkit_repo" "$ref" "$stage/webkit.partial" >&2
		mv "$stage/webkit.partial" "$stage/webkit"
	fi
	docker build -q -t "$CRONHUB_LOAD_IMAGE" -f "$stage/webkit/deploy/Dockerfile" \
		--build-arg VERSION="cronhub-load-${stamp}" --build-arg COMMIT=local --build-arg BUILT_AT=local "$stage/webkit" >&2
}

wait_https() { # <port>
	local port="$1"
	for _ in $(seq 1 120); do
		if curl --silent --fail --cacert "$certs_dir/server-ca.crt" --resolve "localhost:${port}:127.0.0.1" "https://localhost:${port}/healthz" >/dev/null 2>&1; then return 0; fi
		sleep 2
	done
	echo "Webkit on port $port did not become healthy over TLS." >&2
	"${compose[@]}" logs --no-color --tail 40 webkit migrate >&2 || true
	return 1
}

bring_up() { # <replica count>
	e2e_make_certs "$certs_dir"
	stack_started=1
	"${compose[@]}" up -d db redis mailpit
	"${compose[@]}" up -d webkit
	wait_https "$CRONHUB_LOAD_PORT1"
	if [[ "$1" -ge 2 ]]; then
		"${compose[@]}" up -d --no-deps webkit2
		wait_https "$CRONHUB_LOAD_PORT2"
	fi
}

invite() { # <who>
	"${compose[@]}" run --rm -T --no-deps webkit create-admin "load-$1@example.test" "Load $1" | tail -1
}

pg_url="postgres://webkit:webkit@127.0.0.1:${WEBKIT_TEST_DB_PORT}/webkit?sslmode=disable"

build_loadgen() {
	(cd "$plugin_root" && go build -trimpath -o "$loadgen_bin" ./cmd/cronhub-loadgen)
}

plugin_sha="$(git -C "$repo_root" rev-parse --short=12 HEAD)$(git -C "$repo_root" diff --quiet HEAD -- plugins scripts docker-compose.load.yml 2>/dev/null || echo '+dirty')"

run_loadgen() { # <label> <replicas> <hosts> <duration> <warmup> <chaos> <outdir>
	local lbl="$1" reps="$2" n="$3" dur="$4" wu="$5" ch="$6" od="$7" base ca_args
	base="https://localhost:${CRONHUB_LOAD_PORT1}"
	[[ "$reps" -ge 2 ]] && base="$base,https://localhost:${CRONHUB_LOAD_PORT2}"
	mkdir -p "$od"
	# Words separated by US (0x1f), so a path with spaces stays one word (loadgen splits on it).
	local compose_cmd=(docker compose --project-name "$project" --project-directory "$repo_root" "${compose_files[@]}")
	local compose_arg
	compose_arg="$(IFS=$'\x1f'; printf '%s' "${compose_cmd[*]}")"
	"$loadgen_bin" -base "$base" -ca "$certs_dir/server-ca.crt" \
		-invite-admin "$(invite admin)" -invite-reviewer "$(invite reviewer)" -pg "$pg_url" \
		-hosts "$n" -duration "$dur" -warmup "$wu" -poll "$poll" -drain "$drain" -out "$od" -label "$lbl" \
		-compose "$compose_arg" \
		-tamper-evidence "$CRONHUB_LOAD_TAMPER_EVIDENCE" -cpu-limits "webkit=$CRONHUB_LOAD_WEBKIT_CPUS db=$CRONHUB_LOAD_DB_CPUS" \
		-project "$project" -chaos "$ch" -webkit-ref "$WEBKIT_REF_USED" -plugin-sha "$plugin_sha" ${CRONHUB_LOAD_LOADGEN_ARGS:-}
}

case "$mode" in
	run|ha|smoke|incidents)
		build_loadgen
		build_image "$plugin_root" ""
		bring_up "$replicas"
		case "$mode" in
			ha)
				# Kill replica 2 at the start of a burst minute (the window starts on a minute boundary; ticks of the 5 minute
				# job fall on minutes divisible by 5), bring it back a minute later, then do the same to replica 1.
				[[ -n "$chaos" ]] || chaos="2m:kill:webkit2,3m30s:start:webkit2,6m:kill:webkit,7m30s:start:webkit"
				;;
			run)
				# A rolling restart of the replicas (worker and plugin restart) inside the window, one at a time.
				if [[ -z "$chaos" && "$replicas" -ge 2 ]]; then
					chaos="10m:restart:webkit2,20m:restart:webkit"
				fi
				;;
		esac
		set +e
		run_loadgen "$label" "$replicas" "$hosts" "$duration" "$warmup" "$chaos" "$results"
		rc=$?
		set -e
		if [[ "$mode" == incidents ]]; then
			# The statements are extracted from backend/incidents.go, never copied: the incremental derivation, the full one
			# of CH12 (measured for comparison), the state reconciliation and the pruning of every pass.
			extract_sql() {
				awk -v name="$1" 'BEGIN{start="^const " name " = `"} $0 ~ start{flag=1; sub(start,""); if ($0 ~ /`$/) {sub(/`$/,""); print; exit} print; next} flag{ if ($0 ~ /`$/) {sub(/`$/,""); print; exit} print }' \
					"$plugin_root/backend/incidents.go" > "$2"
				[[ -s "$2" ]] || { echo "could not extract $1" >&2; exit 1; }
			}
			extract_sql incidentReconcileSQL "$tmp_root/incident.sql"
			extract_sql incidentFullReconcileSQL "$tmp_root/incident-full.sql"
			extract_sql incidentRebuildSQL "$tmp_root/incident-rebuild.sql"
			extract_sql incidentPruneEventsSQL "$tmp_root/incident-prune-events.sql"
			extract_sql incidentPrunePairsSQL "$tmp_root/incident-prune-pairs.sql"
			"$loadgen_bin" incident-bench -pg "$pg_url" -sql-file "$tmp_root/incident.sql" -full-sql-file "$tmp_root/incident-full.sql" \
				-rebuild-sql-file "$tmp_root/incident-rebuild.sql" -prune-sql-file "$tmp_root/incident-prune-events.sql,$tmp_root/incident-prune-pairs.sql" -out "$results" -wait "${CRONHUB_LOAD_INCIDENT_WAIT:-6m}"
		fi
		exit "$rc"
		;;
	rollback)
		# The previous release (plugin 0.4.x, migrations 00001-00014) is the last commit before the CH12 incidents migrations;
		# override with CRONHUB_LOAD_OLD_REF. Both builds use the same Webkit ref, so only the plugin changes.
		old_ref="${CRONHUB_LOAD_OLD_REF:-ce0fdce}"
		git -C "$repo_root" cat-file -e "$old_ref^{commit}" || { echo "commit $old_ref not found" >&2; exit 1; }
		mkdir -p "$tmp_root/old"
		git -C "$repo_root" archive "$old_ref" plugins/cronhub | tar -x -C "$tmp_root/old"
		old_src="$tmp_root/old/plugins/cronhub"
		old_version="$(sed -n 's/^version: "\(.*\)"/\1/p' "$old_src/plugin.yaml")"
		new_version="$(sed -n 's/^version: "\(.*\)"/\1/p' "$plugin_root/plugin.yaml")"
		build_loadgen
		build_image "$plugin_root" ""
		new_image="$CRONHUB_LOAD_IMAGE"
		export WEBKIT_REF="$WEBKIT_REF_USED"
		build_image "$old_src" "-old"
		old_image="$CRONHUB_LOAD_IMAGE"
		echo "old plugin $old_version ($old_ref, $old_image); new plugin $new_version ($new_image)"
		export CRONHUB_LOAD_IMAGE="$old_image"
		bring_up 1
		mkdir -p "$results/snapshots"
		snap() { # <name>
			{
				echo "# $1 at $(date -u +%H:%M:%S) UTC"
				"${compose[@]}" exec -T db psql -U webkit -d webkit -At -F ' ' -c "
SELECT 'plugin migrations applied', count(*), max(version_id) FROM cronhub.goose_db_version WHERE is_applied;
SELECT 'executions', count(*) FROM cronhub.job_executions;
SELECT 'targets', count(*) FROM cronhub.execution_targets;
SELECT 'attempts', count(*) FROM cronhub.execution_attempts;
SELECT 'events', count(*) FROM cronhub.execution_events;
SELECT 'results', count(*) FROM cronhub.attempt_results;
SELECT 'log chunks', count(*) FROM cronhub.attempt_log_chunks;
SELECT 'non-final attempts', count(*) FROM cronhub.execution_attempts WHERE status IN ('queued','claimed','running','cancel_requested');
SELECT 'audit events (cronhub.*)', count(*) FROM core.audit_events WHERE action LIKE 'cronhub.%';
SELECT 'incident tables', count(*) FROM information_schema.tables WHERE table_schema='cronhub' AND table_name LIKE 'incident%';
SELECT 'index attempts_recent_finish', count(*) FROM pg_indexes WHERE schemaname='cronhub' AND indexname='attempts_recent_finish';
SELECT 'invalid indexes', count(*) FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='cronhub' AND NOT i.indisvalid;
SELECT 'schedule', name, last_run_at, next_run_at FROM core.job_schedules WHERE name LIKE 'cronhub.%';
SELECT 'core jobs', name, status, count(*) FROM core.jobs WHERE name LIKE 'cronhub.%' GROUP BY name, status ORDER BY name, status;
" 2>&1 || true
			} >> "$results/snapshots/$1.txt"
		}
		scripts_dir="$tmp_root/steps"; mkdir -p "$scripts_dir"
		cq="$(printf '%q ' "${compose[@]}")"
		cat > "$scripts_dir/migrate-new.sh" <<EOS
#!/usr/bin/env bash
set -euo pipefail
$(declare -f snap)
results='$results'; compose=($cq)
snap before-upgrade
export CRONHUB_LOAD_IMAGE='$new_image'
echo "migrate with the new image while the old build is serving (rolling upgrade, schema first)" >> "\$results/snapshots/steps.log"
t=\$(date +%s)
"\${compose[@]}" run --rm -T --no-deps migrate >> "\$results/snapshots/steps.log" 2>&1
echo "migrate finished in \$(( \$(date +%s) - t )) s" >> "\$results/snapshots/steps.log"
snap after-schema-upgrade-old-build-serving
EOS
		cat > "$scripts_dir/swap-new.sh" <<EOS
#!/usr/bin/env bash
set -euo pipefail
$(declare -f snap)
results='$results'; compose=($cq)
export CRONHUB_LOAD_IMAGE='$new_image'
"\${compose[@]}" up -d --no-deps --force-recreate webkit >> "\$results/snapshots/steps.log" 2>&1
for _ in \$(seq 1 60); do curl -sf --cacert '$certs_dir/server-ca.crt' --resolve "localhost:$CRONHUB_LOAD_PORT1:127.0.0.1" "https://localhost:$CRONHUB_LOAD_PORT1/healthz" >/dev/null && break; sleep 2; done
echo "new build serving" >> "\$results/snapshots/steps.log"
snap new-build-serving
EOS
		cat > "$scripts_dir/rollback-old.sh" <<EOS
#!/usr/bin/env bash
set -euo pipefail
$(declare -f snap)
results='$results'; compose=($cq)
# Runbook step 4: jobs are paused (the pause step ran before this one); reconcile what is running, then return to the
# compatible build. The schema stays at the newest migration (only the image is rolled back, docs/runbook.md of Webkit).
for _ in \$(seq 1 60); do
  n=\$("\${compose[@]}" exec -T db psql -U webkit -d webkit -At -c "SELECT count(*) FROM cronhub.execution_attempts WHERE status IN ('queued','claimed','running','cancel_requested')")
  [ "\$n" = 0 ] && break
  sleep 3
done
echo "in-flight attempts when the build was swapped back: \$n" >> "\$results/snapshots/steps.log"
snap before-rollback
# Webkit TickSchedules stops at the first due schedule row whose job the running build does not register, so a row left by
# the newer build (cronhub.incidents exists since 0.5.0) freezes every cron job of the platform after the swap back. The
# runbook step: delete the rows of jobs the compatible build does not know (the new build registers them again).
if [ '${CRONHUB_LOAD_ROLLBACK_SCHEDULE_CLEANUP:-1}' = 1 ]; then
  "\${compose[@]}" exec -T db psql -U webkit -d webkit -At -c "DELETE FROM core.job_schedules WHERE name = 'cronhub.incidents'" >> "\$results/snapshots/steps.log" 2>&1
  echo "deleted the core.job_schedules row of cronhub.incidents (not registered by the old build)" >> "\$results/snapshots/steps.log"
else
  echo "schedule cleanup skipped (CRONHUB_LOAD_ROLLBACK_SCHEDULE_CLEANUP=0)" >> "\$results/snapshots/steps.log"
fi
export CRONHUB_LOAD_IMAGE='$old_image'
echo "old build runs migrate against a database that is ahead of it:" >> "\$results/snapshots/steps.log"
set +e
"\${compose[@]}" run --rm -T --no-deps migrate >> "\$results/snapshots/steps.log" 2>&1
echo "old-build migrate exit status: \$?" >> "\$results/snapshots/steps.log"
set -e
"\${compose[@]}" up -d --no-deps --force-recreate webkit >> "\$results/snapshots/steps.log" 2>&1
for _ in \$(seq 1 60); do curl -sf --cacert '$certs_dir/server-ca.crt' --resolve "localhost:$CRONHUB_LOAD_PORT1:127.0.0.1" "https://localhost:$CRONHUB_LOAD_PORT1/healthz" >/dev/null && break; sleep 2; done
echo "old build serving again" >> "\$results/snapshots/steps.log"
snap old-build-serving-on-new-schema
EOS
		chmod +x "$scripts_dir"/*.sh
		[[ -n "$chaos" ]] || chaos="1m:script:$scripts_dir/migrate-new.sh,3m:script:$scripts_dir/swap-new.sh,5m:pause:jobs,5m10s:script:$scripts_dir/rollback-old.sh,6m30s:resume:jobs"
		duration=9m; warmup=1m
		# The 0.4.x plugin has the nested pool acquire that hostTx gates (txgate.go): register runners two at a time on it.
		export CRONHUB_LOAD_LOADGEN_ARGS="-setup-par 2"
		set +e
		run_loadgen "$label" 1 "$hosts" "$duration" "$warmup" "$chaos" "$results"
		rc=$?
		set -e
		snap end-of-run
		exit "$rc"
		;;
esac
