# systemd as PID 1 on Rocky Linux 9, for the systemd-rpm suite of scripts/test-runner-packages.sh (the same as
# systemd.Dockerfile otherwise). The dependencies of the rpm (systemd, dbus, shadow-utils, findutils) are in the image,
# so the suite installs the package with rpm alone. needrestart is not here: Rocky has it only in EPEL.
FROM rockylinux:9
ENV container=docker
RUN dnf -y --setopt=install_weak_deps=False install systemd dbus shadow-utils findutils procps-ng openssl ca-certificates \
 && dnf clean all \
 && (cd /usr/lib/systemd/system/sysinit.target.wants && ls | grep -vE 'systemd-tmpfiles-setup|systemd-journald|systemd-sysctl' | grep -E 'udev|hwdb|kernel|modules|remount|machine-id' | xargs -r rm -f) \
 && systemctl mask getty.target console-getty.service systemd-logind.service
STOPSIGNAL SIGRTMIN+3
CMD ["/usr/lib/systemd/systemd"]
