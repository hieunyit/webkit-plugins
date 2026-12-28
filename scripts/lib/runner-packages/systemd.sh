#!/usr/bin/env bash
# shellcheck source=scripts/lib/runner-packages/common.sh
. "$(dirname "$0")/common.sh"
# Real systemd, apt, needrestart and runner. The center is unreachable (port 9), so the runner stays running and retries.
systemd_up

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

step "needrestart, which restarts services with a replaced binary after apt, leaves the runner with an attempt alone"
command -v needrestart >/dev/null || fail "needrestart is not installed"
rule=/etc/needrestart/conf.d/webkit-runner.conf
ok apt install /pkg/new/webkit-runner_0.0.2-1_amd64.deb
said "attempts in flight"
settle
[ "$(show MainPID)" = "$pid" ] || fail "needrestart restarted the runner"
# The control: without the rule needrestart does restart it here, so the check above says something.
mv "$rule" /tmp/needrestart-rule
ok apt install --reinstall /pkg/new/webkit-runner_0.0.2-1_amd64.deb
settle
[ "$(show MainPID)" != "$pid" ] || fail "needrestart did not restart the runner without the rule: this case tests nothing"
mv /tmp/needrestart-rule "$rule"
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
