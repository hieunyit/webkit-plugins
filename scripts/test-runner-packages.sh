#!/usr/bin/env bash
# Build the webkit-runner packages and test them in throwaway Docker containers (nothing on this machine is installed):
#   deb   ubuntu:24.04, dpkg with a systemctl stub that records its calls
#   rpm   rockylinux:9, rpm --nodeps with the same stub
#   systemd  ubuntu:24.04 with systemd as PID 1 (privileged), apt with the real dependencies, needrestart and a real
#            runner; run a second time made to look like a host rather than a container
#   systemd-rpm  rockylinux:9 with systemd as PID 1 (privileged), rpm and a real runner: the same steps as systemd, but
#            without needrestart (EPEL only) and without the host run
#
#   scripts/test-runner-packages.sh [deb|rpm|systemd|systemd-rpm]...     (default: all four)
#
# No package repository is needed for deb and rpm; systemd builds an image from the Ubuntu mirrors.
# Needs: go and docker (DOCKER_HOST is honoured). amd64 only; arm64 packages are built and inspected, not run.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
lib=$root/scripts/lib/runner-packages
suites=("$@")
[ ${#suites[@]} -gt 0 ] || suites=(deb rpm systemd systemd-rpm)

work=$(mktemp -d)
name=cronhub-pkgtest-$$
image=cronhub-pkgtest-systemd
cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  rm -rf "${work:?}"
}
trap cleanup EXIT
chmod 0755 "$work"

# Two versions of the same tree: an upgrade changes the version and runs the scripts, as in the lab. The builder's CPU
# levels must not reach the packages (the deb suite reads them back from the binaries).
"$root/scripts/build-runner-packages.sh" 0.0.1 "$work/old"
GOAMD64=v3 GOARM64=v9.0 "$root/scripts/build-runner-packages.sh" 0.0.2 "$work/new"
(cd "$work/new" && sha256sum -c SHA256SUMS)

# The layout of the hand-made lab packages: the unit in /etc/systemd/system.
nfpm_version=$(sed -n 's/^NFPM_VERSION=//p' "$root/scripts/build-runner-packages.sh")
runner=$root/plugins/cronhub/cmd/webkit-runner
(cd "$root/plugins/cronhub" && CGO_ENABLED=0 GOWORK=off go build -trimpath -o "$work/webkit-runner" ./cmd/webkit-runner)
cat >"$work/lab.yaml" <<YAML
name: webkit-runner
arch: amd64
version: 0.0.0
version_schema: none
release: "1"
maintainer: lab <lab@example.invalid>
description: the layout of the hand-made lab packages
contents:
  - {src: $work/webkit-runner, dst: /usr/local/bin/webkit-runner, file_info: {mode: 0755}}
  - {src: $runner/webkit-runner.service, dst: /etc/systemd/system/webkit-runner.service, file_info: {mode: 0644}}
YAML
mkdir "$work/lab"
for format in deb rpm; do
  GOWORK=off go run "github.com/goreleaser/nfpm/v2/cmd/nfpm@$nfpm_version" package --config "$work/lab.yaml" --packager "$format" --target "$work/lab/" >/dev/null
done

mkdir "$work/fixtures"
cp "$lib"/*.sh "$work/fixtures/"
# The host suite runs the commands of the README's "Install" section as written; the deb suite compares the needrestart
# command of all four documents with the packaged file.
cp "$runner/README.md" "$runner/README.vi.md" "$root"/plugins/cronhub/docs/pilot/ch15-pilot-runbook{,.vi}.md "$work/fixtures/"

run_suite() { # image suite [docker run options]
  local img=$1 suite=$2
  shift 2
  docker run --rm --name "$name" -v "$work:/pkg:ro" "$@" "$img" bash "/pkg/fixtures/$suite.sh"
}

for suite in "${suites[@]}"; do
  echo "=== $suite"
  case $suite in
  deb) run_suite ubuntu:24.04 deb --network none ;;
  rpm) run_suite rockylinux:9 rpm --network none ;;
  systemd)
    docker build -q -t "$image" -f "$lib/systemd.Dockerfile" "$lib" >/dev/null
    docker run -d --name "$name" --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock -v "$work:/pkg:ro" "$image" >/dev/null
    docker exec "$name" bash /pkg/fixtures/systemd.sh
    docker rm -f "$name" >/dev/null
    # The same image made to look like a host, not a container, which `setup` treats differently.
    docker run -d --name "$name" --privileged --cgroupns=private -e container= --tmpfs /run --tmpfs /run/lock -v "$work:/pkg:ro" "$image" >/dev/null
    docker exec "$name" bash /pkg/fixtures/systemd-host.sh
    docker rm -f "$name" >/dev/null
    ;;
  systemd-rpm)
    docker build -q -t "$image-rocky" -f "$lib/systemd-rocky.Dockerfile" "$lib" >/dev/null
    docker run -d --name "$name" --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock -v "$work:/pkg:ro" "$image-rocky" >/dev/null
    docker exec "$name" bash /pkg/fixtures/systemd.sh
    docker rm -f "$name" >/dev/null
    ;;
  *)
    echo "$0: unknown suite $suite" >&2
    exit 2
    ;;
  esac
done
echo "=== all runner package tests passed"
