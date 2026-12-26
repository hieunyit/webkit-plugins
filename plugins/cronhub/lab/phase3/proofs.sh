#!/usr/bin/env bash
# LAB ONLY, runs INSIDE a systemd container: the Phase 3 proofs of lab/phase3/body.sh, on top of the stand-in center of lab/r3r4
# (the r3r4 setup block runs first, as in lab/vm/run-proofs.sh: it installs the binary, writes runner.json and credentials, starts
# lab-center and the runner; its R-proofs are skipped because ONLY never names them).
#   proofs.sh /results [BASE-P1 BASE-P2 F3-FIX F4-FIX L255-FIX SOCK-FIX STATE-FIX F3 F4 L255 SOCK STATE-REFUSE MIG ROLLBACK UPGRADE POSTINST POSTINST-W Q4 Q4-W]
set -uo pipefail
if [ -z "${P3_COMBINED:-}" ]; then
  head -n -1 /opt/lab-r3r4/proofs.sh > /tmp/p3-all.sh          # drop the final 'echo === done'
  sed -n '/^# ---- p3-body-begin/,$p' /opt/lab-p3/proofs.sh | tail -n +2 >> /tmp/p3-all.sh
  exec env P3_COMBINED=1 bash /tmp/p3-all.sh "$@"
fi
exit 1  # not reached in the combined script (it starts after the marker below)
# ---- p3-body-begin
P3=/opt/lab-p3; P3U=/opt/lab-p3-units
{
  echo "systemd: $(systemctl --version | head -1)"; echo "kernel: $(uname -r)"; echo "cgroup: $(stat -fc %T /sys/fs/cgroup)"
  grep -h PRETTY_NAME /etc/os-release; /usr/local/bin/webkit-runner 2>&1 | head -1
  echo "feature setup --runner-user: $(webkit-runner setup --help 2>&1 | grep -c runner-user) help lines; migrate-state: $(webkit-runner migrate-state --help 2>&1 | grep -cE -- '-+to-user') help lines"
} >> "$RES/env.txt"
# shellcheck source=body.sh
. "$P3/body.sh"
echo "=== done"
