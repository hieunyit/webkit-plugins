#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
project="${COMPOSE_PROJECT_NAME:-cronhub-integration-test}"
state_file="${TMPDIR:-/tmp}/cronhub-compose-test.${project}.webkit-root"

if [[ $# -ne 2 ]]; then
	echo "Usage: $0 <email> <display-name>" >&2
	exit 2
fi
if [[ ! -r "$state_file" ]]; then
	echo 'No kept test stack found. Start it with ./scripts/compose-test.sh --keep.' >&2
	exit 1
fi
# State file: build root, certs dir, public host, HTTPS port (one per line).
mapfile -t state <"$state_file"
webkit_root="${state[0]:-}"
if [[ ! -d "$webkit_root" ]]; then
	echo 'The temporary Webkit build source has been removed. Recreate the kept test stack.' >&2
	exit 1
fi

if [[ -z "${state[1]:-}" || ! -d "${state[1]}" ]]; then
	echo 'Recreate the kept test stack (state from an older compose-test.sh).' >&2
	exit 1
fi
export WEBKIT_TEST_ROOT="$webkit_root"
export CRONHUB_TLS_CERTS="${state[1]:-}"
export WEBKIT_TEST_PUBLIC_HOST="${state[2]:-localhost}"
export WEBKIT_TEST_HTTP_PORT="${state[3]:-28443}"
compose=(docker compose --project-name "$project" --project-directory "$repo_root"
	-f "$repo_root/docker-compose.test.yml" -f "$repo_root/docker-compose.tls.yml")

# The one-line runner install needs the demo's server CA (runners pin it) and public origin. compose-test.sh sets them
# at start; this sets them again so that an older kept stack or a reset setting works too (it is idempotent).
# shellcheck source=lib/install-demo.sh
source "$repo_root/scripts/lib/install-demo.sh"
seed_install_settings compose "${state[1]}/server-ca.crt" "https://${WEBKIT_TEST_PUBLIC_HOST}:${WEBKIT_TEST_HTTP_PORT}"

"${compose[@]}" run --rm webkit create-admin "$1" "$2"
