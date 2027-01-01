#!/usr/bin/env bash
# CI Docker image cache. Public registries rate-limit anonymous pulls (HTTP 429 from public.ecr.aws), so jobs
# restore the images listed in scripts/ci/docker-images.txt from an actions/cache `docker save` tarball and only
# pull (with bounded retries) on a cache miss.
#
#   docker-images.sh key <groups>       print the cache key (stdout)
#   docker-images.sh prepare <groups>   enable the containerd image store, load the tarball or pull, verify
#   docker-images.sh verify [files...]  fail when a Dockerfile/compose file uses a ref missing from the list
#
# Why the containerd image store: with the classic overlay2 store `docker load` drops the manifest digest, so
# BuildKit resolves `FROM repo:tag@sha256:...` against the registry even though the layers are present
# (verified: build fails offline). With the containerd store the loaded index keeps its digest and, once tagged
# repo:tag, the digest-pinned FROM is satisfied locally with no registry request (verified offline).
#
# Environment: CI_IMAGES_TARBALL (default $RUNNER_TEMP/docker-images.tar), CI_IMAGES_MAX_WAIT (seconds spent
# pulling in total, default 600), CI_IMAGES_ATTEMPTS (per ref, default 6), CI_IMAGES_PROBE (1 = after a hit prove
# that BuildKit needs no registry by black-holing the registry hosts; default 1 on GitHub Actions, else 0),
# CI_IMAGES_ENABLE_CONTAINERD (1 = reconfigure the daemon when needed; default 1 on GitHub Actions, else 0),
# CI_IMAGES_LIST (list file). Writes cache_key, tarball and dirty to $GITHUB_OUTPUT when set.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/../.." && pwd)"
list_file="${CI_IMAGES_LIST:-$script_dir/docker-images.txt}"
tarball="${CI_IMAGES_TARBALL:-${RUNNER_TEMP:-/tmp}/docker-images.tar}"
max_wait="${CI_IMAGES_MAX_WAIT:-600}"
attempts="${CI_IMAGES_ATTEMPTS:-6}"
on_ci="${GITHUB_ACTIONS:-}"
probe="${CI_IMAGES_PROBE:-${on_ci:+1}}"
enable_containerd="${CI_IMAGES_ENABLE_CONTAINERD:-${on_ci:+1}}"
cache_version=v1

err() { if [[ -n "$on_ci" ]]; then echo "::error::$*" >&2; else echo "error: $*" >&2; fi; }
out() { [[ -n "${GITHUB_OUTPUT:-}" ]] && printf '%s=%s\n' "$1" "$2" >> "$GITHUB_OUTPUT"; return 0; }

# refs_for_groups <groups...>: refs of the given groups, in file order.
refs_for_groups() {
	local g
	[[ $# -gt 0 ]] || { err 'no groups given'; return 1; }
	for g in "$@"; do
		awk -v g="$g" '$1 !~ /^#/ && NF >= 2 && $1 == g { print $2; found = 1 } END { exit !found }' "$list_file" ||
			{ err "group '$g' has no images in $list_file"; return 1; }
	done
}

# tag_name <ref>: the repo:tag spelling (digest removed) used to name the image locally.
tag_name() { printf '%s\n' "${1%%@*}"; }

cmd_key() {
	local refs hash
	refs="$(refs_for_groups "$@")" || return 1
	hash="$(printf '%s\n' "$refs" | sha256sum | cut -c1-16)"
	# Month stamp: tag-only refs (postgres:16, ...) are re-pulled once a month so a moved tag is picked up.
	local key
	key="docker-images-$cache_version-$(printf '%s' "$*" | tr ' ' '+')-$(date -u +%Y-%m)-$hash"
	out cache_key "$key"
	out tarball "$tarball"
	printf '%s\n' "$key"
}

# ---------------------------------------------------------------- verify

# refs_in_file <file>: image refs a Dockerfile (FROM), compose file (image:) or script (`run_suite <ref>`) pulls. Skips scratch, stage names,
# variables and locally built `*:local` images.
refs_in_file() {
	local f="$1"
	case "$(basename "$f")" in
		Dockerfile*|*.Dockerfile)
			sed -n '1,/^[^#]/{s/^#[[:space:]]*syntax[[:space:]]*=[[:space:]]*\([^[:space:]]*\).*/\1/p}' "$f"
			awk '
				toupper($1) == "FROM" {
					i = 2
					while ($i ~ /^--/) i++
					ref = $i
					if (ref != "scratch" && ref !~ /\$/ && !(ref in stages)) print ref
					for (j = i + 1; j <= NF; j++) if (toupper($j) == "AS") stages[$(j + 1)] = 1
				}' "$f" ;;
		*.yml|*.yaml)
			sed -n 's/^[[:space:]]*image:[[:space:]]*\([^[:space:]#]*\).*/\1/p' "$f" |
				sed -e "s/^[\"']//" -e "s/[\"']$//" | grep -v -e '\$' -e ':local$' || true ;;
		*.sh)
			sed -n 's/.*run_suite \([^[:space:]"$]*:[^[:space:]"$]*\) .*/\1/p' "$f" ;;
	esac
}

cmd_verify() {
	local files=("$@") f ref bad=0 listed
	if [[ ${#files[@]} -eq 0 ]]; then
		files=("$repo_root/docker-compose.test.yml" "$repo_root/docker-compose.tls.yml" "$repo_root/docker-compose.e2e.yml" "$repo_root/docker-compose.install-e2e.yml"
			"$repo_root/plugins/cronhub/cmd/webkit-runner/Dockerfile" "$repo_root/.github/workflows/test.yml"
			"$repo_root/scripts/test-runner-packages.sh" "$repo_root/scripts/lib/runner-packages/systemd.Dockerfile"
			"$repo_root/scripts/lib/runner-packages/systemd-rocky.Dockerfile")
	fi
	listed="$(awk '$1 !~ /^#/ && NF >= 2 { print $2 }' "$list_file")"
	for f in "${files[@]}"; do
		[[ -f "$f" ]] || { err "verify: $f not found"; bad=1; continue; }
		local refs
		if [[ "$f" == *.github/workflows/* ]]; then
			refs="$(sed -n 's/^[[:space:]]*image:[[:space:]]*\([^[:space:]#]*\).*/\1/p' "$f")"
			if [[ -n "$refs" ]]; then
				err "$f declares service containers ($refs); they are pulled before any step and bypass the image cache"
				bad=1
			fi
			continue
		fi
		refs="$(refs_in_file "$f")"
		while IFS= read -r ref; do
			[[ -n "$ref" ]] || continue
			if ! grep -Fxq -- "$ref" <<<"$listed"; then
				err "$f uses image '$ref' which is not listed in $list_file; add it (group per job) so the CI image cache covers it"
				bad=1
			fi
		done <<<"$refs"
	done
	[[ "$bad" == 0 ]] && echo "docker-images: all checked files use only listed images"
	return "$bad"
}

# ---------------------------------------------------------------- prepare

sudo_cmd() { if [[ "$(id -u)" == 0 ]]; then "$@"; else sudo -n "$@"; fi; }

store_is_containerd() {
	[[ "$(docker info --format '{{ .DriverStatus }}' 2>/dev/null)" == *io.containerd.snapshotter* ]]
}

ensure_containerd_store() {
	if store_is_containerd; then echo 'docker image store: containerd (already)'; return 0; fi
	if [[ "$enable_containerd" != 1 ]]; then
		err 'the Docker daemon uses the classic image store; digest-pinned FROM would still contact the registry. Enable the containerd image store (features.containerd-snapshotter) or set CI_IMAGES_ENABLE_CONTAINERD=1 on a disposable CI runner.'
		return 1
	fi
	echo 'docker image store: classic; enabling the containerd image store'
	local cfg=/etc/docker/daemon.json tmp
	tmp="$(mktemp)"
	if sudo_cmd test -s "$cfg"; then
		sudo_cmd cat "$cfg" > "$tmp.in" || { err "cannot read $cfg"; return 1; }
		jq '.features = ((.features // {}) + {"containerd-snapshotter": true})' "$tmp.in" > "$tmp" ||
			{ err "cannot merge $cfg"; return 1; }
		rm -f "$tmp.in"
	else
		echo '{"features":{"containerd-snapshotter":true}}' > "$tmp"
	fi
	if ! { [[ -s "$tmp" ]] && jq -e '.features["containerd-snapshotter"] == true' "$tmp" >/dev/null; }; then
		err "merged $cfg is empty or invalid; not installing it"
		return 1
	fi
	sudo_cmd install -m 0644 "$tmp" "$cfg" || { err "cannot install $cfg"; return 1; }
	rm -f "$tmp"
	sudo_cmd systemctl restart docker || { err 'cannot restart docker'; return 1; }
	for _ in $(seq 1 60); do docker info >/dev/null 2>&1 && break; sleep 1; done
	store_is_containerd || { err 'containerd image store did not become active after restarting Docker'; return 1; }
}

have_ref() {
	# Digest-pinned refs must resolve with their digest; tag-only refs by name.
	docker image inspect "$1" >/dev/null 2>&1
}

pull_with_retry() {
	local ref="$1" n delay=5 elapsed
	for n in $(seq 1 "$attempts"); do
		echo "docker pull $ref (attempt $n/$attempts)"
		if docker pull --quiet "$ref" >/dev/null; then return 0; fi
		elapsed=$((SECONDS - pull_started))
		if [[ "$n" == "$attempts" || $((elapsed + delay)) -gt "$max_wait" ]]; then
			err "could not pull $ref after $n attempts / ${elapsed}s (limit ${max_wait}s); the registry is rate limiting or unavailable"
			return 1
		fi
		echo "pull failed; retrying in ${delay}s"
		sleep "$delay"
		delay=$((delay * 2 > 60 ? 60 : delay * 2))
	done
}

# probe_offline <ref...>: prove BuildKit can build FROM each ref without the registry, by
# black-holing the registry hosts in /etc/hosts (dockerd resolves through it) while building a probe image.
probe_offline() {
	local refs=("$@") hosts=() ref host dir hosts_bak rc=0
	local syntax_ref="${CI_IMAGES_SYNTAX:-docker/dockerfile:1.7}"
	for ref in "${refs[@]}"; do
		host="${ref%%/*}"
		[[ "$host" == *.* ]] || host=registry-1.docker.io
		hosts+=("$host")
	done
	[[ ${#refs[@]} -gt 0 ]] || return 0
	# Docker Hub tags also resolve through these hosts.
	hosts+=(registry-1.docker.io auth.docker.io index.docker.io)
	dir="$(mktemp -d)"
	hosts_bak="$dir/hosts.bak"
	cp /etc/hosts "$hosts_bak"
	# Restore /etc/hosts however this function (or the script) ends.
	# shellcheck disable=SC2064
	trap "sudo_cmd cp '$hosts_bak' /etc/hosts; rm -rf '$dir'; trap - RETURN EXIT INT TERM" RETURN EXIT INT TERM
	local h
	for h in $(printf '%s\n' "${hosts[@]}" | sort -u); do
		echo "127.0.0.1 $h" | sudo_cmd tee -a /etc/hosts >/dev/null
	done
	# Use Webkit's syntax directive only when its dockerfile frontend is among the images this job loaded, so the
	# cached frontend is proven used offline; a job without it (postgres only) probes plain FROM.
	local syntax_line=''
	for ref in "${refs[@]}"; do
		if [[ "$ref" == "$syntax_ref" ]]; then syntax_line="# syntax=$syntax_ref"$'\n'; fi
	done
	for ref in "${refs[@]}"; do
		printf '%sFROM %s\n' "$syntax_line" "$ref" > "$dir/Dockerfile"
		if ! docker build --quiet --no-cache -f "$dir/Dockerfile" "$dir" >/dev/null 2>"$dir/err"; then
			err "offline probe failed for $ref: BuildKit still needs the registry"
			cat "$dir/err" >&2
			rc=1
			break
		fi
		echo "offline probe ok: FROM $ref built with the registry black-holed"
	done
	return "$rc"
}

cmd_prepare() {
	local refs ref names=() missing=() dirty=0
	cmd_verify
	refs="$(refs_for_groups "$@")" || return 1
	command -v docker >/dev/null || { err 'docker is required'; return 1; }
	ensure_containerd_store || return 1

	if [[ -s "$tarball" ]]; then
		echo "cache: loading $tarball ($(du -h "$tarball" | cut -f1))"
		docker load --quiet -i "$tarball" >/dev/null
	else
		echo "cache: no tarball at $tarball (miss)"
	fi

	while IFS= read -r ref; do
		have_ref "$ref" || missing+=("$ref")
	done <<<"$refs"

	if [[ ${#missing[@]} -gt 0 ]]; then
		dirty=1
		pull_started=$SECONDS
		echo "cache: ${#missing[@]} image(s) must be pulled from the registry"
		for ref in "${missing[@]}"; do
			pull_with_retry "$ref" || return 1
			[[ "$ref" == *@sha256:* ]] && docker tag "$ref" "$(tag_name "$ref")"
		done
	else
		echo 'cache: all images present locally; 0 registry pulls'
	fi

	while IFS= read -r ref; do
		have_ref "$ref" || { err "$ref is not available locally after prepare"; return 1; }
		names+=("$(tag_name "$ref")")
	done <<<"$refs"

	if [[ "$dirty" == 1 ]]; then
		mkdir -p "$(dirname "$tarball")"
		docker save -o "$tarball" "${names[@]}"
		echo "cache: saved $tarball ($(du -h "$tarball" | cut -f1))"
	elif [[ "$probe" == 1 ]]; then
		mapfile -t probe_refs <<<"$refs"
		probe_offline "${probe_refs[@]}"
	fi
	out dirty "$dirty"
	out tarball "$tarball"
}

case "${1:-}" in
	key) shift; cmd_key "$@" ;;
	prepare) shift; cmd_prepare "$@" ;;
	verify) shift; cmd_verify "$@" ;;
	*) echo "Usage: $0 key|prepare <groups...> | verify [files...]" >&2; exit 2 ;;
esac
