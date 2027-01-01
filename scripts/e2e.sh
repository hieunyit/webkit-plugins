#!/usr/bin/env bash
# End-to-end suite: real Webkit host (built at the go.mod-pinned ref with the
# CronHub plugin, direct TLS 1.3 + machine CA), PostgreSQL, Redis and a real
# webkit-runner container, driven through the UI with Playwright.
#
#   scripts/e2e.sh            run the suite, then remove what this script started
#   scripts/e2e.sh --keep     leave the stack running (prints the cleanup command)
#   scripts/e2e.sh -- <args>  pass the remaining arguments to `playwright test`
#   E2E_INSTALL=1 scripts/e2e.sh
#                             the one-line install E2E (tests/08-one-line-install.spec.ts) instead of the suite above:
#                             builds the runner packages into a temp dir and stages them (needs go), starts three PRIVILEGED
#                             systemd containers (Ubuntu 24.04, Rocky 9; docker-compose.install-e2e.yml) instead of the
#                             runner container, and runs the real install command in them. Disposable CI or local use.
#
# Browser: by default Playwright's own Chromium on this host (CI installs it with its system libraries). If the host
# lacks them, E2E_BROWSER=docker runs only the browser in the official Playwright image (host networking) and the
# tests, which also drive `docker compose`, stay on the host.
#
# Only the Compose project named below is ever torn down.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
plugin_root="$repo_root/plugins/cronhub"
e2e_dir="$plugin_root/e2e"
webkit_repo="${WEBKIT_REPO_URL:-https://github.com/hieunyit/webkit.git}"
# shellcheck source=lib/webkit-ref.sh
source "$repo_root/scripts/lib/webkit-ref.sh"
# shellcheck source=lib/stage-webkit.sh
source "$repo_root/scripts/lib/stage-webkit.sh"
# shellcheck source=lib/e2e-certs.sh
source "$repo_root/scripts/lib/e2e-certs.sh"
# shellcheck source=lib/install-demo.sh
source "$repo_root/scripts/lib/install-demo.sh"

keep_stack=0
pw_args=()
while [[ $# -gt 0 ]]; do
	case "$1" in
		--keep) keep_stack=1; shift ;;
		--) shift; pw_args=("$@"); break ;;
		*) echo "Usage: $0 [--keep] [-- playwright args]" >&2; exit 2 ;;
	esac
done

for tool in docker curl openssl git tar node npm; do
	command -v "$tool" >/dev/null 2>&1 || { echo "$tool is required." >&2; exit 1; }
done

webkit_resolve_ref "$plugin_root"
webkit_ref="$WEBKIT_RESOLVED_REF"

project="${CRONHUB_E2E_PROJECT:-${E2E_INSTALL:+cronhub-install-e2e}}"
project="${project:-cronhub-e2e}"
# Keep the compose-test demo settings from leaking into the e2e stack.
unset WEBKIT_TEST_PUBLIC_HOST WEBKIT_TEST_BIND
export WEBKIT_TEST_HTTP_PORT="${WEBKIT_E2E_HTTPS_PORT:-29443}"
export WEBKIT_TEST_DB_PORT="${WEBKIT_E2E_DB_PORT:-29432}"
export CRONHUB_TEST_MAILPIT_PORT="${CRONHUB_E2E_MAILPIT_PORT:-29025}"

tmp_root="$(mktemp -d "${TMPDIR:-/tmp}/cronhub-e2e.XXXXXX")"
webkit_root="$tmp_root/webkit"
certs_dir="$tmp_root/certs"
export WEBKIT_TEST_ROOT="$webkit_root"
export CRONHUB_E2E_CERTS="$certs_dir"
export CRONHUB_TLS_CERTS="$certs_dir"
compose_files=("$repo_root/docker-compose.test.yml" "$repo_root/docker-compose.tls.yml" "$repo_root/docker-compose.e2e.yml")
stack_services=(db redis mailpit webkit runner)
install_mode="${E2E_INSTALL:-}"
if [[ -n "$install_mode" ]]; then
	compose_files+=("$repo_root/docker-compose.install-e2e.yml")
	stack_services=(db redis mailpit webkit host-ubuntu host-rocky host-deleted)
	[[ ${#pw_args[@]} -gt 0 ]] || pw_args=(tests/08-one-line-install.spec.ts)
	command -v go >/dev/null 2>&1 || { echo 'go is required (it builds the runner packages).' >&2; exit 1; }
fi
compose=(docker compose --project-name "$project" --project-directory "$repo_root")
for f in "${compose_files[@]}"; do compose+=(-f "$f"); done
stack_started=0
browser_name="${project}-browser"
browser_started=0

cleanup() {
	local status=$?
	if [[ "$stack_started" == 1 && "$status" != 0 ]]; then
		# Evidence for a failed run (uploaded by CI): container logs and the runner's own log file.
		mkdir -p "$e2e_dir/test-results"
		"${compose[@]}" logs --no-color --timestamps > "$e2e_dir/test-results/compose.log" 2>&1 || true
		if [[ -n "$install_mode" ]]; then
			for host in host-ubuntu host-rocky host-deleted; do
				"${compose[@]}" exec -T "$host" sh -c 'journalctl -u webkit-runner --no-pager 2>&1 | tail -200; ls -l /etc/webkit-runner /etc/systemd/system/webkit-runner.service.d 2>&1' > "$e2e_dir/test-results/${host}.log" 2>&1 || true
			done
		else
			"${compose[@]}" exec -T runner sh -c 'cat /var/log/webkit-runner.log 2>/dev/null' > "$e2e_dir/test-results/runner.log" 2>&1 || true
		fi
	fi
	if [[ "$browser_started" == 1 ]]; then
		docker rm -f "$browser_name" >/dev/null 2>&1 || true
	fi
	rm -rf "$e2e_dir/.state"
	if [[ "$keep_stack" == 1 && "$stack_started" == 1 ]]; then
		printf 'E2E stack is still running (https://localhost:%s). Stop it with:\n  WEBKIT_TEST_ROOT=%s CRONHUB_E2E_CERTS=%s CRONHUB_TLS_CERTS=%s docker compose --project-name %s --project-directory %s%s down -v\n' \
			"$WEBKIT_TEST_HTTP_PORT" "$webkit_root" "$certs_dir" "$certs_dir" "$project" "$repo_root" \
			"$(printf ' -f %s' "${compose_files[@]}")"
	else
		if [[ "$stack_started" == 1 ]]; then
			"${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
		fi
		rm -rf "$tmp_root"
	fi
}
trap cleanup EXIT

started_at=$SECONDS
e2e_make_certs "$certs_dir"
# The plugin embeds the packages it serves: build them before staging (the staging copies the untracked files along).
# (built into a temporary directory and copied into the staged plugin; the worktree's backend/runnerdist stays empty).
if [[ -n "$install_mode" ]]; then build_runnerdist "$repo_root" "$tmp_root/runnerdist"; fi
stage_webkit_host "$plugin_root" "$webkit_repo" "$webkit_ref" "$webkit_root"
if [[ -n "$install_mode" ]]; then stage_runnerdist "$tmp_root/runnerdist" "$webkit_root"; fi

cd "$repo_root"
stack_started=1
"${compose[@]}" up --build -d "${stack_services[@]}"

base_url="https://localhost:${WEBKIT_TEST_HTTP_PORT}"
# Wait on a concrete condition: the API answers its health probe over TLS,
# verified against the throwaway CA (also proves the SANs are right).
ready=0
for _ in $(seq 1 90); do
	if curl --silent --fail --cacert "$certs_dir/server-ca.crt" --resolve "localhost:${WEBKIT_TEST_HTTP_PORT}:127.0.0.1" "$base_url/healthz" >/dev/null; then
		ready=1
		break
	fi
	sleep 2
done
if [[ "$ready" != 1 ]]; then
	"${compose[@]}" logs --no-color webkit migrate
	echo 'Webkit did not become healthy over TLS.' >&2
	exit 1
fi

# Three humans, created through Webkit's own invitation flow (create-admin
# prints a one-use invite URL). Roles and scope are created by the suite through
# the API (a runner needs no service account or role).
invites=()
for who in admin reviewer limited; do
	out="$("${compose[@]}" run --rm -T --no-deps webkit create-admin "e2e-${who}@example.test" "E2E ${who}" | tail -1)"
	invites+=("$out")
done

cd "$e2e_dir"
npm ci --no-audit --no-fund
if [[ "${E2E_BROWSER:-local}" == docker ]]; then
	pw_version="$(node -p "require('./node_modules/@playwright/test/package.json').version")"
	browser_port="${E2E_BROWSER_PORT:-29900}"
	docker rm -f "$browser_name" >/dev/null 2>&1 || true
	docker run -d --init --network host --name "$browser_name" --user "$(id -u):$(id -g)" -e HOME=/tmp \
		-v "$e2e_dir:/e2e:ro" -w /e2e "mcr.microsoft.com/playwright:v${pw_version}-noble" \
		npx playwright run-server --port "$browser_port" --host 127.0.0.1 >/dev/null
	browser_started=1
	for _ in $(seq 1 60); do
		docker logs "$browser_name" 2>&1 | grep -q 'Listening on' && break
		sleep 1
	done
	docker logs "$browser_name" 2>&1 | grep -q 'Listening on' || { docker logs "$browser_name" >&2; echo 'Playwright browser server did not start.' >&2; exit 1; }
	export PW_TEST_CONNECT_WS_ENDPOINT="ws://127.0.0.1:${browser_port}/"
elif [[ -z "${E2E_SKIP_BROWSER_INSTALL:-}" ]]; then
	npx playwright install chromium
fi

# Node verifies the TLS listener against the throwaway CA (the browser ignores certificate errors).
export NODE_EXTRA_CA_CERTS="$certs_dir/server-ca.crt"
export E2E_BASE_URL="$base_url"
export E2E_CERTS_DIR="$certs_dir"
export E2E_COMPOSE_PROJECT="$project"
export E2E_COMPOSE_FILES
E2E_COMPOSE_FILES="$(IFS=:; echo "${compose_files[*]}")"
export E2E_INSTALL="$install_mode"
export E2E_COMPOSE_DIR="$repo_root"
export E2E_INVITE_ADMIN="${invites[0]}" E2E_INVITE_REVIEWER="${invites[1]}" E2E_INVITE_LIMITED="${invites[2]}"
npx playwright test "${pw_args[@]}"
printf 'PASS: CronHub E2E finished in %ss (Webkit %s)\n' "$((SECONDS - started_at))" "$webkit_ref"
