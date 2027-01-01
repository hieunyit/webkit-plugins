#!/usr/bin/env bash
# shellcheck source=scripts/lib/runner-packages/common.sh
. "$(dirname "$0")/common.sh"
# Scriptlets run with rpm's own PATH (no /usr/local/bin), so the stub takes the place of systemctl.
stub_systemctl /usr/bin/systemctl
old=/pkg/old/webkit-runner-0.0.1-1.x86_64.rpm
new=/pkg/new/webkit-runner-0.0.2-1.x86_64.rpm
i() { rpm --nodeps "$@"; }
version() { rpm -q --qf '%{VERSION}' webkit-runner; }

step "metadata and contents (x86_64 and aarch64)"
for arch in x86_64 aarch64; do
  p=/pkg/new/webkit-runner-0.0.2-1.$arch.rpm
  [ "$(rpm -qp --qf '%{ARCH} %{LICENSE}' "$p")" = "$arch LicenseRef-NoLicenseDeclared" ] || fail "header of $p"
  got=$(rpm -qp --qf '[%{FILEMODES:perms} %{FILEUSERNAME}/%{FILEGROUPNAME} %{FILENAMES}\n]' "$p" | grep -v '^d' | sort -k3)
  [ "$(wc -l <<<"$got")" = 9 ] || fail "file list: $got"
  grep -qx -- '-rwxr-xr-x root/root /usr/local/bin/webkit-runner' <<<"$got" || fail "binary: $got"
  grep -qx -- '-rw-r--r-- root/root /usr/lib/systemd/system/webkit-runner.service' <<<"$got" || fail "unit: $got"
  [ "$(grep -E ' /(etc|var)/' <<<"$got")" = '-rw-r--r-- root/root /etc/needrestart/conf.d/webkit-runner.conf' ] || fail "files under /etc or /var: $got"
  [ "$(rpm -qp --configfiles "$p")" = /etc/needrestart/conf.d/webkit-runner.conf ] || fail "config files"
  dirs=$(rpm -qp --qf '[%{FILEMODES:perms} %{FILENAMES}\n]' "$p" | awk '/^d/ {print $2}' | sort | tr '\n' ' ')
  [ "$dirs" = "/usr/lib/webkit-runner /usr/share/doc/webkit-runner /usr/share/doc/webkit-runner/examples /usr/share/webkit-runner /usr/share/webkit-runner/examples " ] || fail "owned directories: $dirs"
  requires=$(rpm -qp --requires "$p")
  for dep in 'systemd >= 239' dbus shadow-utils findutils; do grep -qxF -- "$dep" <<<"$requires" || fail "does not require $dep"; done
  scripts=$(rpm -qp --scripts "$p")
  for s in postinstall preuninstall postuninstall posttrans; do grep -q "^$s scriptlet" <<<"$scripts" || fail "no $s"; done
done

step "first install: nothing configured, enabled or started"
ok i -i "$old"
never '^(enable|start|restart|try-restart webkit-runner)'
[ ! -e "$CFG" ] || fail "the package created runner.json"
mode /etc/webkit-runner "755 root:root"
mode "$STATE" "700 root:root"
mode "$BIN" "755 root:root"
mode "$VENDOR" "644 root:root"

write_config
sum=$(sha256sum "$CFG" | cut -d' ' -f1)

step "reinstall: setup runs, a stopped runner stays stopped, the state owner is not reset"
chown nobody "$STATE"
ok i -U --replacepkgs "$old"
[ "$(stat -c %U "$STATE")" = nobody ] || fail "rpm changed the owner of the state directory"
chown root "$STATE"
called "enable --now cronhub-task-launcher.socket"
never '(enable|start|restart) webkit-runner'
operator_files_intact "$sum"

step "upgrade of a running idle runner: one restart through the probe, no stop"
touch /tmp/active
ok i -U "$new"
[ "$(version)" = 0.0.2 ] || fail "version $(version)"
[ "$(grep -cx 'try-restart webkit-runner.service' /tmp/systemctl.log)" = 1 ] || fail "not exactly one runner restart"
never '^(stop|disable)'
operator_files_intact "$sum"

step "upgrade (downgrade) with an attempt in flight: no restart, no stop"
attempt_in_flight
ok i -U --oldpackage "$old"
never '(stop|restart|disable).* webkit-runner'
said "attempts in flight"

step "removal with an attempt in flight is refused before anything changes"
no i -e webkit-runner
said "NOT removed, nothing was stopped"
never '^(stop|disable)'
[ -x "$BIN" ] && [ -f $UNITS/cronhub-task-launcher.socket ] || fail "files are gone"
attempt_done

step "a configuration the new binary refuses: rpm reports success, the failure is repeated last and nothing restarts"
cp "$CFG" /tmp/good.json
sed -i 's/"poll_seconds":5/"poll_seconds":5,"no_such_member":1/' "$CFG"
ok i -U "$new"
said "were NOT restarted"
said "THE INSTALL IS NOT COMPLETE"
never '(stop|restart|disable)'
[ "$(version)" = 0.0.2 ] || fail "version $(version)"
cp /tmp/good.json "$CFG"
ok /usr/lib/webkit-runner/postinst
called "try-restart webkit-runner.service"
[ ! -e /run/webkit-runner-postinst.failed ] || fail "the failure marker remains"

step "erasing a package whose post-install failed removes the failure marker; a dead runner with attempts does not block it"
sed -i 's/"poll_seconds":5/"poll_seconds":5,"no_such_member":1/' "$CFG"
ok i -U --replacepkgs "$new"
[ -e /run/webkit-runner-postinst.failed ] || fail "no failure marker"
cp /tmp/good.json "$CFG"
attempt_in_flight
rm /tmp/active
ok i -e webkit-runner
[ ! -e /run/webkit-runner-postinst.failed ] || fail "the failure marker remains after erase"
[ -f "$STATE/attempts/33333333-3333-4333-8333-333333333333.json" ] || fail "the attempt record is gone"
for d in /usr/lib/webkit-runner /usr/share/doc/webkit-runner /usr/share/webkit-runner; do [ ! -e "$d" ] || fail "$d remains after erase"; done
attempt_done
ok i -i "$new"
touch /tmp/active

step "removal: stops and disables, keeps configuration, state and drop-ins"
install -d $UNITS/webkit-runner.service.d
echo '[Service]' >$UNITS/webkit-runner.service.d/10-catalog-launcher.conf
ok i -e webkit-runner
called "disable --now webkit-runner.service"
said "kept /etc/webkit-runner and /var/lib/webkit-runner"
[ ! -e "$BIN" ] && [ ! -e $VENDOR ] && [ ! -e $UNITS/cronhub-task-launcher.socket ] || fail "files remain"
[ -f $UNITS/webkit-runner.service.d/10-catalog-launcher.conf ] || fail "a removal deleted the drop-in"
operator_files_intact "$sum"
rm -r "${UNITS:?}/webkit-runner.service.d"

step "from the lab layout (unit in /etc): the unit moves, a dangling enable link is repointed after the transaction"
rm /tmp/active
ok i -i /pkg/lab/webkit-runner-0.0.0-1.x86_64.rpm
install -d $UNITS/multi-user.target.wants
ln -s $UNITS/webkit-runner.service $UNITS/multi-user.target.wants/webkit-runner.service
ok i -U "$new"
[ ! -e $UNITS/webkit-runner.service ] && [ -f $VENDOR ] || fail "the unit did not move"
called "reenable webkit-runner.service"
operator_files_intact "$sum"
