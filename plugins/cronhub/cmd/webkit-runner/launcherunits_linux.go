package main

// The unit files of the task launcher, as shipped in packaging/ (TestLauncherUnitTextsMatchPackaging keeps them equal).

const launcherSocketText = `# cronhub-task-launcher: the only CronHub process that talks to systemd (docs/architecture/managed-scripts.md 4.4, D10).
# Installed and enabled by webkit-runner setup only when runner.json opts in to managed scripts or root.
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
User=root
Group=root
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
SystemCallFilter=@system-service
SystemCallErrorNumber=EPERM
UMask=0077
Restart=on-failure
RestartSec=5s
`
