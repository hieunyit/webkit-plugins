#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
plugin_root="$repo_root/plugins/cronhub"
webkit_repo="${WEBKIT_REPO_URL:-https://github.com/hieunyit/webkit.git}"
# shellcheck source=lib/webkit-ref.sh
source "$repo_root/scripts/lib/webkit-ref.sh"
webkit_resolve_ref "$plugin_root"
webkit_ref="$WEBKIT_RESOLVED_REF"
# shellcheck source=lib/e2e-certs.sh
source "$repo_root/scripts/lib/e2e-certs.sh"
# shellcheck source=lib/install-demo.sh
source "$repo_root/scripts/lib/install-demo.sh"
project="${COMPOSE_PROJECT_NAME:-cronhub-integration-test}"
if [[ -z "${WEBKIT_TEST_HTTPS_PORT:-}" && -n "${WEBKIT_TEST_HTTP_PORT:-}" ]]; then
	echo "Note: WEBKIT_TEST_HTTP_PORT is deprecated; using it as the HTTPS port. Prefer WEBKIT_TEST_HTTPS_PORT." >&2
fi
https_port="${WEBKIT_TEST_HTTPS_PORT:-${WEBKIT_TEST_HTTP_PORT:-28443}}"
bind_addr="${WEBKIT_TEST_BIND:-127.0.0.1}"
public_host="${WEBKIT_TEST_PUBLIC_HOST:-localhost}"
if [[ "$public_host" == *:* || "$public_host" == \[* ]]; then
	echo 'WEBKIT_TEST_PUBLIC_HOST must be a hostname or IPv4 address; IPv6 literals are not supported.' >&2
	exit 1
fi
state_file="${TMPDIR:-/tmp}/cronhub-compose-test.${project}.webkit-root"
keep_stack=0
stack_started=0
if [[ "${1:-}" == "--keep" ]]; then keep_stack=1; fi

tmp_root="$(mktemp -d "${TMPDIR:-/tmp}/cronhub-compose-test.XXXXXX")"
webkit_root="$tmp_root/webkit"
certs_dir="$tmp_root/certs"
export WEBKIT_TEST_ROOT="$webkit_root"
export CRONHUB_TLS_CERTS="$certs_dir"
export WEBKIT_TEST_HTTP_PORT="$https_port"
export WEBKIT_TEST_BIND="$bind_addr"
export WEBKIT_TEST_PUBLIC_HOST="$public_host"
compose_files=(-f "$repo_root/docker-compose.test.yml" -f "$repo_root/docker-compose.tls.yml")
compose=(docker compose --project-name "$project" --project-directory "$repo_root" "${compose_files[@]}")

cleanup() {
	if [[ "$keep_stack" == 1 && "$stack_started" == 1 ]]; then
		# One value per line: build root, certs dir, public host, HTTPS port.
		printf '%s\n%s\n%s\n%s\n' "$webkit_root" "$certs_dir" "$public_host" "$https_port" > "$state_file"
		printf 'Test stack is still running. Stop it with:\n  WEBKIT_TEST_ROOT=%s CRONHUB_TLS_CERTS=%s docker compose --project-name %s --project-directory %s -f %s -f %s down -v && rm -rf %s %s\n' \
			"$webkit_root" "$certs_dir" "$project" "$repo_root" "$repo_root/docker-compose.test.yml" "$repo_root/docker-compose.tls.yml" "$tmp_root" "$state_file"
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
command -v openssl >/dev/null 2>&1 || { echo 'openssl is required.' >&2; exit 1; }
command -v go >/dev/null 2>&1 || { echo 'go is required (it builds the runner packages the demo serves).' >&2; exit 1; }
if [[ "$bind_addr" != 127.0.0.1 ]]; then
	echo "WARNING: binding to ${bind_addr}. This stack uses fixed development keys, an empty database and throwaway certificates; expose it only on a trusted network." >&2
fi

# Throwaway certificates: a server CA that signs the Webkit certificate and the
# machine CA that signs runner client certificates. The server certificate
# also covers WEBKIT_TEST_PUBLIC_HOST so remote runners can verify it.
extra_hosts=()
if [[ "$public_host" != localhost ]]; then extra_hosts=("$public_host"); fi
CRONHUB_CERT_DAYS="${CRONHUB_CERT_DAYS:-30}" e2e_make_certs "$certs_dir" "${extra_hosts[@]}"
server_ca="$certs_dir/server-ca.crt"
base_url="https://${public_host}:${https_port}"
resolve_addr="$bind_addr"
case "$bind_addr" in 0.0.0.0|::|'[::]') resolve_addr=127.0.0.1 ;; esac
curl_tls=(--cacert "$server_ca" --resolve "${public_host}:${https_port}:${resolve_addr}")

# The runner packages are built into a temporary directory and copied into the STAGED plugin, so the demo server can
# serve the one-line install and the worktree's backend/runnerdist stays empty (only .keep).
runnerdist="$tmp_root/runnerdist"
build_runnerdist "$repo_root" "$runnerdist"

# shellcheck source=lib/stage-webkit.sh
source "$repo_root/scripts/lib/stage-webkit.sh"
stage_webkit_host "$plugin_root" "$webkit_repo" "$webkit_ref" "$webkit_root"
stage_runnerdist "$runnerdist" "$webkit_root"

cd "$plugin_root"
"${compose[@]}" up --build -d
stack_started=1

ready=0
for _ in $(seq 1 90); do
	if curl --silent --fail "${curl_tls[@]}" "${base_url}/healthz" >/dev/null; then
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

plugin_status="$(curl --silent --show-error "${curl_tls[@]}" -o "$tmp_root/cronhub-status.json" -w '%{http_code}' "${base_url}/api/v1/cronhub/status")"
if [[ "$plugin_status" != 401 ]]; then
	cat "$tmp_root/cronhub-status.json" >&2 || true
	"${compose[@]}" logs --no-color webkit migrate
	echo "Expected CronHub route to be registered and protected (401); got HTTP ${plugin_status}." >&2
	exit 1
fi
cronhub_page="$(curl --silent --show-error "${curl_tls[@]}" -o "$tmp_root/cronhub-page.html" -w '%{http_code}' "${base_url}/cronhub/jobs")"
if [[ "$cronhub_page" != 200 ]] || ! grep -Eq '<div id="root"|<div id="app"' "$tmp_root/cronhub-page.html"; then
	cat "$tmp_root/cronhub-page.html" >&2 || true
	"${compose[@]}" logs --no-color webkit
	echo "Expected Webkit SPA shell for /cronhub/jobs; got HTTP ${cronhub_page}." >&2
	exit 1
fi
cronhub_root="$(curl --silent --show-error "${curl_tls[@]}" -o /dev/null -w '%{http_code}' "${base_url}/cronhub")"
if [[ "$cronhub_root" != 200 ]]; then
	echo "Expected Webkit SPA shell for /cronhub; got HTTP ${cronhub_root}." >&2
	exit 1
fi

# One-line install: point the plugin at this demo (the server CA, which runners pin, and the public origin), then check
# that the three public routes serve what the command relies on.
seed_install_settings compose "$server_ca" "$base_url"
install_ok=0
for _ in $(seq 1 30); do
	if curl --silent --fail "${curl_tls[@]}" "${base_url}/api/v1/cronhub/install/ca.pem" -o "$tmp_root/ca.pem" 2>/dev/null; then install_ok=1; break; fi
	sleep 1
done
if [[ "$install_ok" != 1 ]]; then
	echo 'The install routes did not serve ca.pem (the runner packages or the settings are missing).' >&2
	"${compose[@]}" logs --no-color webkit >&2
	exit 1
fi
ca_pin="$(openssl x509 -in "$server_ca" -noout -fingerprint -sha256 | cut -d= -f2 | tr -d ':' | tr 'A-F' 'a-f')"
# The check the pasted command runs inline: the served file hashes to the fingerprint of the server CA.
served_pin="$(sed '/^-----/d' "$tmp_root/ca.pem" | base64 -d | sha256sum | cut -c1-64)"
if [[ "$served_pin" != "$ca_pin" ]]; then
	echo "ca.pem fingerprint ${served_pin} is not the server CA's ${ca_pin}." >&2
	exit 1
fi
curl --silent --show-error --fail "${curl_tls[@]}" "${base_url}/api/v1/cronhub/install.sh" -o "$tmp_root/install.sh"
if grep -q '@[A-Z0-9_]*@' "$tmp_root/install.sh" || ! grep -q '^main "\$@"$' "$tmp_root/install.sh"; then
	echo 'install.sh still has a placeholder or is truncated.' >&2
	exit 1
fi
deb_sha="$(sed -n 's/^sha_deb_amd64="\([0-9a-f]\{64\}\)"$/\1/p' "$tmp_root/install.sh")"
deb_name="$(cd "$runnerdist" && ls webkit-runner_*_amd64.deb | head -1)"
curl --silent --show-error --fail "${curl_tls[@]}" "${base_url}/api/v1/cronhub/install/packages/${deb_name}" -o "$tmp_root/pkg.deb"
if [[ -z "$deb_sha" || "$(sha256sum "$tmp_root/pkg.deb" | cut -c1-64)" != "$deb_sha" ]]; then
	echo 'The served package does not match the hash rendered into install.sh.' >&2
	exit 1
fi

printf 'PASS: Webkit is healthy, CronHub API is protected, /cronhub plus /cronhub/jobs are served by the integrated Webkit SPA, and the one-line install routes serve the CA, install.sh and the packages.\n'
printf 'Webkit + CronHub: %s/cronhub/jobs\n' "$base_url"
printf 'Server CA (trust it in the browser or pass it to runners as ca_file): %s\n' "$server_ca"
printf 'Server CA SHA-256: %s\n' "$(openssl x509 -in "$server_ca" -noout -fingerprint -sha256 | cut -d= -f2)"
printf 'Webkit runs with a machine CA configured, so runner enrollment is available.\n'
cat <<MSG

Register a runner and install it with one command (this demo serves the runner packages itself):
  1. With --keep, create an admin:  ./scripts/create-test-admin.sh you@example.test "Your Name"
     and open the invitation URL it prints.
  2. Open ${base_url}/cronhub/runners, pick a workspace, press "Register runner", give it a name and an environment.
  3. Copy the install command from the dialog (it is pinned to the demo CA, SHA-256 ${ca_pin})
     and paste it into a root shell on a supported Linux host with systemd (Ubuntu, Debian, Rocky)
     that can reach ${base_url} (set WEBKIT_TEST_PUBLIC_HOST and WEBKIT_TEST_BIND for a remote host; the
     certificate covers that host name).
The token in the command is valid for 10 minutes and works once; use Re-enroll for a new one.
MSG
