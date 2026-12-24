# Runner hardening: functional regression, 2026-12-24

Lab-observed on 2026-12-24 with the real `webkit-runner` binary of this branch (amended commit) and the shipped units,
in systemd containers (the `lab/r3r4` harness, container flags of `lab/README.md`, cgroup v2 host, kernel 6.8).
Functional regression only: no exploit or bypass was attempted.

| Distro | systemd | Proofs | Result |
|---|---|---|---|
| Ubuntu 24.04 | 255.4 | R01 R02 R03 R04 R08 H01 | all PASS |
| Rocky 8 | 239 | R01 R02 R03 R04 R08 H01 | all PASS |

- R01 to R08 are the proofs of `lab/r3r4/proofs.sh`: launcher setup, runner start and advertisement, an account
  script end to end, a root script, an OOM kill of an account script.
- H01 (`h01-proof.sh`, appended to a copy of `proofs.sh`, not part of the harness) runs the same check as an account
  script and as a root script. The account script sees no `/run/dbus/system_bus_socket`, still has
  `/run/systemd/journal`, `logger` and `getent`, and `systemctl is-system-running` answers `offline`. The root script
  sees the bus.
- systemd 239 accepts the transient `InaccessiblePaths=`, `TemporaryFileSystem=` and `BindReadOnlyPaths=` of the
  non-root task unit (R03 and H01 pass). It also accepts the `setfs*` names in the runner's `SystemCallFilter=`
  without a parse error. Its only unit messages are "Unknown lvalue" for `ProtectKernelLogs`, `ProtectHostname` and
  `OOMPolicy` (`extra.txt`).

`proofs.jsonl` per distro is the harness output; `extra.txt` holds the effective unit properties and the unit
warnings from the journal. Not covered: cgroup v1 and hybrid hosts, SELinux enforcing, the other supported
distributions, VMs.
