#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
plugin_root="$repo_root/plugins/cronhub"
webkit_repo="${WEBKIT_REPO_URL:-https://github.com/hieunyit/webkit.git}"
# shellcheck source=lib/webkit-ref.sh
source "$repo_root/scripts/lib/webkit-ref.sh"
webkit_resolve_ref "$plugin_root"
webkit_ref="$WEBKIT_RESOLVED_REF"
tmp_root="$(mktemp -d "${TMPDIR:-/tmp}/cronhub-webkit-test.XXXXXX")"
cleanup() { rm -rf "$tmp_root"; }
trap cleanup EXIT

webkit_fetch "$webkit_repo" "$webkit_ref" "$tmp_root/webkit"
webkit_root="$tmp_root/webkit"

mkdir -p "$webkit_root/plugins/cronhub"
tar -C "$plugin_root" \
	--exclude=.git --exclude=frontend/node_modules --exclude=frontend/dist \
	--exclude=frontend/test-results --exclude=frontend/test-results.previous \
	--exclude=frontend/playwright-report --exclude=e2e \
	-cf - . | tar -C "$webkit_root/plugins/cronhub" -xf -
rm -f "$webkit_root/plugins/cronhub/go.mod" "$webkit_root/plugins/cronhub/go.sum"

# The platform generator requires an in-tree package path. The integration copy
# is temporary; the published plugin manifest continues to use its standalone
# module path.
sed -i \
  -e 's#github.com/hieunyit/plugins/cronhub/backend#github.com/hieunyit/webkit/plugins/cronhub/backend#' \
  "$webkit_root/plugins/cronhub/plugin.yaml"
if ! grep -q '^frontend:' "$webkit_root/plugins/cronhub/plugin.yaml"; then
	cat >> "$webkit_root/plugins/cronhub/plugin.yaml" <<'EOF'
frontend:
  entry: frontend/index.ts
EOF
fi
cat > "$webkit_root/plugins/cronhub/frontend/index.ts" <<'EOF'
export { default } from './src/index';
EOF

cd "$webkit_root"
export GOFLAGS="${GOFLAGS:+$GOFLAGS }-buildvcs=false"
npm ci --prefix web
node tools/webkit-plugin/bin/webkit-plugin.mjs sync
npm install --prefix web --package-lock-only --ignore-scripts
npm install --prefix web --ignore-scripts --no-audit --no-fund
npm run lint --prefix web
npm run typecheck --prefix web
npm run build --prefix web
npm run check:i18n --prefix web
npm run check:budget --prefix web
# Plugin frontend unit tests: Webkit's vitest config includes every plugin workspace registered by `sync`.
npm test --prefix web -- cronhub

# The current in-repository generator insists on a package path below
# plugins/<id>. For this external-repository test, keep its generated registry
# pointed at the actual Go module and drop the temporary source copy so Go uses
# the module's own internal-package boundaries.
sed -i \
  's#github.com/hieunyit/webkit/plugins/cronhub/backend#github.com/hieunyit/plugins/cronhub/backend#' \
  cmd/server/plugins_gen.go
rm -rf plugins/cronhub/backend
rm -f plugins/cronhub/manifest.go plugins/cronhub/openapi.go

if command -v go >/dev/null 2>&1; then
	go mod edit -require=github.com/hieunyit/plugins/cronhub@v0.2.0
	go mod edit -replace=github.com/hieunyit/plugins/cronhub="$plugin_root"
	go mod tidy
	go test -vet=off -p 1 ./cmd/server
	go test -vet=off -p 1 github.com/hieunyit/plugins/cronhub/backend/...
	go build -o "$tmp_root/webkit-server" ./cmd/server
elif command -v docker >/dev/null 2>&1; then
	docker run --rm \
		-v "$webkit_root:/src" -v "$plugin_root:/plugin:ro" \
		-v cronhub-go-mod:/go/pkg/mod -v cronhub-go-build:/root/.cache/go-build -w /src \
		-e GOFLAGS=-buildvcs=false \
		golang:1.26 sh -eu -c '
			go mod edit -require=github.com/hieunyit/plugins/cronhub@v0.2.0
			go mod edit -replace=github.com/hieunyit/plugins/cronhub=/plugin
			go mod tidy
			go test -vet=off -p 1 ./cmd/server
			go test -vet=off -p 1 github.com/hieunyit/plugins/cronhub/backend/...
			go build -o /tmp/webkit-server ./cmd/server
		'
else
	echo 'Go 1.26 or Docker is required to test the Webkit host.' >&2
	exit 1
fi

printf 'CronHub host build passed against Webkit %s\n' "$webkit_ref"
