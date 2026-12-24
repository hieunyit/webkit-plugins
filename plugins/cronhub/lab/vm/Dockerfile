# LAB ONLY: QEMU runner image (the host has no qemu and no /dev/kvm; TCG software emulation only).
FROM ubuntu:24.04
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends qemu-system-x86 qemu-utils ca-certificates && rm -rf /var/lib/apt/lists/*
