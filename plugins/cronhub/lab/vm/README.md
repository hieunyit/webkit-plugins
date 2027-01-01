# CronHub VM lab (QEMU, TCG)

LAB ONLY. Boots official cloud images in QEMU without KVM (the lab host is itself a VM) and runs the R3/R4 proofs
(`../r3r4/proofs.sh`, unchanged) plus the VM-only proofs V1, V2, V5, V6 (`extra-proofs.sh`) with the product
`webkit-runner` binary. Report: `docs/lab/vm-lab-2026-12-24.md`; evidence: `docs/lab/results/vm/<vm>/`.

Host prerequisites: docker, qemu-utils (`qemu-img`), cloud-image-utils (`cloud-localds`), go, openssl, ssh/scp
(no sudo, no host qemu, no /dev/kvm). Paths below are relative to `plugins/cronhub/`.

```
docker build -t cronhub-vm-qemu lab/vm                     # ubuntu:24.04 + qemu-system-x86 (no sudo, no host qemu needed)
export VM_WORK=<scratch dir>; mkdir -p "$VM_WORK/img"    # images below go in "$VM_WORK/img", never in git
lab/vm/vm.sh up rocky8                                     # TCG -smp 4 -m 3G; user "lab", throwaway key; 5-7 min
lab/vm/run.sh rocky8 R01 R02 ... R19 V1 V2 V2S V4 V5 V6       # provision, run, collect docs/lab/results/vm/rocky8/
lab/vm/vm.sh down rocky8                                   # remove the container; then rm -rf "$VM_WORK"
```

Images (`vm.sh up` checks these SHA-256 values and fails on mismatch; not committed):

| Image | URL | SHA-256 |
|---|---|---|
| Rocky 8 GenericCloud | https://dl.rockylinux.org/pub/rocky/8/images/x86_64/Rocky-8-GenericCloud-Base.latest.x86_64.qcow2 | e56066c58606191e96184de9a9183a3af33c59bcbd8740d8b10ca054a7a89c14 |
| Rocky 9 GenericCloud (cgroup v2, SELinux) | https://dl.rockylinux.org/pub/rocky/9/images/x86_64/Rocky-9-GenericCloud-Base.latest.x86_64.qcow2 | 4f88f4209de50813d8054ab97309e7169a580206a0c4ea04f375d36c4846d50e (from the official `.CHECKSUM` file) |
| Ubuntu 20.04 cloud | https://cloud-images.ubuntu.com/releases/focal/release/ubuntu-20.04-server-cloudimg-amd64.img | 18f2977d77dfea1b74aee14533bd21c34f789139e949c57023b7364894b7e5e9 |
| Ubuntu 22.04 cloud (cgroup v2) | https://cloud-images.ubuntu.com/releases/jammy/release/ubuntu-22.04-server-cloudimg-amd64.img | 3b788f8261b332ecda073aae2d3eed458b54a824479c045a4902bc4861932143 (from the official `release/SHA256SUMS`) |
| Ubuntu 24.04 cloud (cgroup v2) | https://cloud-images.ubuntu.com/releases/noble/release/ubuntu-24.04-server-cloudimg-amd64.img | ce8aacfc51dca2628edf87901336f21d0443bb9961d8523e727f33d76c2c77e2 (from the official `release/SHA256SUMS`) |

(`latest` and `release` move; the checksums are of the files used.) `run-proofs.sh` runs inside the guest and appends
`extra-proofs.sh` to `proofs.sh` so both share helpers. `pidreuse.py` is the V6 PID-reuse attempt.

Memory policy proofs (M1 to M5, M4S, M7; `memory-proofs.sh`, appended by `run-proofs.sh`): a script claim carries `memory_max`
when `LAB_MEMORY_MAX` (bytes) is set (`labctl.py claim`). M5 needs the launcher of an older commit in `$VM_WORK/stage/bin-old/webkit-runner`
(`run.sh` copies it to `/opt/lab-bin-old` when present). Report: `docs/lab/vm-lab-2026-12-24.md`, "Re-verification 2026-12-25".

Phase 3 VM lab (2026-12-28, `docs/lab/phase3-vm-lab-2026-12-28.md`): `vm.sh` also reads `VM_PREFIX`, `VM_SMP`, `VM_MEM`, `VM_CPUS`, `VM_NICE`, `VM_IMAGE`;
`p3vm-stage.sh` and `p3vm-proofs.sh` run real apt/dnf upgrades, hidepid, reboot, mixed-version and renewal steps in a booted guest.
The steps `hidepid4` and `hidepid5` check the `/proc` check of `setup --runner-user` (finding F3) against real switches and real jobs. They
need a host whose units have a procfs of their own (systemd 247+, kernel 5.8+) and a results directory that `prep` has set up.

A guest can also run against the real backend instead of the stand-in center: [`../realcenter/README.md`](../realcenter/README.md).
