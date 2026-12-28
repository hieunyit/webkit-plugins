#!/usr/bin/env bash
# shellcheck source=scripts/lib/runner-packages/common.sh
. "$(dirname "$0")/common.sh"
# Real systemd, apt and runner. The center is unreachable (port 9), so the runner stays running and retries.
export DEBIAN_FRONTEND=noninteractive
for _ in $(seq 60); do state=$(systemctl is-system-running 2>/dev/null || true); [[ $state == running || $state == degraded ]] && break; sleep 1; done
[[ $state == running || $state == degraded ]] || fail "systemd did not start: $state"
apt() { apt-get -o Dpkg::Use-Pty=0 -y --no-install-recommends --allow-downgrades "$@"; }
show() { systemctl show -p "$1" --value webkit-runner.service; }
settle() { sleep 3; [ "$(show ActiveState)" = active ] || { journalctl -u webkit-runner --no-pager | tail -30 >&2; fail "the runner is $(show ActiveState)"; }; }

# Throwaway credentials, as the lab writes them: enrollment needs a center.
credentials() {
  local c=/tmp/certs
  mkdir -p $c
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3 -subj /CN=11111111-1111-4111-8111-111111111111 -addext extendedKeyUsage=clientAuth -keyout $c/key.pem -out $c/cert.pem 2>/dev/null
  pem() { awk '{printf "%s\\n", $0}' "$1"; }
  printf '{"certificate_pem":"%s","key_pem":"%s","token":"wkmt_%s","expires_at":"%s","generation":1,"runner_id":"11111111-1111-4111-8111-111111111111","scope_id":"22222222-2222-4222-8222-222222222222","environment":"test"}' \
    "$(pem $c/cert.pem)" "$(pem $c/key.pem)" "$(head -c 32 /dev/urandom | base64 | tr '+/' '-_' | tr -d '=')" "$(date -u -d '+23 hours' +%Y-%m-%dT%H:%M:%SZ)" >"$STATE/credentials.json"
  chmod 0600 "$STATE/credentials.json"
}

step "apt install resolves the dependencies; the runner is neither enabled nor started"
ok apt install /pkg/old/webkit-runner_0.0.1-1_amd64.deb
[ "$(show FragmentPath)" = $VENDOR ] || fail "unit path $(show FragmentPath)"
[ "$(systemctl is-enabled webkit-runner.service || true)" = disabled ] || fail "enabled"
[ "$(show ActiveState)" = inactive ] || fail "active"
ok systemd-analyze verify $VENDOR

step "configure and start as the README says"
write_config
sum=$(sha256sum "$CFG" | cut -d' ' -f1)
credentials
ok "$BIN" setup --config $CFG
ok systemctl enable --now webkit-runner.service
settle

step "reinstall and upgrade restart an idle runner once"
pid=$(show MainPID)
ok apt install --reinstall /pkg/old/webkit-runner_0.0.1-1_amd64.deb
settle
ok apt install /pkg/new/webkit-runner_0.0.2-1_amd64.deb
settle
[ "$(show MainPID)" != "$pid" ] || fail "the runner was not restarted"
operator_files_intact "$sum"

step "with an attempt in flight neither upgrade nor removal touches the running runner"
pid=$(show MainPID)
attempt_in_flight
ok apt install /pkg/old/webkit-runner_0.0.1-1_amd64.deb
said "attempts in flight"
[ "$(show MainPID)" = "$pid" ] || fail "the upgrade restarted the runner"
no apt remove webkit-runner
said "NOT removed, nothing was stopped"
[ "$(show MainPID)" = "$pid" ] && [ -x "$BIN" ] || fail "the refused removal changed something"
attempt_done

step "removal stops and disables, purge keeps configuration and state"
ok apt remove webkit-runner
[ "$(show ActiveState)" = inactive ] || fail "still $(show ActiveState)"
[ ! -e $UNITS/multi-user.target.wants/webkit-runner.service ] || fail "still enabled"
[ "$(systemctl is-active cronhub-task-launcher.socket || true)" != active ] || fail "the launcher socket is active"
ok apt purge webkit-runner
operator_files_intact "$sum"

step "upgrade from the lab layout: enabled and running stays so, on the packaged unit"
ok apt install /pkg/lab/webkit-runner_0.0.0-1_amd64.deb
ok systemctl daemon-reload
ok systemctl enable --now webkit-runner.service
[ "$(show FragmentPath)" = $UNITS/webkit-runner.service ] || fail "unit path $(show FragmentPath)"
settle
ok apt install /pkg/new/webkit-runner_0.0.2-1_amd64.deb
settle
[ "$(show FragmentPath)" = $VENDOR ] || fail "unit path $(show FragmentPath)"
[ "$(systemctl is-enabled webkit-runner.service)" = enabled ] || fail "no longer enabled"
[ "$(readlink -f $UNITS/multi-user.target.wants/webkit-runner.service)" = $VENDOR ] || fail "enable link $(readlink $UNITS/multi-user.target.wants/webkit-runner.service)"
[ "$(show NeedDaemonReload)" = no ] || fail "a daemon-reload is pending"
operator_files_intact "$sum"
