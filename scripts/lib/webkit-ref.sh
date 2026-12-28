#!/usr/bin/env bash
# Shared helpers that pin the Webkit checkout used by the CronHub harnesses to
# the commit recorded in plugins/cronhub/go.mod (unless WEBKIT_REF is set).
# Sourced by test-webkit-host.sh, compose-test.sh, e2e.sh and load.sh.

WEBKIT_MODULE="github.com/hieunyit/webkit"

# webkit_ref_from_go_mod <plugin_root>
# Prints the ref pinned for WEBKIT_MODULE in <plugin_root>/go.mod: the trailing
# 12-hex commit for a pseudo-version, or the tag for a release version.
# Pseudo-versions come as vX.0.0-<time>-<sha> (no earlier tag) and, once a tag
# exists, as vX.Y.Z-0.<time>-<sha> or vX.Y.Z-rc1.0.<time>-<sha>.
webkit_ref_from_go_mod() {
	local gomod="$1/go.mod" version ref
	if [[ ! -f "$gomod" ]]; then
		echo "webkit-ref: go.mod not found at $gomod" >&2
		return 1
	fi
	if grep -F "$WEBKIT_MODULE" "$gomod" | grep -F -- '=>' >/dev/null; then
		echo "webkit-ref: $gomod has a replace directive for $WEBKIT_MODULE; the Webkit harness would silently ignore it. Remove it, or set WEBKIT_REF explicitly." >&2
		return 1
	fi
	version="$(awk -v m="$WEBKIT_MODULE" '
		$1 == m { print $2; exit }
		$1 == "require" && $2 == m { print $3; exit }
	' "$gomod")"
	if [[ -z "$version" ]]; then
		echo "webkit-ref: $WEBKIT_MODULE is not required in $gomod" >&2
		return 1
	fi
	if [[ "$version" =~ [-.][0-9]{14}-([0-9a-f]{12})(\+incompatible)?$ ]]; then
		ref="${BASH_REMATCH[1]}"
	elif [[ "$version" =~ ^(v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?)(\+incompatible)?$ ]]; then
		ref="${BASH_REMATCH[1]}"
	else
		echo "webkit-ref: cannot derive a Webkit ref from version '$version' in $gomod" >&2
		return 1
	fi
	printf '%s\n' "$ref"
}

# webkit_resolve_ref <plugin_root>
# Sets WEBKIT_RESOLVED_REF and WEBKIT_RESOLVED_SOURCE and prints them.
# WEBKIT_REF, when set, overrides the go.mod pin.
webkit_resolve_ref() {
	if [[ -n "${WEBKIT_REF:-}" ]]; then
		WEBKIT_RESOLVED_REF="$WEBKIT_REF"
		WEBKIT_RESOLVED_SOURCE="WEBKIT_REF override"
	else
		WEBKIT_RESOLVED_REF="$(webkit_ref_from_go_mod "$1")" || return 1
		WEBKIT_RESOLVED_SOURCE="$1/go.mod"
	fi
	echo "Webkit ref: $WEBKIT_RESOLVED_REF (source: $WEBKIT_RESOLVED_SOURCE)"
}

# webkit_fetch <repo_url> <ref> <dir>
# Shallow-fetches a branch, tag, or commit SHA into a new checkout at <dir>.
# (git clone --branch does not accept SHAs.)
webkit_fetch() {
	local repo="$1" ref="$2" dir="$3" full repo_path
	git init -q "$dir"
	git -C "$dir" remote add origin "$repo"
	if ! git -C "$dir" fetch -q --depth 1 origin "$ref" 2>/dev/null; then
		# GitHub refuses fetch-by-abbreviated-SHA; expand a short hex ref via the API.
		repo_path="${repo#https://github.com/}"
		repo_path="${repo_path%.git}"
		if [[ "$ref" =~ ^[0-9a-f]{7,39}$ && "$repo" == https://github.com/* ]]; then
			local auth=()
			[[ -n "${GITHUB_TOKEN:-}" ]] && auth=(-H "Authorization: Bearer $GITHUB_TOKEN")
			full="$(curl -fsSL -H 'Accept: application/vnd.github+json' "${auth[@]}" \
				"https://api.github.com/repos/${repo_path}/commits/${ref}" 2>/dev/null |
				sed -n 's/^  "sha": "\([0-9a-f]\{40\}\)".*/\1/p' | head -1 || true)"
		fi
		if [[ -z "${full:-}" ]] || ! git -C "$dir" fetch -q --depth 1 origin "$full"; then
			echo "webkit-ref: cannot fetch '$ref' from $repo" >&2
			return 1
		fi
	fi
	git -C "$dir" checkout -q FETCH_HEAD
	echo "Webkit commit: $(git -C "$dir" rev-parse HEAD)"
}
