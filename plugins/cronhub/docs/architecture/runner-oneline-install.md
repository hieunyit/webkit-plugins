# Design: one-line runner install

**Status:** Proposed (2026-12-28), not implemented. **Base:** webkit-plugins `origin/master@bdddd4f`, Webkit pin `v1.0.0`.
**Depends on:** PR #100 (runner deb/rpm, `scripts/build-runner-packages.sh`), branch `feat/cronhub-demo-https` (the demo
stack serves TLS 1.3 with a server CA and a machine CA).

## 0. Goal and owner decisions

After **Register runner** (or **Re-enroll**), the dialog shows one command. Pasted on the runner host, it downloads the runner
over HTTPS, installs it, writes `runner.json`, enrolls with the one-time token, then enables and starts the service. There is
no git clone and no build on the host. The flow is GitLab Runner's: `curl …/install.sh | sudo sh`, with the URL and the
token as arguments.

Owner decisions, 2026-12-28:

- **Security level:** "don't over-secure, GitLab level is enough". This direction supersedes the stricter first draft:
  - no script hash in the command;
  - the token is an argument (one-time, 10 minutes, dropped after enrollment);
  - no extra caps on downloads beyond Webkit's rate limiting.
- **Served by the CronHub server itself.** No GitHub Release and no deb/rpm repository. All four packages are embedded (deb
  and rpm, amd64 and arm64). The extra 20–28 MB in the image is accepted.
- **TLS:**
  - Trusted certificate: nothing extra.
  - Self-signed or private CA: the command adds `--ca-sha256` (the SHA-256 of the CA certificate's DER) and uses `curl -k`
    for the first fetch only.
- **No offline signing.** This is an accepted risk (§6).
- **Fresh hosts go straight to the release's final privilege phase** (Phase 3 when the release contains it). Existing hosts
  keep one phase per postinst run. Unlisted distributions are refused, and there is no `--force`.
- **Public install routes are ON by default**, like GitLab's public packages. Admins can switch them off with
  `cronhub.install_public`. The owner first chose "off by default"; the "GitLab level" direction flipped it, and the default
  is one line to change.
- **Smaller defaults:**
  - a `wget` variant is offered;
  - a re-run on an enrolled host exits 0 with a message;
  - the UI upgrade command is deferred to a later version.

**Webkit core changes required: none.** Optional core follow-ups are listed in §8.

## 1. Platform facts (Webkit v1.0.0)

| Fact | Source | Consequence |
| --- | --- | --- |
| A plugin may register `module.Public()` routes listed under `capabilities.public_routes`, each with a reason. | `go/module/plugin.go`, `go/internal/plugins/verify.go:46` | Anonymous downloads need no core change. The new capability changes the approval hash, so after the deploy the plugin is `pending_approval`. While it is, `WrapHTTP` gates **every** CronHub route, the runner protocol included, so approve right after the deploy (the dev compose auto-approves). |
| An isolated plugin may not read host files or the environment. `go:embed` and `http.ServeFileFS` on an `embed.FS` are allowed. Build-constrained files are forbidden. | `tools/webkit-plugin/analyzer/pluginlint/pluginlint.go` | Embed. A mounted directory would need a core capability. |
| Plugin routes have a 30 s deadline unless `Streaming()`. The core's per-IP `RegularAPIRule` wraps every `/api/v1` route. | `go/internal/plugins/isolate.go:442`, `go/webkit/serve.go:138` | Package routes are `Streaming()`. Rate limiting is the core's. |
| The plugin cannot see the TLS certificate or `app.base_url`. | `go/module/deps.go` | The origin and the CA come from plugin settings. |
| The runner needs an `https` origin and TLS 1.3, ignores proxies, and `ca_file` replaces the system roots. `enroll --token -` reads stdin. | `cmd/webkit-runner/config_linux.go`, `api_linux.go` | The pinned CA becomes `ca_file`. |
| `postinst` skips `setup` and the flips while `runner.json` is missing. | `packaging/postinst` | The installer writes `runner.json` before it installs the package. |

## 2. Artifacts

- **Built:** `scripts/build-runner-packages.sh VERSION plugins/cronhub/backend/runnerdist` (PR #100) builds the packages
  reproducibly, in the pinned `golang` container when the host has no Go. The compose harness and the CI image build run it
  before `deploy/Dockerfile`.
- **Embedded:** `//go:embed all:runnerdist`. Only `runnerdist/.keep` is committed; the packages and `SHA256SUMS` are
  gitignored, so no binary is committed. Do not name the directory `dist`: Webkit's `.dockerignore` drops `**/dist`. The
  staging step copies the plugin with `tar`, so untracked packages reach the build. A production build that uses
  `git archive` would drop them; PR 2 documents the build step.
- **Checked at `New()`:** the plugin checks the packages against `SHA256SUMS` and the plugin version. If they are missing or
  inconsistent, `available` is false and the dialog falls back to today's token-only dialog. The plugin keeps running.
- **Why packages and not a bare binary:** PR #100's `postinst`, `prerm`, `postrm`, the needrestart rule, the drain-safe
  restart, the Phase 2/3 flips and the SELinux file contexts then work unchanged. Upgrade and removal go through apt or dnf.
  A served `.deb` or `.rpm` file is not a repository.
- **Version lockstep:** the server only offers its own release. This matches "server first, then runners".

## 3. Endpoints and settings

| Route | Auth | Content |
| --- | --- | --- |
| `GET /api/v1/cronhub/install.sh` | Public | The installer, rendered at `New()` with the version, the package names and their SHA-256. |
| `GET /api/v1/cronhub/install/ca.pem` | Public | The CA from the setting, re-encoded from the DER (one certificate, LF line endings). 404 if none. |
| `GET /api/v1/cronhub/install/packages/{name}` | Public, `Streaming()` | Allowlisted names only, served with `http.ServeFileFS` (Range, ETag, `immutable`). |
| `GET /api/v1/cronhub/install/info` | `cronhub:manage` | `{available, public, runner_version, origin, ca_sha256?}` for the dialog. |

**Settings** (`capabilities.settings: ["cronhub.*"]`):

- `cronhub.install_public`: default `true`. When false, the three public routes answer 404.
- `cronhub.install_origin`: the HTTPS origin runners use. When empty, the UI uses the page origin.
- `cronhub.install_ca_pem`: one CA certificate. The plugin computes the DER SHA-256 itself.

The routes expose the version, the CA certificate and the packages, none of them secret. No URL ever carries the token.

## 4. The command

The UI builds it from the bind or re-enroll reply (`id`, `enrollment_token`, `expires_at`), the workspace id, the environment
and `info`.

Trusted certificate:

```sh
curl -fsSL https://cronhub.example.com/api/v1/cronhub/install.sh | sudo sh -s -- --url https://cronhub.example.com --token wken_… --runner 1b0e… --group 7c41… --env prod
```

Self-signed or private CA (the demo stack):

```sh
curl -fsSLk https://cronhub.example:8443/api/v1/cronhub/install.sh | sudo sh -s -- --url https://cronhub.example:8443 --ca-sha256 4a7d…90 --token wken_… --runner 1b0e… --group 7c41… --env prod
```

wget variant (the UI has a curl/wget switch):

```sh
wget -qO- https://cronhub.example.com/api/v1/cronhub/install.sh | sudo sh -s -- --url https://cronhub.example.com --token wken_… --runner 1b0e… --group 7c41… --env prod
```

With a pin, the wget variant adds `--no-check-certificate` and `--ca-sha256`.

**TLS:**
- With `--ca-sha256`, `install.sh` fetches `ca.pem` (insecurely), checks the DER fingerprint with coreutils only
  (`sed` strips the armor, then `base64 -d | sha256sum`; colon-separated hex is also accepted), and stores it as
  `/etc/webkit-runner/server-ca.pem` (root, 0644).
- From then on, every download uses that CA (`--cacert`, or `--ca-certificate` for wget), and so do the runner's enrollment
  and its mTLS (`ca_file`).
- Without `--ca-sha256`, the system CAs are used and there is no `ca_file`.

**Integrity:** `install.sh` checks each package against the SHA-256 written into it. The user does not see this check.

**Tools:** curl or wget, `sh`, coreutils, `systemctl`, and apt-get or dnf, all present by default on Rocky 8/9,
Ubuntu 20.04–24.04 and Debian 11/12. `openssl` is not needed.

## 5. The installer

`install.sh` is POSIX `sh` and shellchecked. All its code sits in functions, and `main "$@"` on the last line runs it, so a
truncated download runs nothing. It never prints the token.

1. **Preflight.**
   - It needs root, systemd, `/run/dbus`, `x86_64` or `aarch64`, and a lab distribution (the postinst flip list).
     Anything else is refused, with no `--force`.
   - It validates the arguments: an https `--url`, UUIDs, the environment.
   - It decides whether the host is fresh (§5.1).
2. **Existing install.**
   - `runner.json` with another `runner_id`: refused (the host belongs to another binding).
   - Same id and a credential present: "already enrolled as this runner, nothing to do", **exit 0**, and the token is not used.
   - `--reenroll` with a token from **Re-enroll**: drains (`drain --wait --timeout 0` must exit 0), stops the service, then
     goes on.
3. **Trust:** the CA pin as in §4, or the system CAs.
4. **Download:** the deb or rpm for the distribution family and architecture, into a temporary directory, checked against
   the SHA-256.
5. **`runner.json`** (root, 0644), written before the package, so that `postinst` runs `setup`.
   - Contents: `server`, `runner_id`, `scope_id`, `environment`, `state_dir`, `poll_seconds`, `log_limit_bytes`, `ca_file`
     when pinned, and `tasks: []`.
   - `--smoke-task` adds `report.health` and installs `report-v1`.
   - An existing file with the same ids is kept as it is.
6. **Package:** `apt-get install -y ./pkg.deb` or `dnf install -y ./pkg.rpm`. This step is skipped if the same version is
   already installed. `postinst` does the rest, as in PR #100.
7. **SELinux:** if enabled, `restorecon -RF` on the files the installer wrote. rpm sets the contexts of the package's own
   files.
8. **Enroll:** `printf '%s\n' "$token" | webkit-runner enroll --token - --config /etc/webkit-runner/runner.json`. The token
   goes over TLS 1.3 to the pinned CA, and the variable is then unset. Under Phase 3, `enroll` re-runs itself as the state
   directory's owner.
9. **Start:** `systemctl enable --now webkit-runner.service`, then a wait for `is-active`. The summary prints the version, the
   runner id and the privilege phase.

**Failures:** each step can be repeated. An expired or used token leaves the package and `runner.json` in place and the
service disabled. Re-enroll in the UI and run the new command.

### 5.1 Fresh host: the final phase at once

The installer signals a fresh host to `postinst` with a marker file. dpkg and rpm forward no arguments, and an environment
variable is lost on `dpkg --configure -a`.

- **Fresh** means:
  - the package is not installed;
  - `/var/lib/webkit-runner` does not exist;
  - `/etc/webkit-runner` is absent or empty.
- **Marker:** only then, the installer writes `/etc/webkit-runner/fresh-install` (root, 0644), containing `/etc/machine-id`.
- **`postinst`** (a small change in PR 3) reads it with the existing `trusted_file` rules. It honours it only if:
  - the machine id matches;
  - the state directory has no credential and no `attempts/`;
  - the unit is neither active nor enabled.

  It then does the Phase 2 flip and, in the same run, the Phase 3 step when the release contains it. The normal skip reasons
  still apply: container, unlisted distribution, old systemd, `in_process` pin, `runner-user.disabled`.
- **Consumed once:** `postinst` deletes the marker on every path. The installer's trap deletes it too.

### 5.2 Upgrade and uninstall

- **Upgrade:** `install.sh --upgrade --url …` (no token) installs this server's package. `postinst` then does the drain probe
  as in PR #100. The UI command for it comes in a later version. Runners are never upgraded automatically.
- **Uninstall:** `webkit-runner drain --wait`, then `apt-get remove` or `dnf remove webkit-runner`, with PR #100's semantics:
  the configuration and the state are kept. Then revoke the binding in CronHub.

## 6. Accepted risks (GitLab level)

- **Token on the command line:** it is visible in `ps`, the shell history and the sudo log while the install runs. It is
  one-time, valid for 10 minutes, spent within seconds, and bound to one runner binding. A stolen, unused token lets someone
  enroll as that runner until the binding is revoked. "Token already used" on a real install therefore means: revoke and
  re-enroll.
- **`curl | sh` as root:** HTTPS (with the pin on self-signed servers), the `main` wrapper, and the package hashes inside the
  script.
- **`-k` on the first fetch (self-signed only):** a MITM could serve another script. The pin protects everything after that
  fetch, including the token. This is accepted, as in `kubeadm join`.
- **No offline signing (owner decision 2026-12-28):** a compromised server or CronHub admin session gets root on hosts
  installed during the compromise. This is a new trust edge: the center otherwise never sends code to runners. Packages are
  reproducible, so `SHA256SUMS` can be compared with the CI artifact.
- **Public routes:** they expose the runner version, the CA and the packages. They are limited by the core's per-IP rate
  rule, and `install_public` can switch them off.

## 7. UI, API, i18n, audit

- **API:**
  - Add `GET …/install/info` and the three public routes (`security: []`) to `api/cronhub.openapi.yaml`.
  - Regenerate `frontend/api/schema.*` with Webkit `gen-api`.
  - The bind and re-enroll replies are unchanged; the command is assembled in the browser.
- **UI:** in `EnrollmentTokenDialog` (shared by register and re-enroll):
  - the command, with a **Copy command** button and the curl/wget switch;
  - a countdown to `expires_at`, and "expired, use Re-enroll" at zero;
  - a short warning: one-time, runs as root;
  - the fingerprint, when pinned;
  - the raw token, under "Manual install".
  - If `available` is false: today's dialog.
  - If `public` is false: the command plus a notice that one-line installs are off on this server, linking to the
    `cronhub.install_public` setting.
- **i18n** (en and vi, parity test): `runner.installCommand`, `copyCommand`, `commandCopied`, `installExpiresIn`,
  `installExpired`, `installWarning`, `installFingerprint`, `installDownloader`, `installDisabled`, `installUnavailable`,
  `installManual`.
- **Audit:** no new action. Bind, re-enroll and the core's machine enrollment are already audited. The core audits setting
  changes. Downloads are anonymous and appear in the access log only.

## 8. Demo, tests, PRs

- **Demo** (on `feat/cronhub-demo-https`): `compose-test.sh` and `e2e.sh` build the packages into `runnerdist` before staging.
  `create-test-admin.sh` sets `install_ca_pem` (the server CA) and `install_origin`.
- **Go tests:**
  - public routes without a session;
  - allowlisted names only;
  - ETag and Range;
  - a rendered script that carries the package hashes;
  - an empty `runnerdist` giving `available: false`;
  - the CA parse and fingerprint, matching `openssl x509 -fingerprint -sha256`;
  - `install_public=false` giving 404;
  - `info` requiring `cronhub:manage`.
- **Installer tests:** shellcheck, plus a harness in the style of `postinst_linux_test.go` with stubbed curl, wget, apt,
  dnf, systemctl and runner. Cases:
  - arguments;
  - a pin mismatch and a package hash mismatch;
  - a re-run exiting 0;
  - re-enroll;
  - a foreign runner;
  - `runner.json` written before the package;
  - the wget path;
  - the fresh-host marker and all `postinst` conditions (cloned machine id, credential present, enabled unit, symlink).
- **Frontend tests:** the command for curl and wget, with and without a pin, and the quoting; the countdown; the disabled
  and unavailable states; i18n parity.
- **E2E:** register in the UI, then run the command in PR #100's systemd containers (Ubuntu 22.04, Rocky 9). The runner
  shows Online, a smoke job runs, and a re-run exits 0.
- **VM lab:** Rocky 9 (SELinux enforcing) and Ubuntu 22.04. The command from the UI, `ls -Z` with no AVCs, the phase
  reached, an expired token followed by re-enroll, `--upgrade`, and removal.

| # | PR | Content | Size |
| --- | --- | --- | --- |
| 0 | PR #100 (open) | Packages and build script. **Merges first.** | — |
| 1 | `docs(cronhub)` | This design. | — |
| 2 | `feat(cronhub)`: install endpoints | Embed, routes, `info`, settings, `plugin.yaml`, OpenAPI and clients, Go tests, build notes. | M |
| 3 | `feat(cronhub)`: `install.sh` | Script template and rendering, curl and wget, the `postinst` marker step, harness, README (en and vi). | M |
| 4 | `feat(cronhub)`: dialog | Command, countdown, notices, i18n, vitest. | S |
| 5 | `test(cronhub)`: demo and E2E | Package build in the harness, settings seed, systemd-container E2E. | S |
| 6 | `docs(cronhub)`: VM lab report | Rocky 9, Ubuntu 22.04. | S |

PRs 2 and 3 can be developed in parallel. PR 4 follows PR 2; PR 5 and the lab come last. Approve the plugin right after
deploying PR 2.

**Optional Webkit core follow-ups** (separate Webkit PR, not needed):
- a rate bucket of their own for plugin public routes;
- exposing `app.base_url` and the serving CA to plugins;
- a read-only artifact mount.

**Assumptions for PR 2 and PR 3 to check:**
- the package size;
- `http.write_timeout` against a ~7 MB download;
- whether `tasks: []` passes validation;
- whether `setup` works before enrollment;
- whether production host builds keep untracked plugin files.
