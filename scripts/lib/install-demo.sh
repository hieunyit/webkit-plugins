# shellcheck shell=bash
# Shared by the Compose harnesses (compose-test.sh, create-test-admin.sh, e2e.sh): the runner packages that the CronHub
# server serves for the one-line install (docs/architecture/runner-oneline-install.md, sections 3 and 4).

# build_runnerdist <repo_root> <out_dir>
# Builds the four packages, install.sh and SHA256SUMS into <out_dir>, a temporary directory: the worktree's
# backend/runnerdist keeps only its .keep. The package version is the plugin's own: the server checks it against
# plugin.yaml's `version` and serves nothing (available=false) when they differ. Follow with stage_runnerdist.
build_runnerdist() {
	local repo_root="$1" out="$2" version
	command -v go >/dev/null 2>&1 || { echo 'go is required to build the runner packages.' >&2; return 1; }
	version="$(sed -n 's/^version: "\([0-9][0-9.]*\)".*/\1/p' "$repo_root/plugins/cronhub/plugin.yaml" | head -1)"
	[[ -n "$version" ]] || { echo 'Cannot read the plugin version from plugin.yaml.' >&2; return 1; }
	mkdir -p "$out"
	"$repo_root/scripts/build-runner-packages.sh" "$version" "$out" >&2
}

# stage_runnerdist <out_dir> <webkit_root>
# Copies the built packages into the STAGED plugin (run it after stage_webkit_host), where the plugin embeds them.
stage_runnerdist() {
	local out="$1" webkit_root="$2"
	mkdir -p "$webkit_root/plugins/cronhub/backend/runnerdist"
	local dest="$webkit_root/plugins/cronhub/backend/runnerdist" f
	rm -f -- "$dest"/webkit-runner* "$dest/install.sh" "$dest/SHA256SUMS"
	# Only this build's files: an older build left in the folder must not be embedded.
	for f in "$out"/*; do
		case "${f##*/}" in
		webkit-runner_*.deb | webkit-runner-*.rpm | install.sh | SHA256SUMS) ;;
		*) continue ;;
		esac
		cp "$f" "$dest/"
	done
}

# seed_install_settings <compose-array-name> <server-ca-file> <origin>
# Sets cronhub.install_ca_pem and cronhub.install_origin in the DEMO database, and bumps the settings version so that a
# running server sees them. The supported way is PATCH /plugins/cronhub/settings, but that needs an elevated, MFA-backed
# session, which a script that only creates an invitation does not have. This writes the same two rows the PATCH would
# (validated values, fixed by the harness) into the disposable demo database only.
seed_install_settings() {
	local -n _compose="$1"
	local ca_file="$2" origin="$3" pem
	pem="$(cat "$ca_file")"
	"${_compose[@]}" exec -T db psql -U webkit -d webkit -v ON_ERROR_STOP=1 -q \
		-v pem="$pem" -v origin="$origin" >/dev/null <<'SQL'
INSERT INTO core.system_settings (key, value) VALUES ('cronhub.install_ca_pem', to_jsonb(:'pem'::text)), ('cronhub.install_origin', to_jsonb(:'origin'::text))
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();
UPDATE core.system_settings_meta SET version = version + 1, updated_at = now();
SQL
}
