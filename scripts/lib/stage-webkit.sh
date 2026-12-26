#!/usr/bin/env bash
# Shared staging for the Compose harnesses (compose-test.sh, e2e.sh): fetch
# Webkit at the ref pinned by plugins/cronhub/go.mod, copy only the plugin
# source into the temporary checkout and run the platform plugin sync. The
# plugin stays in its own repository; only the staged copy is rewritten.
#
# stage_webkit_host <plugin_root> <webkit_repo_url> <webkit_ref> <webkit_root>
stage_webkit_host() {
	local plugin_root="$1" webkit_repo="$2" webkit_ref="$3" webkit_root="$4"
	webkit_fetch "$webkit_repo" "$webkit_ref" "$webkit_root"
	# In CI every base image of the staged Webkit Dockerfile must be in the image cache list (scripts/ci/docker-images.txt).
	if [[ -n "${GITHUB_ACTIONS:-}" ]]; then
		"$(cd "$(dirname "${BASH_SOURCE[0]}")/../ci" && pwd)/docker-images.sh" verify "$webkit_root/deploy/Dockerfile"
	fi
	mkdir -p "$webkit_root/plugins/cronhub"
	tar -C "$plugin_root" \
		--exclude=.git --exclude=frontend/node_modules --exclude=frontend/dist \
		--exclude=frontend/test-results --exclude=frontend/test-results.previous \
		--exclude=frontend/playwright-report --exclude=e2e --exclude=cmd/cronhub-loadgen --exclude=docs/load/results \
		-cf - . | tar -C "$webkit_root/plugins/cronhub" -xf -
	rm -f "$webkit_root/plugins/cronhub/go.mod" "$webkit_root/plugins/cronhub/go.sum"

	# This temporary checkout is the host build workspace. Keep plugin source in
	# its own repo; rewrite only the staged copy to Webkit's in-tree module path.
	sed -i \
		-e 's#github.com/hieunyit/plugins/cronhub/backend#github.com/hieunyit/webkit/plugins/cronhub/backend#' \
		-e 's/default_enabled: false/default_enabled: true/' \
		"$webkit_root/plugins/cronhub/plugin.yaml"
	find "$webkit_root/plugins/cronhub" -type f -name '*.go' -exec \
		sed -i 's#github.com/hieunyit/plugins/cronhub#github.com/hieunyit/webkit/plugins/cronhub#g' {} +

	if command -v npm >/dev/null 2>&1 && command -v node >/dev/null 2>&1; then
		(
			cd "$webkit_root"
			npm ci --prefix web
			node tools/webkit-plugin/bin/webkit-plugin.mjs sync
			npm install --prefix web --package-lock-only --ignore-scripts
		)
	else
		docker run --rm -v "$webkit_root:/src" -w /src node:24-alpine sh -eu -c '
			npm ci --prefix web
			node tools/webkit-plugin/bin/webkit-plugin.mjs sync
			npm install --prefix web --package-lock-only --ignore-scripts
		'
	fi
}
