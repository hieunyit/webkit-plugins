# systemd as PID 1, as lab/images/Dockerfile does it, for scripts/test-runner-packages.sh and the install E2E (curl is what the
# one-line install command needs; Rocky has it).
FROM ubuntu:24.04
ENV container=docker
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends systemd systemd-sysv dbus passwd ca-certificates curl openssl procps needrestart socat \
 && (cd /usr/lib/systemd/system/sysinit.target.wants && ls | grep -vE 'systemd-tmpfiles-setup|systemd-journald|systemd-sysctl' | grep -E 'udev|hwdb|kernel|modules|remount|machine-id' | xargs -r rm -f) \
 && systemctl mask getty.target console-getty.service systemd-logind.service
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
