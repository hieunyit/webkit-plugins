#!/usr/bin/env bash
# LAB ONLY, runs INSIDE the VM as root: lab/r3r4/proofs.sh + lab/vm/extra-proofs.sh (appended) with the same helpers.
#   run-proofs.sh /results [R01 .. V6]
set -u
export PATH=/usr/local/bin:$PATH   # sudo secure_path on RHEL has no /usr/local/bin
D=/opt/lab-vm
head -n -1 /opt/lab-r3r4/proofs.sh > /tmp/proofs-all.sh      # drop the final 'echo === done'
cat $D/extra-proofs.sh $D/memory-proofs.sh >> /tmp/proofs-all.sh
[ ! -f /opt/lab-p3/body.sh ] || cat /opt/lab-p3/body.sh >> /tmp/proofs-all.sh   # Phase 3 proofs (lab/phase3/body.sh), skip cleanly until 3A-3C exist
 echo 'echo "=== done"' >> /tmp/proofs-all.sh
exec bash /tmp/proofs-all.sh "$@"
