package main

import "strings"

// The unit files of the task launcher, as shipped in packaging/ (TestLauncherUnitTextsMatchPackaging keeps them equal).

const launcherSocketText = `# cronhub-task-launcher: the only CronHub process that talks to systemd (docs/architecture/managed-scripts.md 4.4, D10).
# Installed and enabled by webkit-runner setup when runner.json has catalog entries or opts in to managed scripts or root.
[Unit]
Description=CronHub task launcher socket

[Socket]
ListenStream=/run/cronhub-task-launcher.sock
SocketMode=0600
SocketUser=root
SocketGroup=root
Accept=no

[Install]
WantedBy=sockets.target
`

// launcherSocketTextRunnerGroup is the socket unit of a host whose runner is the user webkit-runner (runner-privilege.md
// 2.3): the socket file is group webkit-runner and mode 0660, so that the runner can connect. Only these two lines and the header comment differ
// from launcherSocketText; the peer check of the launcher (uid 0 or the runner uid, cgroup exactly the runner's) is what
// authenticates. It is shipped as packaging/cronhub-task-launcher-runner-group.socket and written only by
// setup --runner-user (never by plain setup, which keeps writing launcherSocketText).
var launcherSocketTextRunnerGroup = strings.NewReplacer("SocketMode=0600", "SocketMode=0660",
	"SocketGroup=root", "SocketGroup="+runnerUserName, socketHeaderBase, socketHeaderRunnerGroup).Replace(launcherSocketText)

const (
	socketHeaderBase        = "# Installed and enabled by webkit-runner setup when runner.json has catalog entries or opts in to managed scripts or root."
	socketHeaderRunnerGroup = "# Variant for a runner that is the user webkit-runner: written by webkit-runner setup --runner-user (not by plain setup)."
)

const launcherServiceText = `# cronhub-task-launcher: starts, stops, kills and lists cronhub-task-<uuid> units for webkit-runner.service and nothing
# else (docs/architecture/managed-scripts.md 4.4, D10). systemd authorises unit management by uid 0, so the launcher
# needs no capability: CAP_WAKE_ALARM is harmless and lies outside the runner's set, which keeps the launcher from ever
# being readable by the runner through /proc/<pid>/root (its capabilities are never a subset of the runner's). The
# launcher also makes itself non-dumpable at once. Started by its socket; it stays running once started.
[Unit]
Description=CronHub task launcher
Requires=cronhub-task-launcher.socket
After=cronhub-task-launcher.socket

[Service]
Type=simple
ExecStart=/usr/local/bin/webkit-runner launcher --config /etc/webkit-runner/runner.json
# No User= or Group= here, on purpose: a system service runs as root by default. On systemd 255 (Ubuntu 24.04), User=
# (even User=root) with NoNewPrivileges=yes and a seccomp-based setting drops CAP_SETUID from the permitted set. The
# launcher itself never calls setuid or setgid (its bounding set is CAP_WAKE_ALARM only; the task-exec helper of a
# non-root task unit does the drop, in a transient unit that sets no User=). The line is left out so that the units
# stay consistent and nobody adds it back (TestShippedUnitsSetNoUserOrGroup; managed-scripts.md 4.4).
CapabilityBoundingSet=CAP_WAKE_ALARM
AmbientCapabilities=
NoNewPrivileges=yes
PrivateNetwork=yes
RestrictAddressFamilies=AF_UNIX
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ProtectControlGroups=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
MemoryDenyWriteExecute=yes
LockPersonality=yes
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
# Defence in depth (managed-scripts.md 4.4, L3). The launcher needs no device, kernel log, hostname or foreign
# system-call ABI. Minimum systemd: PrivateDevices and SystemCallArchitectures 209 (they apply on every supported host,
# 239 included), ProtectHostname 242, ProtectKernelLogs 244. systemd 239 to 241 ignore both newer keys and 242 and 243
# ignore ProtectKernelLogs, each with an "Unknown lvalue" warning. Left out on purpose: ProtectClock= drops CAP_WAKE_ALARM from the bounding set, which would leave
# the launcher an empty set, a subset of the runner's; ProtectProc= hides from the launcher (root without
# CAP_SYS_PTRACE) the runner it must identify through /proc/<pid>/cgroup; ProcSubset=pid is not needed by anything the
# launcher reads and is left out until it is proven on systemd 247 and 252 with ProtectKernelTunables and
# ProtectKernelLogs.
PrivateDevices=yes
ProtectKernelLogs=yes
ProtectHostname=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
SystemCallErrorNumber=EPERM
UMask=0077
Restart=on-failure
RestartSec=5s
`
