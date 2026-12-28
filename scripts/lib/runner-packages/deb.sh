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
-rw-r--r-- root/root /etc/needrestart/conf.d/webkit-runner.conf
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
  [ "$(cat "$control/conffiles")" = /etc/needrestart/conf.d/webkit-runner.conf ] || fail "conffiles: $(cat "$control/conffiles")"
  # Built by test-runner-packages.sh with GOAMD64=v3 GOARM64=v9.0 in the environment.
  dpkg-deb -x "$deb" "/tmp/root-$arch"
  level=GOAMD64=v1
  [ "$arch" = amd64 ] || level=GOARM64=v8.0
  grep -aqF "$level" "/tmp/root-$arch$BIN" || fail "$deb is not built for $level"
done

step "the hand-install commands of the runner README and the pilot runbook write the packaged needrestart rule"
# rule_command FILE: the `sudo tee ... <<'EOF'` command that a document gives.
rule_command() { sed -n "/^sudo tee .*needrestart.*<<'EOF'\$/,/^EOF\$/p" "$1"; }
for doc in README.md README.vi.md ch15-pilot-runbook.md ch15-pilot-runbook.vi.md; do
  command=$(rule_command "/pkg/fixtures/$doc")
  [ -n "$command" ] || fail "no needrestart command in $doc"
  sed '1d;$d' <<<"$command" | cmp - /tmp/root-amd64/etc/needrestart/conf.d/webkit-runner.conf || fail "$doc does not write the packaged needrestart rule"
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

GENERATED=("$UNITS/webkit-runner.service.d/05-record-container.conf" "$UNITS/webkit-runner.service.d/10-catalog-launcher.conf"
  "$UNITS/webkit-runner.service.d/20-runner-user.conf" "$UNITS/cronhub-task-launcher.service.d/20-runner-group.conf"
  /etc/tmpfiles.d/webkit-runner.conf)
generate() {
  local f
  for f in "${GENERATED[@]}"; do install -d "$(dirname "$f")" && echo generated >"$f"; done
}
RULE=/etc/needrestart/conf.d/webkit-runner.conf

step "purge: drops everything setup generates, keeps configuration, state and the operator's drop-in"
generate
[ -f $RULE ] || fail "a removal deleted the needrestart rule (a conffile)"
ok dpkg -P webkit-runner
[ -z "$(status)" ] || [[ $(status) == *not-installed* ]] || fail "status $(status)"
for f in "${GENERATED[@]}"; do [ ! -e "$f" ] || fail "$f remains"; done
[ ! -e $RULE ] || fail "the needrestart rule remains"
[ ! -e $UNITS/cronhub-task-launcher.service.d ] || fail "an empty drop-in directory remains"
[ -f $UNITS/webkit-runner.service.d/catalog-concurrency.conf ] || fail "the operator's drop-in is gone"
operator_files_intact "$sum"

step "purge of a leftover package on a host since installed by hand keeps what setup generated there"
for leftover in "$BIN" "$UNITS/webkit-runner.service"; do
  ok dpkgi "${new[@]}"
  ok dpkg -r webkit-runner
  generate
  echo 'installed by hand' >"$leftover"
  ok dpkg -P webkit-runner
  said "were NOT deleted"
  for f in "${GENERATED[@]}"; do [ -f "$f" ] || fail "with $leftover present, the purge deleted $f"; done
  [ "$(cat "$leftover")" = 'installed by hand' ] || fail "$leftover changed"
  rm "${leftover:?}" "${GENERATED[@]}"
done

step "a runner that is dead with attempts left does not block the removal, and the records stay"
ok dpkgi "${new[@]}"
attempt_in_flight
rm -f /tmp/active
ok dpkg -r webkit-runner
[ ! -e "$BIN" ] || fail "not removed"
[ -f "$STATE/attempts/33333333-3333-4333-8333-333333333333.json" ] || fail "the attempt record is gone"
attempt_done

step "a needrestart rule that differs by one byte stops an unattended first install; --force-confold recovers and keeps it"
rm -f /tmp/active
ok dpkg -P webkit-runner
install -d /etc/needrestart/conf.d
{ echo '# managed by someone'; cat /tmp/root-amd64$RULE; } >/tmp/own-rule
cp /tmp/own-rule $RULE
no dpkgi "${new[@]}" </dev/null
said "conffile prompt"
[[ $(status) != *" ok installed "* ]] || fail "status $(status)"
ok dpkg --force-depends --force-confold --configure -a
[ "$(status)" = "install ok installed 0.0.2-1" ] || fail "status $(status)"
cmp /tmp/own-rule $RULE || fail "--force-confold did not keep the file"
ok dpkg -P webkit-runner

step "from the lab layout (unit in /etc): the unit moves, a dangling enable link is repointed"
# A hand-installed host has added the needrestart rule with the command of the README: the package takes it over
# without a conffile question, which would fail an unattended install.
install -d /etc/needrestart/conf.d
command=$(rule_command /pkg/fixtures/README.md)
bash -c "${command//sudo /}" >/dev/null
ok dpkg -i /pkg/lab/webkit-runner_0.0.0-1_amd64.deb
install -d $UNITS/multi-user.target.wants
ln -s $UNITS/webkit-runner.service $UNITS/multi-user.target.wants/webkit-runner.service
ok dpkgi "${new[@]}" </dev/null
[ ! -e $UNITS/webkit-runner.service ] && [ -f $VENDOR ] || fail "the unit did not move"
called "reenable webkit-runner.service"
operator_files_intact "$sum"

step "a unit copied by hand stays and is reported"
echo '# copied by hand' >$UNITS/webkit-runner.service
ok dpkgi "${new[@]}"
said "overrides the packaged unit"
[ "$(cat $UNITS/webkit-runner.service)" = '# copied by hand' ] || fail "the copy changed"
