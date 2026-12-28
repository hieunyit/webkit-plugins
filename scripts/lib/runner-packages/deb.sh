#!/usr/bin/env bash
# shellcheck source=scripts/lib/runner-packages/common.sh
. "$(dirname "$0")/common.sh"
# The image has no systemd: dependencies are checked from the control file, and dpkg is told to go on without them.
command -v systemctl >/dev/null && fail "this image has a systemctl"
stub_systemctl /usr/bin/systemctl
old=(/pkg/old/webkit-runner_0.0.1-1_amd64.deb)
new=(/pkg/new/webkit-runner_0.0.2-1_amd64.deb)
dpkgi() { dpkg --force-depends -i "$@"; }
status() { dpkg-query -W -f='${Status} ${Version}' webkit-runner 2>/dev/null || true; }

step "control file and contents (amd64 and arm64)"
for arch in amd64 arm64; do
  deb=/pkg/new/webkit-runner_0.0.2-1_$arch.deb
  [ "$(dpkg-deb -f "$deb" Architecture)" = "$arch" ] || fail "architecture of $deb"
  [ "$(dpkg-deb -f "$deb" Depends)" = "systemd (>= 239), dbus, passwd, ca-certificates" ] || fail "depends: $(dpkg-deb -f "$deb" Depends)"
  got=$(dpkg-deb -c "$deb" | awk '$1 !~ /^d/ {print $1, $2, $6}' | sed 's| \./| /|' | sort -k3)
  want=$(sort -k3 <<'LIST'
-rwxr-xr-x root/root /usr/local/bin/webkit-runner
-rwxr-xr-x root/root /usr/lib/webkit-runner/postinst
-rw-r--r-- root/root /usr/lib/systemd/system/webkit-runner.service
-rw-r--r-- root/root /usr/share/doc/webkit-runner/README.md
-rw-r--r-- root/root /usr/share/doc/webkit-runner/copyright
-rw-r--r-- root/root /usr/share/doc/webkit-runner/examples/catalog-concurrency.conf
-rw-r--r-- root/root /usr/share/doc/webkit-runner/examples/report-v1
-rw-r--r-- root/root /usr/share/doc/webkit-runner/examples/runner.example.json
LIST
)
  [ "$got" = "$want" ] || fail "file list of $deb:"$'\n'"$got"
  control=/tmp/control-$arch
  dpkg-deb -e "$deb" "$control"
  for script in postinst prerm postrm; do [ -x "$control/$script" ] || fail "no $script"; done
  [ ! -e "$control/conffiles" ] || [ ! -s "$control/conffiles" ] || fail "the package has conffiles"
done

step "first install: nothing configured, enabled or started"
ok dpkgi "${old[@]}"
never '^(enable|start|restart|try-restart webkit-runner)'
[ "$(status)" = "install ok installed 0.0.1-1" ] || fail "status $(status)"
[ ! -e "$CFG" ] || fail "the package created runner.json"
mode /etc/webkit-runner "755 root:root"
mode "$STATE" "700 root:root"
mode "$BIN" "755 root:root"
mode "$VENDOR" "644 root:root"
[[ $(ldd "$BIN" 2>&1 || true) == *"not a dynamic executable"* ]] || fail "the binary is not static"

write_config
sum=$(sha256sum "$CFG" | cut -d' ' -f1)

step "reinstall with a configuration: setup runs, a stopped runner stays stopped"
ok dpkgi "${old[@]}"
called "enable --now cronhub-task-launcher.socket"
never '(enable|start|restart) webkit-runner'
[ -f $UNITS/cronhub-task-launcher.socket ] || fail "setup did not install the launcher"
operator_files_intact "$sum"

step "upgrade of a running idle runner: one restart through the probe, no stop"
touch /tmp/active
ok dpkgi "${new[@]}"
[ "$(status)" = "install ok installed 0.0.2-1" ] || fail "status $(status)"
[ "$(grep -cx 'try-restart webkit-runner.service' /tmp/systemctl.log)" = 1 ] || fail "not exactly one runner restart"
never '^(stop|disable)'
operator_files_intact "$sum"

step "upgrade with an attempt in flight: no restart, no stop"
attempt_in_flight
ok dpkgi "${old[@]}"
never '(stop|restart|disable).* webkit-runner'
said "attempts in flight"

step "removal with an attempt in flight is refused before anything changes"
no dpkg -r webkit-runner
said "NOT removed, nothing was stopped"
never '^(stop|disable)'
[[ $(status) == *" ok installed 0.0.1-1" ]] || fail "status $(status)" # the selection is now "deinstall"
[ -x "$BIN" ] && [ -f $UNITS/cronhub-task-launcher.socket ] || fail "files are gone"
attempt_done

step "unwinding a failed upgrade (abort-upgrade) only reloads"
rm /tmp/active
dpkg-deb -R "${new[0]}" /tmp/broken
printf '#!/bin/sh\nexit 1\n' >/tmp/broken/DEBIAN/preinst
chmod 0755 /tmp/broken/DEBIAN/preinst
dpkg-deb --root-owner-group -b /tmp/broken /tmp/broken.deb >/dev/null
no dpkgi /tmp/broken.deb
[ "$(status)" = "install ok installed 0.0.1-1" ] || fail "status $(status)"
[ "$(cat /tmp/systemctl.log)" = daemon-reload ] || fail "abort-upgrade did more than a reload"

step "a configuration the new binary refuses: half-configured, nothing restarted; dpkg --configure -a finishes"
touch /tmp/active
cp "$CFG" /tmp/good.json
sed -i 's/"poll_seconds":5/"poll_seconds":5,"no_such_member":1/' "$CFG"
no dpkgi "${new[@]}"
said "were NOT restarted"
never '(stop|restart|disable)'
[[ $(status) == "install ok half-configured "* ]] || fail "status $(status)"
cp /tmp/good.json "$CFG"
ok dpkg --force-depends --configure -a
[ "$(status)" = "install ok installed 0.0.2-1" ] || fail "status $(status)"
called "try-restart webkit-runner.service"

step "a half-configured package can be removed"
sed -i 's/"poll_seconds":5/"poll_seconds":5,"no_such_member":1/' "$CFG"
no dpkgi "${new[@]}"
cp /tmp/good.json "$CFG"
rm /tmp/active
ok dpkg -r webkit-runner
ok dpkgi "${new[@]}"

step "removal: stops and disables, keeps configuration, state and the privilege drop-ins"
touch /tmp/active
install -d $UNITS/webkit-runner.service.d
echo '[Service]' >$UNITS/webkit-runner.service.d/10-catalog-launcher.conf
echo '[Service]' >$UNITS/webkit-runner.service.d/catalog-concurrency.conf
ok dpkg -r webkit-runner
called "disable --now webkit-runner.service"
called "disable --now cronhub-task-launcher.socket"
said "kept /etc/webkit-runner and /var/lib/webkit-runner"
[ ! -e "$BIN" ] && [ ! -e $VENDOR ] && [ ! -e $UNITS/cronhub-task-launcher.socket ] && [ ! -e $UNITS/cronhub-task-launcher.service ] || fail "files remain"
[ -d /usr/local/bin ] || fail "/usr/local/bin was removed"
[ -f $UNITS/webkit-runner.service.d/10-catalog-launcher.conf ] || fail "a removal deleted the drop-in"
operator_files_intact "$sum"

step "purge: drops the generated drop-ins, keeps configuration, state and the operator's drop-in"
ok dpkg -P webkit-runner
[ -z "$(status)" ] || [[ $(status) == *not-installed* ]] || fail "status $(status)"
[ ! -e $UNITS/webkit-runner.service.d/10-catalog-launcher.conf ] || fail "the drop-in remains"
[ -f $UNITS/webkit-runner.service.d/catalog-concurrency.conf ] || fail "the operator's drop-in is gone"
operator_files_intact "$sum"

step "from the lab layout (unit in /etc): the unit moves, a dangling enable link is repointed"
rm /tmp/active
ok dpkg -i /pkg/lab/webkit-runner_0.0.0-1_amd64.deb
install -d $UNITS/multi-user.target.wants
ln -s $UNITS/webkit-runner.service $UNITS/multi-user.target.wants/webkit-runner.service
ok dpkgi "${new[@]}"
[ ! -e $UNITS/webkit-runner.service ] && [ -f $VENDOR ] || fail "the unit did not move"
called "reenable webkit-runner.service"
operator_files_intact "$sum"

step "a unit copied by hand stays and is reported"
echo '# copied by hand' >$UNITS/webkit-runner.service
ok dpkgi "${new[@]}"
said "overrides the packaged unit"
[ "$(cat $UNITS/webkit-runner.service)" = '# copied by hand' ] || fail "the copy changed"
