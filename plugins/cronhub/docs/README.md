# CronHub documentation

**English** · [Tiếng Việt](README.vi.md)

Documents for people who install and run CronHub exist in English and in Vietnamese, as two separate files: `X.md` is
English and `X.vi.md` is Vietnamese. Decisions, plans and measurements are records and stay in the one language they were
written in, shown in the tables below.

## Guides (both languages)

- [CronHub](../README.md): features, enrollment, local quick check, limits
- [Runner guide](../cmd/webkit-runner/README.md): install, configure, upgrade and roll back the Linux runner
- [Pilot runbook](pilot/ch15-pilot-runbook.md): rollout waves, monitoring, incident playbooks
- [On-call guide](pilot/oncall.md): one page for the person paged at night during the pilot

## Architecture and decisions

| Document | Language |
|---|---|
| [CH00: architecture, boundaries and deployment conditions](architecture/CH00.md) | Vietnamese |
| [CH05: machine identity and elevated sessions](architecture/CH05.md) | Vietnamese |
| [CH11: conditions for opening admin actions](architecture/CH11.md) | Vietnamese |
| [CH12: read-only reporting and MCP summaries](architecture/CH12.md) | English |
| [CH12: incidents, grouped alerts and the Home overview](architecture/CH12-incidents.md) | English |
| [CH13: real runner state](architecture/CH13.md) | Vietnamese |
| [Local (offline) mode](architecture/local-mode.md) | English |
| [Log archive](architecture/log-archive.md) | English |
| [Long runs, overlap policy, root and managed scripts](architecture/managed-scripts.md) | English |
| [Importing schedule observations](architecture/observation-import.md) | Vietnamese |
| [Runner privilege: no setuid capabilities](architecture/runner-privilege.md) | English |
| [One-line runner install (design)](architecture/runner-oneline-install.md) | English |

## Plans

| Document | Language |
|---|---|
| [Work plan](plans/plugin-cronhub.md) | Vietnamese |
| [UI/UX handover](plans/cronhub-ui.md) | Vietnamese |
| [Acceptance and release](plans/cronhub-acceptance.md) | Vietnamese |

## Load and capacity

| Document | Language |
|---|---|
| [Load, HA and rollback thresholds](load/thresholds.md) | English |
| [Load report, re-run 4 (reference for the pilot)](load/report-2026-12-25-rerun4.md) | English |
| [Claim-in-minute re-check at 300 hosts](load/report-2026-12-25-recheck-c20e969.md) | English |
| [Load report, re-run 5](load/report-2026-12-26-rerun5.md) | English |
| [Database pool of 8 at 1 000 hosts](load/report-2026-12-27-e1-dbpool.md) | English |
| [14-hour soak](load/report-2026-12-28-soak.md) | English |
| [14-hour soak with a deletion backlog](load/report-2026-12-29-soak2.md) | English |
| [Claim statement cost](load/report-2026-12-29-claim-plan.md) | English |
| [Audit hash chain on and off at 300 hosts](load/report-2026-12-28-hash-chain.md) | English |
| [Earlier reports and profiles](load/) | English |

## Lab evidence

| Document | Language |
|---|---|
| [Real binaries on seven distributions](lab/r3r4-lab-2026-12-24.md) | English |
| [Task launcher](lab/launcher-lab-2026-12-24.md) | English |
| [Bus denial with the real unit](lab/runner-dbus-deny-2026-12-24.md) | English |
| [Launcher in virtual machines](lab/vm-lab-2026-12-24.md) | English |
| [Catalog tasks through the launcher](lab/catalog-launcher-lab-2026-12-25.md) | English |
| [Phase 3 lab plan](lab/phase3-lab-plan.md) | English |
| [Phase 3 in virtual machines](lab/phase3-vm-lab-2026-12-28.md) | English |
| [Phase 3 on Rocky 9 and Ubuntu 22.04](lab/phase3-vm-lab-2026-12-29-rocky9-jammy.md) | English |
| [Historical: mixed runner and server versions (compatibility removed 2026-12-28)](lab/mixed-versions-2026-12-29.md) | English |
| [Historical: mixed versions, part 2: NULL `runner_id`, replica switch, backfill (compatibility removed 2026-12-28)](lab/mixed-versions-2026-12-28-part2.md) | English |
| [Phase 3 container lab, re-check](lab/phase3-recheck-2026-12-27.md) | English |
| [Phase 3 with the real backend](lab/phase3-real-backend-2026-12-28.md) | English |
| [One-line runner install: what the evidence covers and what still needs a VM](lab/runner-oneline-install-lab-2027-01-01.md) | English |
| [How to run the container lab](../lab/README.md) | English |
| [How to run the VM lab](../lab/vm/README.md) | English |
| [How to run the lab with the real backend](../lab/realcenter/README.md) | English |

## Release and development

| Document | Language |
|---|---|
| [Runner Phase 3 release notes (draft)](release/phase3-notes.md) | English |
| [Review of the Phase 3D code](release/phase3-3d-review.md) | English |
| [Frontend module](../frontend/README.md) | English |
