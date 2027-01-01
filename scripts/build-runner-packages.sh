#!/usr/bin/env bash
# Build the webkit-runner deb and rpm (amd64 and arm64), copy the installer template next to them, and write SHA256SUMS
# over all of it. Nothing is signed or published.
#
#   scripts/build-runner-packages.sh VERSION [OUTPUT_DIR]
#
# VERSION is the package version, X.Y.Z with an optional ~suffix (0.7.0, 0.7.0~rc1). The binary itself carries no version
# string. SOURCE_DATE_EPOCH sets every timestamp in the packages (default: the time of the checked-out commit), so that
# a clean checkout of the same commit, with the same version and Go toolchain, gives the same bytes (Go records in the
# binary whether the tree was modified). OUTPUT_DIR defaults to dist/runner.
# Needs: go, and network access to the Go module proxy for the pinned nfpm.
set -euo pipefail

NFPM_VERSION=v2.46.0

if [ $# -lt 1 ] || [ $# -gt 2 ]; then
  echo "usage: $0 VERSION [OUTPUT_DIR]" >&2
  exit 2
fi
version=$1
if ! [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(~[a-z0-9.]+)?$ ]]; then
  echo "$0: VERSION must be X.Y.Z or X.Y.Z~suffix, not '$version'" >&2
  exit 2
fi
root=$(cd "$(dirname "$0")/.." && pwd)
plugin=$root/plugins/cronhub
mkdir -p "${2:-$root/dist/runner}"
out=$(cd "${2:-$root/dist/runner}" && pwd)
if [ -z "${SOURCE_DATE_EPOCH:-}" ]; then
  SOURCE_DATE_EPOCH=$(git -C "$root" log -1 --format=%ct)
fi
# The oldest CPU level of each architecture, whatever the builder's environment or `go env -w` says: a binary built for a
# newer one dies at start on an older host.
export SOURCE_DATE_EPOCH GOWORK=off GOAMD64=v1 GOARM64=v8.0
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT

GOBIN=$work/tools go install "github.com/goreleaser/nfpm/v2/cmd/nfpm@$NFPM_VERSION"

mkdir "$work/out"
for arch in amd64 arm64; do
  (cd "$plugin" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch GOFLAGS='' go build -trimpath -o "$work/$arch/webkit-runner" ./cmd/webkit-runner)
  for format in deb rpm; do
    (cd "$plugin/cmd/webkit-runner" && PKG_VERSION=$version PKG_ARCH=$arch PKG_BINARY=$work/$arch/webkit-runner \
      "$work/tools/nfpm" package --config packaging/nfpm.yaml --packager "$format" --target "$work/out/")
  done
done
# The installer template travels with the packages: the server renders it with the package hashes (backend/install.go)
# and checks every file against SHA256SUMS. Pass plugins/cronhub/backend/runnerdist as OUTPUT_DIR to embed them.
cp "$plugin/cmd/webkit-runner/packaging/install.sh" "$work/out/install.sh"
(cd "$work/out" && sha256sum -- install.sh *.deb *.rpm > SHA256SUMS)
# A build into a directory that an earlier build filled (plugins/cronhub/backend/runnerdist) must not keep the old
# packages: the server refuses a runnerdist with a file it does not list.
rm -f -- "$out"/webkit-runner* "$out/install.sh" "$out/SHA256SUMS"
cp "$work/out"/* "$out/"
echo "packages and SHA256SUMS in $out:"
cat "$out/SHA256SUMS"
