#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
plugin_root="$repo_root/plugins/cronhub"
webkit_repo="${WEBKIT_REPO_URL:-https://github.com/hieunyit/webkit.git}"
# shellcheck source=lib/webkit-ref.sh
source "$repo_root/scripts/lib/webkit-ref.sh"
webkit_resolve_ref "$plugin_root"
webkit_ref="$WEBKIT_RESOLVED_REF"
project="${COMPOSE_PROJECT_NAME:-cronhub-integration-test}"
state_file="${TMPDIR:-/tmp}/cronhub-compose-test.${project}.webkit-root"
keep_stack=0
stack_started=0
if [[ "${1:-}" == "--keep" ]]; then keep_stack=1; fi

tmp_root="$(mktemp -d "${TMPDIR:-/tmp}/cronhub-compose-test.XXXXXX")"
webkit_root="$tmp_root/webkit"
export WEBKIT_TEST_ROOT="$webkit_root"
compose=(docker compose --project-name "$project" --project-directory "$repo_root" -f "$repo_root/docker-compose.test.yml")

cleanup() {
	if [[ "$keep_stack" == 1 && "$stack_started" == 1 ]]; then
		printf '%s\n' "$webkit_root" > "$state_file"
		printf 'Test stack is still running. Stop it with: docker compose --project-name %s --project-directory %s -f %s down -v\n' "$project" "$repo_root" "$repo_root/docker-compose.test.yml"
		printf 'Temporary Webkit build source: %s\n' "$webkit_root"
	else
		rm -f "$state_file"
		"${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
		rm -rf "$tmp_root"
	fi
}
trap cleanup EXIT

command -v docker >/dev/null 2>&1 || { echo 'Docker is required.' >&2; exit 1; }
command -v curl >/dev/null 2>&1 || { echo 'curl is required.' >&2; exit 1; }

webkit_fetch "$webkit_repo" "$webkit_ref" "$webkit_root"
mkdir -p "$webkit_root/plugins/cronhub"
tar -C "$plugin_root" \
	--exclude=.git --exclude=frontend/node_modules --exclude=frontend/dist \
	--exclude=frontend/test-results --exclude=frontend/test-results.previous \
	--exclude=frontend/playwright-report \
	-cf - . | tar -C "$webkit_root/plugins/cronhub" -xf -
rm -f "$webkit_root/plugins/cronhub/go.mod" "$webkit_root/plugins/cronhub/go.sum"

# This temporary checkout is the host build workspace. Keep plugin source in its
# own repo; rewrite only the staged copy to Webkit's in-tree module path.
sed -i \
	-e 's#github.com/hieunyit/plugins/cronhub/backend#github.com/hieunyit/webkit/plugins/cronhub/backend#' \
	-e 's/default_enabled: false/default_enabled: true/' \
	"$webkit_root/plugins/cronhub/plugin.yaml"
find "$webkit_root/plugins/cronhub" -type f -name '*.go' -exec \
	sed -i 's#github.com/hieunyit/plugins/cronhub#github.com/hieunyit/webkit/plugins/cronhub#g' {} +

if command -v npm >/dev/null 2>&1 && command -v node >/dev/null 2>&1; then
	cd "$webkit_root"
	npm ci --prefix web
	node tools/webkit-plugin/bin/webkit-plugin.mjs sync
	npm install --prefix web --package-lock-only --ignore-scripts
else
	docker run --rm -v "$webkit_root:/src" -w /src node:24-alpine sh -eu -c '
		npm ci --prefix web
		node tools/webkit-plugin/bin/webkit-plugin.mjs sync
		npm install --prefix web --package-lock-only --ignore-scripts
	'
fi

cd "$plugin_root"
"${compose[@]}" up --build -d
stack_started=1

http_port="${WEBKIT_TEST_HTTP_PORT:-28080}"
ready=0
for _ in $(seq 1 90); do
	if curl --silent --fail "http://127.0.0.1:${http_port}/healthz" >/dev/null; then
		ready=1
		break
	fi
	sleep 2
done
if [[ "$ready" != 1 ]]; then
	"${compose[@]}" logs --no-color webkit migrate
	echo 'Webkit did not become healthy.' >&2
	exit 1
fi

plugin_status="$(curl --silent --show-error -o "$tmp_root/cronhub-status.json" -w '%{http_code}' "http://127.0.0.1:${http_port}/api/v1/cronhub/status")"
if [[ "$plugin_status" != 401 ]]; then
	cat "$tmp_root/cronhub-status.json" >&2 || true
	"${compose[@]}" logs --no-color webkit migrate
	echo "Expected CronHub route to be registered and protected (401); got HTTP ${plugin_status}." >&2
	exit 1
fi
cronhub_page="$(curl --silent --show-error -o "$tmp_root/cronhub-page.html" -w '%{http_code}' "http://127.0.0.1:${http_port}/cronhub/jobs")"
if [[ "$cronhub_page" != 200 ]] || ! grep -Eq '<div id="root"|<div id="app"' "$tmp_root/cronhub-page.html"; then
	cat "$tmp_root/cronhub-page.html" >&2 || true
	"${compose[@]}" logs --no-color webkit
	echo "Expected Webkit SPA shell for /cronhub/jobs; got HTTP ${cronhub_page}." >&2
	exit 1
fi
cronhub_root="$(curl --silent --show-error -o /dev/null -w '%{http_code}' "http://127.0.0.1:${http_port}/cronhub")"
if [[ "$cronhub_root" != 200 ]]; then
	echo "Expected Webkit SPA shell for /cronhub; got HTTP ${cronhub_root}." >&2
	exit 1
fi

printf 'PASS: Webkit is healthy, CronHub API is protected, and /cronhub plus /cronhub/jobs are served by the integrated Webkit SPA.\n'
printf 'Webkit + CronHub: http://127.0.0.1:%s/cronhub/jobs\n' "$http_port"
