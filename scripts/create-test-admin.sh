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
webkit_root="$(<"$state_file")"
if [[ ! -d "$webkit_root" ]]; then
	echo 'The temporary Webkit build source has been removed. Recreate the kept test stack.' >&2
	exit 1
fi

WEBKIT_TEST_ROOT="$webkit_root" docker compose \
	--project-name "$project" \
	--project-directory "$repo_root" \
	-f "$repo_root/docker-compose.test.yml" \
	run --rm webkit create-admin "$1" "$2"
