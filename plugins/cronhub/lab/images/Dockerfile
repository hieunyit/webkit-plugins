# LAB-ONLY: a systemd-as-PID-1 image for the CronHub launcher lab. One Dockerfile, one BASE per target distro.
#   docker build --build-arg BASE=ubuntu:22.04 -t cronhub-lab-ubuntu-22.04 -f images/Dockerfile images/
ARG BASE
FROM ${BASE}
ENV container=docker
RUN set -eux; \
    if command -v apt-get >/dev/null; then \
      export DEBIAN_FRONTEND=noninteractive; \
      if grep -q bullseye /etc/os-release; then \
        echo 'Acquire::Check-Valid-Until "false";' > /etc/apt/apt.conf.d/99lab-eol; \
        printf 'deb http://archive.debian.org/debian bullseye main\ndeb http://archive.debian.org/debian-security bullseye-security main\n' > /etc/apt/sources.list; \
        rm -f /etc/apt/sources.list.d/*; \
      fi; \
      apt-get update; \
      apt-get install -y --no-install-recommends systemd systemd-sysv dbus python3 procps util-linux iproute2 ca-certificates bash acl; \
      rm -rf /var/lib/apt/lists/*; \
    elif command -v dnf >/dev/null; then \
      dnf -y --setopt=timeout=30 --setopt=retries=5 install systemd dbus dbus-daemon python3 procps-ng util-linux iproute shadow-utils findutils acl; \
      dnf clean all; \
    else echo "unsupported base" >&2; exit 1; fi; \
    useradd -m -s /bin/sh labuser; \
    (cd /lib/systemd/system/sysinit.target.wants 2>/dev/null || cd /usr/lib/systemd/system/sysinit.target.wants; \
      ls | grep -vE 'systemd-tmpfiles-setup|systemd-journald|systemd-sysctl' | grep -E 'udev|hwdb|kernel|modules|remount|machine-id' | xargs -r rm -f); \
    systemctl mask getty.target console-getty.service systemd-logind.service 2>/dev/null || true; \
    mkdir -p /etc/webkit-runner /srv/lab-work /opt/lab; chmod 0777 /srv/lab-work
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
