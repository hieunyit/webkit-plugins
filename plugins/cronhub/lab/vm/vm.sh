#!/usr/bin/env bash
# LAB ONLY: boot a cloud image in QEMU (TCG, no KVM) inside a cronhub-vm-* container and drive it over SSH.
#   vm.sh up   <rocky8|rocky9|ubuntu2004|ubuntu2204|ubuntu2404> [extra kernel args]   # overlay disk + cloud-init seed + container, waits for SSH
#   vm.sh ssh  <name> [cmd...]                           # ssh as the lab user
#   vm.sh scp  <name> src... dest                        # scp to lab@vm:dest
#   vm.sh down <name>                                    # stop and remove the container (disk kept until rm -rf $VM_WORK)
# Env: VM_WORK (required: scratch dir; images in $VM_WORK/img, throwaway ssh key $VM_WORK/vmkey, created if missing)
# Images: SHA-256 checked against the values below before the overlay is created; URLs in lab/vm/README.md
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
: "${VM_WORK:?set VM_WORK to the scratch dir (images in \$VM_WORK/img, ssh key \$VM_WORK/vmkey)}"
IMG=$VM_WORK/img
cmd=$1; shift
state() { echo "$VM_WORK/$1.env"; }
case $cmd in
up)
  name=$1; shift; extra="${*:-}"
  case $name in
    rocky8) base=$IMG/Rocky-8-GenericCloud-Base.latest.x86_64.qcow2;;
    rocky9) base=$IMG/Rocky-9-GenericCloud-Base.latest.x86_64.qcow2;;
    ubuntu2004) base=$IMG/ubuntu-20.04-server-cloudimg-amd64.img;;
    ubuntu2204) base=$IMG/ubuntu-22.04-server-cloudimg-amd64.img;;
    ubuntu2404) base=$IMG/ubuntu-24.04-server-cloudimg-amd64.img;;
    *) echo "unknown vm $name" >&2; exit 2;;
  esac
  case $name in
    rocky8) sum=e56066c58606191e96184de9a9183a3af33c59bcbd8740d8b10ca054a7a89c14;;
    rocky9) sum=4f88f4209de50813d8054ab97309e7169a580206a0c4ea04f375d36c4846d50e;;
    ubuntu2004) sum=18f2977d77dfea1b74aee14533bd21c34f789139e949c57023b7364894b7e5e9;;
    ubuntu2204) sum=3b788f8261b332ecda073aae2d3eed458b54a824479c045a4902bc4861932143;;
    ubuntu2404) sum=ce8aacfc51dca2628edf87901336f21d0443bb9961d8523e727f33d76c2c77e2;;
  esac
  echo "$sum  $base" | sha256sum -c --quiet - || { echo "SHA-256 mismatch for $base" >&2; exit 1; }
  d=$VM_WORK/$name; rm -rf "$d"; mkdir -p "$d"
  qemu-img create -q -f qcow2 -F qcow2 -b "$base" "$d/disk.qcow2" 12G
  [ ! -s "$VM_WORK/vmkey" ] && ssh-keygen -q -t ed25519 -N '' -f "$VM_WORK/vmkey"
  cat > "$d/user-data" <<UD
#cloud-config
users:
  - name: lab
    sudo: ALL=(ALL) NOPASSWD:ALL
    shell: /bin/bash
    lock_passwd: true
    ssh_authorized_keys:
      - $(cat "$VM_WORK/vmkey.pub")
ssh_pwauth: false
package_update: false
package_upgrade: false
manage_etc_hosts: localhost
UD
  printf 'instance-id: cronhub-vm-%s\nlocal-hostname: %s\n' "$name" "$name" > "$d/meta-data"
  cloud-localds "$d/seed.img" "$d/user-data" "$d/meta-data"
  port=$((20000 + RANDOM % 20000))
  cname=${VM_PREFIX:-cronhub-vm}-$name
  docker rm -f "$cname" >/dev/null 2>&1 || true
  t0=$(date +%s)
  # -smp 4 -m 3G TCG; kernel args cannot be injected into a cloud image without direct kernel boot, so $extra is applied
  # inside the guest by the caller (grubby / grub.cfg) and the VM is rebooted.
  # VM_PREFIX (container name), VM_SMP/VM_MEM, VM_CPUS (docker --cpus, empty = unlimited), VM_NICE and VM_IMAGE are lab knobs for a busy host
  # (Phase 3 VM lab: cronhub-p3vm, 2 / 3G / --cpus=2 / nice -n 10). Defaults are the 2026-12-24 settings.
  docker run -d --name "$cname" --network host ${VM_CPUS:+--cpus=$VM_CPUS} -v "$d:/vm" -v "$IMG:$IMG:ro" "${VM_IMAGE:-cronhub-vm-qemu}" \
    ${VM_NICE:+nice -n $VM_NICE} qemu-system-x86_64 -accel tcg,thread=multi -cpu max -smp "${VM_SMP:-4}" -m "${VM_MEM:-3G}" -display none -serial file:/vm/serial.log \
    -drive file=/vm/disk.qcow2,if=virtio,format=qcow2 -drive file=/vm/seed.img,if=virtio,format=raw,readonly=on \
    -nic "user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:$port-:22" >/dev/null
  echo "PORT=$port" > "$(state "$name")"; echo "T0=$t0" >> "$(state "$name")"
  for i in $(seq 1 360); do
    if ssh -q -i "$VM_WORK/vmkey" -p "$port" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=5 -o BatchMode=yes lab@127.0.0.1 true 2>/dev/null; then
      echo "ssh up after $(( $(date +%s) - t0 ))s"; echo "BOOT_SECONDS=$(( $(date +%s) - t0 ))" >> "$(state "$name")"; exit 0; fi
    sleep 5
  done
  echo "no ssh after 30 min" >&2; exit 1;;
ssh|scp)
  name=$1; shift; . "$(state "$name")"
  o=(-q -i "$VM_WORK/vmkey" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10 -o ServerAliveInterval=15)
  if [ "$cmd" = ssh ]; then exec ssh "${o[@]}" -p "$PORT" lab@127.0.0.1 "$@"
  else dest=${*: -1}; srcs=("${@:1:$#-1}"); exec scp -r "${o[@]}" -P "$PORT" "${srcs[@]}" "lab@127.0.0.1:$dest"; fi;;
down)
  docker rm -f "${VM_PREFIX:-cronhub-vm}-$1" >/dev/null 2>&1 || true;;
*) sed -n 2,8p "$0"; exit 2;;
esac
