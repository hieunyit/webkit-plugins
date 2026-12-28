# shellcheck shell=bash
# shellcheck disable=SC2034 # the variables are used by the suites that source this file
# Shared by the in-container suites of scripts/test-runner-packages.sh. Run only in a throwaway container.
set -euo pipefail
[ -e /.dockerenv ] || { echo "refusing to run outside a container" >&2; exit 1; }

CFG=/etc/webkit-runner/runner.json
STATE=/var/lib/webkit-runner
BIN=/usr/local/bin/webkit-runner
VENDOR=/usr/lib/systemd/system/webkit-runner.service
UNITS=/etc/systemd/system

step() { echo "--- $*"; }
fail() {
  echo "FAIL: $*" >&2
  [ ! -s /tmp/out ] || sed 's/^/  | /' /tmp/out >&2
  [ ! -s /tmp/systemctl.log ] || sed 's/^/  systemctl /' /tmp/systemctl.log >&2
  exit 1
}
# ok CMD... : it must succeed; no CMD... : it must fail. The output is kept in /tmp/out.
ok() { : >/tmp/systemctl.log; "$@" >/tmp/out 2>&1 || fail "exit status $?: $*"; }
no() { : >/tmp/systemctl.log; if "$@" >/tmp/out 2>&1; then fail "succeeded: $*"; fi; }
said() { grep -qF -- "$1" /tmp/out || fail "the output lacks: $1"; }
called() { grep -qxF -- "$1" /tmp/systemctl.log || fail "systemctl was not called with: $1"; }
never() { ! grep -qE -- "$1" /tmp/systemctl.log || fail "systemctl was called with: $1"; }
mode() { [ "$(stat -c '%a %U:%G' "$1")" = "$2" ] || fail "$1 is $(stat -c '%a %U:%G' "$1"), want $2"; }

# A systemctl that records its calls. /tmp/active present: every unit is active.
stub_systemctl() {
  cat >"$1" <<'STUB'
#!/bin/sh
case "$1" in
--version) echo "systemd 255 (stub)"; exit 0 ;;
show) exit 0 ;;
esac
echo "$*" >>/tmp/systemctl.log
case "$1" in
is-active) [ -e /tmp/active ] ;;
*) exit 0 ;;
esac
STUB
  chmod 0755 "$1"
}

# A configuration the real binary accepts, with one catalog entry, and operator files that must survive everything.
write_config() {
  install -d -m 0755 /etc/webkit-runner /usr/local/libexec/cronhub
  install -m 0755 /usr/bin/true /usr/local/libexec/cronhub/report-v1
  cat >"$CFG" <<'JSON'
{"server":"https://127.0.0.1:9","runner_id":"11111111-1111-4111-8111-111111111111",
 "scope_id":"22222222-2222-4222-8222-222222222222","environment":"test","state_dir":"/var/lib/webkit-runner",
 "poll_seconds":5,"log_limit_bytes":16384,"execution":{"central_slots":1},
 "tasks":[{"id":"report.health","version":"1.0.0","policy_id":"report-readonly","policy_version":"1.0.0",
 "executable":"/usr/local/libexec/cronhub/report-v1","working_directory":"/","uid":65534,"gid":65534,"timeout_seconds":5}]}
JSON
  chmod 0600 "$CFG"
  echo operator >/etc/webkit-runner/deny-root
  install -d -m 0700 "$STATE"
  echo secret >"$STATE/credentials-canary"
}
operator_files_intact() {
  [ "$(sha256sum "$CFG" | cut -d' ' -f1)" = "$1" ] || fail "runner.json changed"
  [ "$(cat /etc/webkit-runner/deny-root)" = operator ] || fail "deny-root changed"
  [ "$(cat "$STATE/credentials-canary")" = secret ] || fail "the state directory changed"
}
attempt_in_flight() { install -d -m 0700 "$STATE/attempts"; echo '{}' >"$STATE/attempts/33333333-3333-4333-8333-333333333333.json"; }
attempt_done() { rm -f "${STATE:?}/attempts/33333333-3333-4333-8333-333333333333.json"; }
