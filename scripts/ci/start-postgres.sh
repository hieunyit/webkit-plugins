#!/usr/bin/env bash
# Starts the CI PostgreSQL container from the image cache (replaces `services: postgres`, which Actions pulls
# before any step and so cannot use the cache). Same image, credentials, port and pg_isready health check as the
# former service container; the image ref comes from scripts/ci/docker-images.txt (group postgres).
#
#   start-postgres.sh [container-name]     (default name: ci-postgres)
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
name="${1:-ci-postgres}"
wait_seconds="${CI_POSTGRES_WAIT:-120}"
ref="$(awk '$1 == "postgres" { print $2; exit }' "${CI_IMAGES_LIST:-$script_dir/docker-images.txt}")"
[[ -n "$ref" ]] || { echo '::error::no postgres image in docker-images.txt' >&2; exit 1; }

docker run -d --name "$name" \
	-e POSTGRES_USER=webkit -e POSTGRES_PASSWORD=webkit -e POSTGRES_DB=webkit \
	-p 5432:5432 \
	--health-cmd pg_isready --health-interval 2s --health-timeout 5s --health-retries 30 \
	"$ref" >/dev/null

for _ in $(seq 1 "$wait_seconds"); do
	status="$(docker inspect --format '{{.State.Health.Status}}' "$name")"
	if [[ "$status" == healthy ]]; then
		echo "postgres container $name is healthy"
		exit 0
	fi
	if [[ "$(docker inspect --format '{{.State.Running}}' "$name")" != true ]]; then break; fi
	sleep 1
done
echo "::error::postgres container $name did not become healthy within ${wait_seconds}s (status: ${status:-unknown})" >&2
docker logs "$name" >&2 || true
exit 1
