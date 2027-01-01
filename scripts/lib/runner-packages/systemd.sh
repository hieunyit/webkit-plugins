#!/usr/bin/env bash
# shellcheck source=scripts/lib/runner-packages/common.sh
. "$(dirname "$0")/common.sh"
# Real systemd, the package tool of the image (common.sh: apt on ubuntu, rpm on rocky), needrestart (ubuntu only) and runner. The center is unreachable (port 9), so the runner stays running and retries.
systemd_up

step "the install resolves the dependencies; the runner is neither enabled nor started"
ok pkg_install $old_pkg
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
ok pkg_reinstall $old_pkg
settle
ok pkg_install $new_pkg
settle
[ "$(show MainPID)" != "$pid" ] || fail "the runner was not restarted"
operator_files_intact "$sum"

step "with an attempt in flight neither upgrade nor removal touches the running runner"
pid=$(show MainPID)
attempt_in_flight
ok pkg_install $old_pkg
said "attempts in flight"
[ "$(show MainPID)" = "$pid" ] || fail "the upgrade restarted the runner"
no pkg_remove
said "NOT removed, nothing was stopped"
[ "$(show MainPID)" = "$pid" ] && [ -x "$BIN" ] || fail "the refused removal changed something"

# needrestart is in Ubuntu; Rocky has it only in EPEL, which is not an image of this suite.
if [ "$flavor" = deb ]; then
  step "needrestart, which restarts services with a replaced binary after apt, leaves the runner and a task unit alone"
  command -v needrestart >/dev/null || fail "needrestart is not installed"
  rule=/etc/needrestart/conf.d/webkit-runner.conf
  # A task unit as the launcher starts it (name, Type=, BindsTo=, the real `task-exec` helper as the main process). No
  # center gives this runner work, so socat stands in for the runner's exec socket: it accepts and sends nothing, and the
  # helper waits for its request. The unit sees it at the runner's path through BindPaths=.
  task=cronhub-task-44444444-4444-4444-8444-444444444444.service
  install -d /tmp/exec
  ok systemd-run --unit=exec-stub socat UNIX-LISTEN:/tmp/exec/exec.sock,type=5,fork EXEC:'sleep infinity'
  for _ in $(seq 50); do [ -S /tmp/exec/exec.sock ] && break; sleep 0.1; done
  ok systemd-run --unit="$task" -p Type=exec -p After=webkit-runner.service -p BindsTo=webkit-runner.service \
    -p BindPaths=/tmp/exec:/run/webkit-runner "$BIN" task-exec --attempt 44444444-4444-4444-8444-444444444444 --uid 65534 --gid 65534
  task_pid() { systemctl show -p MainPID --value "$task"; }
  sleep 1
  helper=$(task_pid)
  [ "$helper" != 0 ] && [ "$(readlink "/proc/$helper/exe")" = "$BIN" ] || fail "the task unit does not run the helper"
  ok pkg_install $new_pkg
  said "attempts in flight"
  settle
  [ "$(show MainPID)" = "$pid" ] || fail "needrestart restarted the runner"
  [ "$(task_pid)" = "$helper" ] || fail "needrestart restarted the task unit"
  # The controls: needrestart does restart each of them here without its line, so the checks above say something.
  cp "$rule" /tmp/needrestart-rule
  sed -i '/cronhub-task/d' "$rule"
  ok pkg_reinstall $new_pkg
  settle
  [ "$(show MainPID)" = "$pid" ] || fail "needrestart restarted the runner"
  [ "$(task_pid)" != "$helper" ] || fail "needrestart did not restart the task unit without its line: this case tests nothing"
  rm "$rule"
  ok pkg_reinstall $new_pkg
  settle
  [ "$(show MainPID)" != "$pid" ] || fail "needrestart did not restart the runner without the rule: this case tests nothing"
  mv /tmp/needrestart-rule "$rule"
  systemctl stop "$task" exec-stub.service 2>/dev/null || true
fi
attempt_done

step "removal stops and disables (rpm has no purge: its removal is the purge), purge keeps configuration and state"
ok pkg_remove
[ "$(show ActiveState)" = inactive ] || fail "still $(show ActiveState)"
[ ! -e $UNITS/multi-user.target.wants/webkit-runner.service ] || fail "still enabled"
[ "$(systemctl is-active cronhub-task-launcher.socket || true)" != active ] || fail "the launcher socket is active"
ok pkg_purge
operator_files_intact "$sum"

step "upgrade from the lab layout: enabled and running stays so, on the packaged unit"
ok pkg_install $lab_pkg
ok systemctl daemon-reload
ok systemctl enable --now webkit-runner.service
[ "$(show FragmentPath)" = $UNITS/webkit-runner.service ] || fail "unit path $(show FragmentPath)"
settle
ok pkg_install $new_pkg
settle
[ "$(show FragmentPath)" = $VENDOR ] || fail "unit path $(show FragmentPath)"
[ "$(systemctl is-enabled webkit-runner.service)" = enabled ] || fail "no longer enabled"
[ "$(readlink -f $UNITS/multi-user.target.wants/webkit-runner.service)" = $VENDOR ] || fail "enable link $(readlink $UNITS/multi-user.target.wants/webkit-runner.service)"
[ "$(show NeedDaemonReload)" = no ] || fail "a daemon-reload is pending"
operator_files_intact "$sum"

step "Phase 3 host: postinst checks the process it restarted (uid, CapEff, groups) and stops a runner that is not unprivileged"
# The drop-in setup --runner-user writes (runnerUserDropInText) and its tmpfiles entry, written by hand: this case tests
# postinst's check, not setup. The configuration has no catalog entries, because a non-root runner with entries would
# exit 8 (in_process) in a container.
id webkit-runner >/dev/null 2>&1 || useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin webkit-runner
cp "$CFG" /tmp/runner.json.phase3-saved
cat >"$CFG" <<'JSON'
{"server":"https://127.0.0.1:9","runner_id":"11111111-1111-4111-8111-111111111111",
 "scope_id":"22222222-2222-4222-8222-222222222222","environment":"test","state_dir":"/var/lib/webkit-runner",
 "poll_seconds":5,"log_limit_bytes":16384,"execution":{"central_slots":1}}
JSON
chgrp webkit-runner "$CFG"
chmod 0640 "$CFG"
chown -R webkit-runner: "$STATE"
cat >/etc/tmpfiles.d/webkit-runner.conf <<'TMPF'
d /run/webkit-runner 2750 webkit-runner root -
TMPF
systemd-tmpfiles --create /etc/tmpfiles.d/webkit-runner.conf
install -d $UNITS/webkit-runner.service.d
cat >$UNITS/webkit-runner.service.d/20-runner-user.conf <<'DROPIN'
# Installed by "webkit-runner setup --runner-user" (docs/architecture/runner-privilege.md 2.3, 3.5, Phase 3).
# Remove it with "webkit-runner setup --runner-user --undo", which drains, migrates the state directory back to root,
# reloads systemd and restarts the runner. Do not edit: setup rewrites a file that differs.
#
# The runner is the unprivileged user webkit-runner with an empty capability set. The empty RuntimeDirectory= resets the
# base unit's: /run/webkit-runner is created by /etc/tmpfiles.d/webkit-runner.conf (setgid, group root). This file must
# sort after 10-catalog-launcher.conf and set no ProtectProc=.
[Service]
User=webkit-runner
Group=webkit-runner
CapabilityBoundingSet=
AmbientCapabilities=
RuntimeDirectory=
ReadWritePaths=-/run/webkit-runner
DROPIN
ok systemctl daemon-reload
ok systemctl restart webkit-runner.service
settle
[ "$(stat -c %U "/proc/$(show MainPID)")" = webkit-runner ] || fail "the runner does not run as webkit-runner"

ok pkg_reinstall $new_pkg
! grep -qF "not the unprivileged process" /tmp/out || fail "a good process was reported as not unprivileged"
settle

# The account gains a group (as sssd or LDAP could give it): the next restart must be stopped and the install must fail.
usermod -aG disk webkit-runner
if [ "$flavor" = deb ]; then
  no pkg_reinstall $new_pkg
else
  # rpm reports success when %post fails: %posttrans says so last and leaves the failure marker.
  ok pkg_reinstall $new_pkg
  said "THE INSTALL IS NOT COMPLETE"
  [ -e /run/webkit-runner-postinst.failed ] || fail "no failure marker"
fi
said "not the unprivileged process"
said "supplementary group"
[ "$(show ActiveState)" = inactive ] || fail "the runner is still $(show ActiveState)"

# Clean up: the extra group, the drop-in, the state owner and the configuration, then finish the half-configured package.
gpasswd -d webkit-runner disk >/dev/null
rm -f $UNITS/webkit-runner.service.d/20-runner-user.conf /etc/tmpfiles.d/webkit-runner.conf
rmdir $UNITS/webkit-runner.service.d 2>/dev/null || true
chown -R root:root "$STATE"
chmod 0700 "$STATE"
cp /tmp/runner.json.phase3-saved "$CFG"
chown root:root "$CFG"
chmod 0600 "$CFG"
ok systemctl daemon-reload
ok pkg_finish
ok systemctl start webkit-runner.service
settle
operator_files_intact "$sum"
