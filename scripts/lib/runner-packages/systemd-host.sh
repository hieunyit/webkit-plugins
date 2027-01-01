#!/usr/bin/env bash
# shellcheck source=scripts/lib/runner-packages/common.sh
. "$(dirname "$0")/common.sh"
# A host, not a container: `setup` then refuses the in-process catalog model (exit status 9), and the runner refuses to
# start in it (8). The README's "Install" commands must still end with a running runner. The container was started with
# container= empty; common.sh has checked /.dockerenv already, so the other two signals can go now.
rm -f /.dockerenv
systemd_up
rm -f /run/systemd/container

step "install, then the commands of the README's \"Install\" section, on a host with a catalog entry"
ok apt install /pkg/new/webkit-runner_0.0.2-1_amd64.deb
write_config
mapfile -t commands < <(sed -n '/^### Install$/,/^### Upgrade$/p' /pkg/fixtures/README.md | grep -E '^sudo (/usr/local/bin/webkit-runner|systemctl) ')
[ "${#commands[@]}" -ge 3 ] || fail "commands not found in the README: ${commands[*]}"
for command in "${commands[@]}"; do
  command=${command#sudo }
  command=${command%%  #*}
  case $command in
  *" enroll "*) credentials ;; # needs a center
  *" setup --config "*)
    rc=0
    read -r -a argv <<<"$command"
    "${argv[@]}" >/tmp/out 2>&1 || rc=$?
    [ "$rc" = 9 ] || fail "exit status $rc, want 9: $command"
    ;;
  *)
    read -r -a argv <<<"$command"
    ok "${argv[@]}"
    ;;
  esac
done
settle
[ ! -e /etc/webkit-runner/container ] || fail "setup recorded a container: this case tests nothing"
[ -f $UNITS/webkit-runner.service.d/10-catalog-launcher.conf ] || fail "the Phase 2 switch was not made"
