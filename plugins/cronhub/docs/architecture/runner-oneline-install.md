# Design: one-line runner install

**Status:** Proposed (2026-12-28), not implemented. **Base:** webkit-plugins `origin/master@bdddd4f`, Webkit pin `v1.0.0`.
**Depends on:** PR #100 (runner deb/rpm, `scripts/build-runner-packages.sh`), branch `feat/cronhub-demo-https` (the demo
stack serves TLS 1.3 with a server CA and a machine CA).

## 0. Goal and owner decisions (binding)

After **Register runner** (or **Re-enroll**), the dialog shows one command to paste on the runner host. The command downloads
the runner over HTTPS, installs it, writes `runner.json` (runner UUID, CronHub group UUID, environment, HTTPS origin, CA),
enrolls with the one-time token, then enables and starts `webkit-runner.service`. The host needs no git clone and no build.

- The CronHub server itself serves the runner. There is no GitHub Release and no deb/rpm repository.
- The 10-minute, single-use enrollment token is part of the command. The installer never stores it and drops it after `enroll`.
- With a self-signed or private CA, the command pins the CA's SHA-256 fingerprint (as `kubeadm join` does). With a publicly
  trusted certificate, the system CAs are used.

**Webkit core changes required: none.** Everything below uses `v1.0.0` plugin APIs. §9 lists optional core follow-ups.

## 1. What the platform allows (facts at Webkit v1.0.0)

| Fact | Source | Consequence |
| --- | --- | --- |
| A plugin may register `module.Public()` routes if `plugin.yaml` lists each one under `capabilities.public_routes` with a `reason`. The approved set is intersected with the manifest. | `go/module/plugin.go` (`PublicRoutes`, `AllowsPublicRoute`), `go/internal/plugins/verify.go:46`, `caps.go` | Unauthenticated downloads are plugin-only. The new capabilities change the approval hash, so after the upgrade the plugin is `pending_approval` until an admin approves it (the dev compose auto-approves). While the state is not `enabled`, `WrapHTTP` gates **every** CronHub route, the machine routes included. |
| Plugin code may not read host files or the environment: `os.Open`/`ReadFile`/`ReadDir` outside the temp dir, `http.Dir`, and `os.Getenv` are forbidden. `go:embed` is the documented way to ship static files. `http.ServeFileFS` with an `embed.FS` is allowed. For an `isolated` plugin such as CronHub these findings are errors, not warnings (`Severity`: "core env/config/files"). | `tools/webkit-plugin/analyzer/pluginlint/pluginlint.go` | A mounted artifact directory needs a core change. Embedding does not. |
| Build-constrained files are forbidden. | same | The embed pattern must always match a committed placeholder. A build tag cannot switch embedding on or off. |
| Every plugin route goes through `WrapHTTP`: one token bucket (standard tier 500 rps, burst 1000) and 64 concurrent requests for the whole plugin, plus a 30 s deadline unless the route is `Streaming()`. | `go/internal/plugins/isolate.go:442`, `plugins.go:191` | Downloads share capacity with heartbeats and claims. They must be `Streaming()` and capped inside the plugin. |
| The core's per-actor-or-IP `RegularAPIRule` (`limits.api_per_minute`) wraps every `/api/v1` route, public ones included. | `go/webkit/serve.go:138` | An anonymous client is rate-limited per IP before the plugin sees the request. |
| The access log records the path (`RedactPath`) but not the query string. Reverse proxies usually log both. | `go/internal/platform/middleware/middleware.go:204` | Tokens must never appear in a URL. |
| Plugin settings: declared with `Settings()` and `capabilities.settings`, read through `Deps.Settings`. Changes are audited by the core. | `go/module/module.go:83`, `deps.go:298` | The origin and CA come from settings, because the plugin cannot see the TLS certificate. |
| The runner requires an `https` origin and TLS 1.3. If `ca_file` is set, it **replaces** the system roots. It ignores proxies and redirects. `enroll --token -` reads the token from stdin. | `cmd/webkit-runner/config_linux.go:194`, `api_linux.go:373`, `main_linux.go` | The pinned CA becomes `ca_file`. The installer also ignores proxies (`--noproxy '*'`), so it fails where the runner would fail. |
| `postinst` skips `setup` and the Phase 2/3 flips while `/etc/webkit-runner/runner.json` is missing. | `packaging/postinst`, README "Drain and upgrade runbook" | The installer writes `runner.json` **before** it installs the package. |

## 2. Decision 1: how the server obtains and serves artifacts

**Chosen: embed PR #100's deb and rpm packages (amd64, arm64) and a generated `SHA256SUMS` in the plugin backend.**

- Directory `backend/runnerdist/`. Only `backend/runnerdist/.keep` is committed. `.gitignore` excludes everything else, so the
  rule "never commit binaries" holds. `//go:embed all:runnerdist` always matches `.keep`, so a build without packages still
  compiles.
- `scripts/build-runner-packages.sh VERSION plugins/cronhub/backend/runnerdist` (from PR #100) fills the directory. It is
  reproducible (`SOURCE_DATE_EPOCH`, `GOAMD64=v1`, `GOARM64=v8.0`). Hosts without Go run it in the pinned `golang` container,
  like the README's test command. The host build (CI image, `scripts/lib/stage-webkit.sh`) runs it before `deploy/Dockerfile`.
  The staging step copies the plugin with `tar` and no git filter, so untracked packages reach the build. Webkit's
  `.dockerignore` excludes `**/dist`, so the directory must not be called `dist`. A production host build that copies
  the plugin with `git archive` or `git ls-files` would drop the packages: PR 2 documents the build step for it.
- At `New()` the plugin reads the embedded `SHA256SUMS`, checks it against the files, and builds an allowlist of
  `{name → sha256, size, arch, format}`. Package `version` must equal the plugin's version, otherwise the set counts as
  missing. A missing or inconsistent set gives `available: false`. The UI then falls back to today's manual token dialog.
  The plugin keeps running.
- **Version lockstep:** the server only offers the runner of its own release. This matches the rule "server first, then
  runners" (README "Upgrade notes").

Why packages and not a bare binary: the package's `postinst`, `prerm`, `postrm` and `posttrans`, the needrestart rule, the
drain-safe restart, the Phase 2/3 flips and the SELinux file contexts (rpm applies them) then work exactly as with PR #100. A
bare binary would make `install.sh` a second copy of `postinst` that drifts. A served `.deb` or `.rpm` file is not a
repository: there is no apt/dnf source, no automatic upgrade, and no metadata signing.

| Alternative | Why not (now) |
| --- | --- |
| Artifact directory mounted into the Webkit container and read by the plugin | The analyzer forbids host file access, so this needs a Webkit core capability (for example a read-only `artifacts` mount exposed as an `fs.FS`). That is a separate Webkit PR and gains little over embedding. |
| `Deps.Storage` object, uploaded by an admin after each deploy | A manual step per release, and 16 MB objects (`max_object_mb`). The admin uploads code that is then trusted by every new host, which makes the review question harder. Keep it as a later option for runner releases that are not tied to a server release. |
| GitHub Release, deb/rpm repository | Excluded by the owner. |
| Bare binary plus a tarball with nfpm's layout | Possible fallback if PR #100 does not merge. `install.sh` would then run `/usr/lib/webkit-runner/postinst` itself. Upgrade and removal would lose the package manager. |

**Cost:** the Webkit image grows by four packages. Estimate 4 × 5–7 MB. Measure with the containerised build in PR 2; no Go is
on the design host. Embedded bytes are mapped read-only and are not loaded into the heap. If the size is unacceptable, serve
amd64 only by default (Q5).

## 3. Decision 2: endpoints

All paths are under `/api/v1/cronhub/install/`. Every public route is a `GET`, carries no secret, and does not depend on the
caller.

| Route | Auth | Body | Caching |
| --- | --- | --- | --- |
| `GET …/install.sh` | Public | The installer, rendered once at `New()` from the template, with version and package hashes filled in. | `ETag: "<sha256>"`, `Cache-Control: public, max-age=300` |
| `GET …/ca.pem` | Public | The PEM from setting `cronhub.install_ca_pem`. 404 when empty. | `max-age=300` |
| `GET …/SHA256SUMS` | Public | The embedded sums (for people and for checks out of band). | `max-age=300` |
| `GET …/packages/{name}` | Public, `Streaming()` | Only names in the allowlist. Anything else gets 404 without touching the FS. Served with `http.ServeFileFS`, which supports Range and ETag. | `Cache-Control: public, max-age=31536000, immutable` (the name contains the version) |
| `GET …/info` | `Require("cronhub:manage")`, `AnyScope` | `{available, runner_version, origin, script_url, script_sha256, ca_sha256?, packages:[{name,arch,format,sha256,size}]}` | `no-store` |

- **Exposed publicly:** the runner version (and so the server release), the server CA certificate (public anyway: the TLS
  handshake shows it), and the packages, which hold no secret. Setting `cronhub.install_public` (default `true`, Q1) switches
  the four public routes to 404 for operators who do not want this.
- **Load:** a plugin-internal semaphore (`WithMiddleware`) allows 4 concurrent package downloads per replica. Past that it
  answers 503 with `Retry-After: 2` straight away, so installs cannot use up the 64 shared slots. Per-IP limits come from the
  core rule. `install.sh` retries 429 and 503 with backoff, and so does the curl in the command (`--retry 3` retries 429 and
  503; it honours `Retry-After` only from curl 7.66, so Rocky 8 uses curl's own backoff). PR 2 must check the default
  `http.write_timeout` against a 7 MB download over a slow link; `install.sh` resumes with `-C -` (`Range`).
- **The token never reaches these routes.** Downloads need no authorization, so no URL, query string or header carries the
  token. The token goes only to the existing machine enrollment (core route, POST body, pinned TLS 1.3).
- `ca.pem` is re-encoded by the plugin from the parsed DER: one certificate, LF line endings, 64-column base64. A CRLF PEM
  pasted into the setting would otherwise break the coreutils fingerprint check (GNU `base64 -d` rejects `\r`).
- **Settings** (system scope, `capabilities.settings: ["cronhub.*"]`):
  - `cronhub.install_origin`: the HTTPS origin runners use. Empty means the UI uses `window.location.origin`. Validated with
    the same rules as the runner's `server`.
  - `cronhub.install_ca_pem`: exactly one CA certificate (`IsCA`, not expired). The plugin computes SHA-256 over the DER.
  - `cronhub.install_public` (above).

## 4. Decision 3: command shape and the TLS bootstrap

The UI builds the command from the bind or reenroll reply (`id`, `enrollment_token`, `expires_at`), the workspace id, the
environment and `GET …/info`. Self-signed or private CA (the `-k` and `--ca-sha256` parts are absent with a public certificate):

```sh
 f=$(mktemp) && curl -fsSk --proto =https --tlsv1.3 --noproxy '*' --retry 3 -o "$f" https://cronhub.example:8443/api/v1/cronhub/install/install.sh && echo "9f2c…e1  $f" | sha256sum -c --status && printf '%s\n' 'wken_…' | sudo sh "$f" --origin https://cronhub.example:8443 --runner 1b0e…-… --group 7c41…-… --env prod --ca-sha256 4a7d…90; rm -f "$f"
```

- **Leading space:** with `HISTCONTROL=ignorespace`/`ignoreboth` (the Ubuntu and Debian default `.bashrc`), bash does not save
  the line. Rocky's default `ignoredups` does save it. The UI warning covers that case (§7).
- **The token is never in an argv.** `printf` is a builtin in bash, dash and zsh, so no process has the token on its command
  line. `sudo` and auditd log `sh /tmp/tmp.XXXX --origin … --runner …` without it, and `ps` and `/proc/*/cmdline` do not show
  it. The token travels on the pipe into `install.sh`'s stdin. `sudo` reads its password from `/dev/tty`, not stdin.
  Rejected: `--token wken_…` (visible in `ps` and in the sudo log), and `VAR=… sudo` (in sudo's argv).
- **The script is not piped into `sh`.** It is downloaded to a `mktemp` file (0600, owned by the user, no fixed name in `/tmp`
  that another user could create first), checked against the SHA-256 in the command, and run only on a match. This removes the
  truncated-download risk of `curl | sh`. The script still wraps everything in `main "$@"` on its last line.
- **Why `-k` is safe for the first fetch:** the script is public, and its integrity comes from the hash in the command, not
  from TLS. That hash is shown in the CronHub UI, which the admin reaches over the browser's TLS session: that session is the
  trust root. The script carries the package hashes, so one hash in the command pins the code that runs as root.
- **CA pin (inside `install.sh`):** it fetches `…/ca.pem` with `-k`, then computes the DER fingerprint with coreutils only:
  `sed -n '/-----BEGIN CERTIFICATE-----/,/-----END CERTIFICATE-----/p' | grep -v -- ----- | base64 -d | sha256sum`.
  It compares that with `--ca-sha256`, refuses a file with more than one certificate, and writes the CA to
  `/etc/webkit-runner/server-ca.pem` (root, 0644: the Phase 3 runner user reads it). Every later request uses `--cacert`, and
  `runner.json` gets `"ca_file": "/etc/webkit-runner/server-ca.pem"`, so enrollment and later mTLS trust only that CA. The pin is
  the SHA-256 of the CA certificate's DER. It is the value `openssl x509 -fingerprint -sha256` and browsers show (colons
  dropped; the script accepts both forms). This is what `compose-test.sh` on `feat/cronhub-demo-https` already prints. It
  survives leaf renewal. Rejected: `curl --pinnedpubkey` on the leaf SPKI. It breaks at every leaf renewal or TLS-terminating
  proxy, and the plugin cannot compute it because it never sees the leaf.
- **Public certificate:** there is no `-k` and no `--ca-sha256`, and `runner.json` gets no `ca_file`, so the system CAs are
  used.
- **Tools used:** `curl` (Rocky 8 has 7.61, all others are newer; `--tlsv1.3` needs 7.52), `sh`, `sha256sum`, `base64`, `sed`,
  `grep`, `mktemp` (coreutils on every listed distribution), `systemctl`, and `apt-get` or `dnf`. `openssl` is not required.
  Minimal Debian images may lack `curl`; see Q4.

## 5. Decision 4: what `install.sh` does

`install.sh` is POSIX `sh`. It is shellchecked and never uses `set -x`. It starts with `set -eu`, `umask 022`, `PATH` set to the
system sbin and bin directories, and a `trap` that cleans up.

1. **Preflight. Nothing has changed yet.** It needs root, systemd as PID 1 (`/run/systemd/system`), `/run/dbus` (README:
   otherwise `226/NAMESPACE`), `uname -m` of `x86_64` or `aarch64`, and `/etc/os-release` naming one of the lab distributions
   (the same list as the postinst flip gate: Ubuntu 20.04/22.04/24.04, Debian 11/12, Rocky 8/9). Others are refused (Q3 covers
   an override). It also validates the arguments: UUIDs, the environment against the server's regex, and an origin that is
   https without a path.
2. **Token.** It runs `IFS= read -r token` from stdin, then `exec </dev/null`, so that apt, dnf and systemctl cannot read the
   rest. The token must match `wken_[A-Za-z0-9_-]+`. On an interactive terminal it prompts with `stty -echo`. The token is never
   printed, not even in parts.
3. **Existing install.** If `/etc/webkit-runner/runner.json` exists with another `runner_id`, it refuses: that host belongs to
   another binding (remove it first, §5.3). If the `runner_id` is the same and the state directory holds a credential, it
   refuses unless `--reenroll` is given. With `--reenroll`, the token must come from **Re-enroll**, and if the service is active
   it needs `webkit-runner drain --wait --timeout 0` to exit 0, then stops the service before it enrolls.
4. **Trust.** It sets up the CA pin as in §4, or uses the system CAs.
5. **Download.** It creates a `mktemp -d` directory (0700) and fetches `packages/<name>` for the distribution family (deb if
   `ID`/`ID_LIKE` contains debian, rpm if rhel/fedora) and the architecture. It checks the file against the SHA-256 written into
   the script. A mismatch aborts before any change.
6. **Configuration.** It writes `runner.json` first, so that `postinst` runs `setup` and the flips. If the file is absent: it
   writes a temporary file in `/etc/webkit-runner`, then `install -m 0644 -o root -g root`, then an atomic `mv`. The file has
   `server`, `runner_id`, `scope_id`, `environment`, `state_dir: /var/lib/webkit-runner`, `poll_seconds: 2`,
   `log_limit_bytes: 16384`, `ca_file` when pinned, and `tasks: []` (PR 3 checks that an empty catalog passes validation).
   `--smoke-task` copies `report-v1` from the package's examples to `/usr/local/libexec/cronhub/report-v1` (0755) and adds the
   `report.health` entry from `runner.example.json`. If the file exists with the same ids, it is left as it is (operator edits
   survive). Only `server` and `ca_file` are compared, and a difference is reported, never overwritten silently.
7. **Package.** If the same version is already installed, this step is skipped. Otherwise it runs
   `DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ./pkg.deb` or `dnf install -y ./pkg.rpm`. These
   resolve `systemd`, `dbus`, `passwd` or `shadow-utils`, and `ca-certificates`, which a minimal host normally has, so they work
   offline. **`postinst` does the rest exactly as in PR #100**: directories (`/etc/webkit-runner` 0755, `/var/lib/webkit-runner`
   0700), `setup`, the launcher units, the Phase 2 flip, and the Phase 3 flip in that release. A failing `postinst` (exit 1)
   stops the installer with the package manager's message. Q3 asks whether fresh hosts should get the final phase at once.
8. **SELinux.** On rpm hosts the package applies the file contexts. If `selinuxenabled` succeeds, the installer runs
   `restorecon -RF /etc/webkit-runner /var/lib/webkit-runner /usr/local/libexec/cronhub` after writing its files. The unit runs
   as `unconfined_service_t`, and no policy module is needed.
9. **Enroll.** It runs `printf '%s\n' "$token" | webkit-runner enroll --token - --config /etc/webkit-runner/runner.json`, then
   `unset token`. `enroll` re-runs itself as the state directory's owner under Phase 3 (`asOwner`). The token goes only over
   TLS 1.3 to the pinned CA. Errors are shown as the runner prints them, and the runner never prints the token.
10. **Start.** It runs `systemctl daemon-reload` and `systemctl enable --now webkit-runner.service`, then waits up to 30 s for
    `is-active`. Exit statuses 7 or 8 are reported with the README's explanation. The summary names the version, the runner id,
    the privilege phase (which drop-ins are present), and "check the Runners tab for Online". The token is not in it.

### 5.1 Re-runs, failures, cleanup

| Situation | Behaviour |
| --- | --- |
| Same command again after success | Step 3 refuses: "already enrolled, nothing changed" (exit 0 with `--if-needed`, Q6). The token is spent anyway. |
| Token expired or used | `enroll` fails, the service stays disabled, and the package and `runner.json` stay. Re-enroll in the UI and run the new command: steps 6 and 7 are then no-ops. |
| Download, hash or pin mismatch | Abort before any change on the host. Only the temp directory existed, and the trap removes it. |
| `postinst` fails | The installer stops. Repeat the same command (if the token is still valid) or follow the `postinst` message. |
| Interrupted (Ctrl-C, SSH lost) | The trap removes the temp directory. The token was never on disk. Every step can be repeated. |

The token exists only in the installer's shell variable and in the pipe to `enroll`. It is never in a file, an argv, the
environment of a child, a log or the summary.

### 5.2 Upgrade

`install.sh --upgrade` takes no token and no ids. It downloads the package for this server's version, checks it, and installs
it with apt or dnf. `postinst` then does the drain probe and restarts only if nothing is in flight, as in PR #100. The UI shows
this command (no secret) on a runner whose advertised version is older than the server's (PR 4, optional, Q6). **Runners are
never upgraded automatically from the server** (§6).

### 5.3 Uninstall

This is plain package removal, with PR #100's semantics: `sudo webkit-runner drain --wait`, then `sudo apt-get remove
webkit-runner` or `sudo dnf remove webkit-runner`. `prerm` refuses while work is in flight. The configuration, the state and the
user are kept. `install.sh --uninstall` is not provided. The UI help text adds "revoke the binding in CronHub" and, to free the
host for another binding, `rm -rf /etc/webkit-runner /var/lib/webkit-runner` after the revoke.

## 6. Decision 6: threat model

| Threat | Mitigation | Residual |
| --- | --- | --- |
| Token in shell history | Leading space. Single use, 10 min, bound to one runner binding. Stops working at `enroll` (seconds after paste). UI warning. | On Rocky (`ignoredups`) the history file (0600, the admin's) keeps a spent token. |
| Token in the process list, sudo log or auditd | Never in an argv (§4). Read from stdin, then piped to `enroll --token -`. | A process that can read the admin shell's memory or the pipe already has the admin's uid or root. |
| Token in server or proxy logs | No URL carries it. Downloads are anonymous. Enrollment sends it in a POST body. | None known. |
| Token stolen before use (clipboard, chat, ticket) | TTL, single use, step-up (`RequireElevated`) to create it, UI warning. The real install fails visibly ("token already used"). | The thief enrolls as that runner and gets its assignments, including bodies of managed scripts for the machine, until the binding is revoked. A spent-token failure must be read as a possible theft: revoke and re-enroll. |
| MITM on the first fetch | The script hash comes from the UI. The CA is pinned by hash before any secret is sent. With public certificates, the system CAs are used plus the hash. | A MITM can only make the install fail. |
| Compromised server or UI serves a malicious package and the matching hash | Version lockstep. Reproducible packages (PR #100), so `SHA256SUMS` can be compared with the CI artifact; the UI shows the hashes. Optional out-of-band pin `--sha256 <SHA256SUMS hash>`. No automatic upgrades. | **New trust edge:** so far the center never sends code to a runner (catalog local, managed scripts opt-in). With this feature, a compromised server gets root on hosts installed while it is compromised. Only a signature made with an offline key closes this (Q2). |
| `curl \| sh` truncation or partial execution | Not piped. The file is checked against the hash, then run. `main "$@"` is the last line. | None. |
| Public routes used for DoS | Core per-IP limit, a 4-download semaphore, allowlisted names, embedded bytes (no FS), and `install_public` to switch them off. | Anonymous traffic still takes tokens from the plugin's shared bucket. A core follow-up would give public routes their own bucket (§9). |
| Information exposure | Only the version, the CA and the packages. | Fingerprinting the server version. |
| Session recording on the runner host | None in the installer. The UI warning names it. | With sudo `use_pty` and `log_input` (or `sudo_logsrvd`), sudo relays the piped stdin, and so the token, into its I/O log. `pam_tty_audit` and terminal session recording capture the pasted line. The token is spent within seconds, but the logs keep it. |

## 7. Decision 5: UI, API, i18n, audit

- **API:**
  - `GET /cronhub/install/info` is added to `api/cronhub.openapi.yaml`, together with the four public routes (marked
    `security: []`). Regenerate `frontend/api/schema.d.ts` and `schema.zod.ts` with Webkit `gen-api`.
  - The bind and reenroll replies are **unchanged**. The command is assembled client-side from the reply and `info`, so the
    receipts (which already strip token and expiry) need no new member, and nothing new is stored. A replayed request shows no
    token and so no command, which is the current behaviour (`tokenReplayed`).
- **UI:** extend `EnrollmentTokenDialog`, which already shows the token once and serves both register and reenroll. Do not
  extend `RunnerRegisterDialog`.
  - When `info.available`: a read-only monospace block with the command and a **Copy command** button (the existing clipboard
    and toast pattern). The raw token stays in a collapsible "Manual install" section that links to the README.
  - A countdown to `expires_at`, corrected by the offset from the reply's `Date` header. At zero, the command is replaced by
    "expired, use Re-enroll".
  - A warning: one use only, do not paste it into chat or tickets, it runs as root through sudo, and on hosts without
    `HISTCONTROL=ignorespace` clear the shell history.
  - With a pin, the fingerprint is shown in `AA:BB:…` form, with the hint to compare it with the server CA.
  - The requirements: curl, systemd, the supported distributions, and outbound HTTPS to the origin without a proxy.
  - When not available: today's dialog plus "the server was built without runner packages".
  - An `install_origin` that differs from the page origin is shown, so the admin notices.
- **i18n (en and vi, parity checked by `i18n.test.ts`):** `runner.installCommand`, `copyCommand`, `commandCopied`,
  `installExpiresIn`, `installExpired`, `installWarning`, `installHistoryHint`, `installFingerprint`, `installRequirements`,
  `installUnavailable`, `installManual`, `upgradeCommand`.
- **Audit:**
  - No new action. Bind and reenroll are already audited, and so is the core's machine enrollment. Showing or copying the
    command is client-side and not audited: the token disclosure is the audited event.
  - Setting changes (origin, CA, `install_public`) are audited by the core.
  - Anonymous downloads have no actor: they appear in the access log only, and that log holds no secret.

## 8. Decision 7: demo stack and tests

**Demo** (on top of `feat/cronhub-demo-https`):
- `compose-test.sh` and `e2e.sh` build the packages in the pinned `golang` container into `backend/runnerdist` before
  `stage_webkit_host`.
- After start-up, `create-test-admin.sh` sets `cronhub.install_ca_pem` to `server-ca.crt` and `cronhub.install_origin` to
  `https://${WEBKIT_TEST_PUBLIC_HOST}:${port}`.
- The script prints the CA fingerprint, which it already does.

**Unit tests (Go, backend):**
- The public routes answer with no session and no cookie.
- Unknown package names get 404 without an FS lookup.
- `ETag`, `Range` and `Cache-Control` are set.
- The rendered script is deterministic, and its hash equals `info.script_sha256`.
- An empty `runnerdist` gives `available: false`, and the plugin still starts.
- The CA setting accepts exactly one CA certificate, and its DER SHA-256 equals the `openssl x509 -fingerprint -sha256` output
  of a fixture.
- `install_public=false` gives 404.
- The download semaphore returns 503 with `Retry-After`.
- `info` requires `cronhub:manage`.
- The manifest test lists the public routes and the setting keys.

**Unit tests (installer):**
- Shellcheck.
- A Go harness in the style of `postinst_linux_test.go` runs `install.sh` with `curl`, `apt-get`, `dnf`, `systemctl` and
  `webkit-runner` stubbed through `PATH`. It covers:
  - argument validation, and a token on stdin only;
  - a token on a tty;
  - the token never appearing in argv, files, stdout or stderr (the stubs record argv and environment);
  - a pin mismatch and a hash mismatch aborting before any change;
  - re-run, reenroll and foreign-runner refusal;
  - `runner.json` written before the package step;
  - the cleanup trap.

**Frontend (vitest):**
- The command is composed correctly: `-k` and `--ca-sha256` only with a pin, and shell quoting of every value.
- The countdown and the expired state.
- The copy action.
- The replay case.
- The unavailable fallback.
- i18n parity.

**E2E (compose and Playwright):**
- Register in the UI, read the command, and run it in the systemd container image from PR #100
  (`scripts/lib/runner-packages/systemd.Dockerfile`) for Ubuntu 22.04 and Rocky 9.
- Check that the runner shows **Online**, that a smoke job runs, and that a second run is refused.
- Run once with a wrong pin to check the abort.

**VM lab** (`plugins/cronhub/lab/`, real Rocky 9 with SELinux enforcing, and Ubuntu 22.04):
- The command copied from the UI.
- `ls -Z` and an empty `ausearch -m avc`.
- The Phase 2 and Phase 3 drop-ins, as the release allows.
- An expired token, then a re-enroll.
- `--upgrade` with work in flight (no restart), then a drain.
- Removal, and a check that the token is absent from `~/.bash_history`, `journalctl` and `/var/log/secure` or `auth.log`.
- sudo with `Defaults use_pty, log_input`, to record what its I/O log keeps.
- The report goes in `docs/lab/`.

## 9. Decision 8: work split, order, open questions

| # | PR | Content | Size |
| --- | --- | --- | --- |
| 0 | PR #100 (open) | Packages and build script. **Must merge first.** | — |
| 1 | `docs(cronhub)`: this design | — | ~300 lines |
| 2 | `feat(cronhub)`: install endpoints | `runnerdist` embed and `.keep`, the routes, `info`, settings, `plugin.yaml` (`public_routes`, `settings`), OpenAPI and regenerated clients, Go tests, a README section "Build the host with runner packages". | M, ~600 |
| 3 | `feat(cronhub)`: `install.sh` | Template, rendering, the test harness, README "One-line install" (en and vi). | M, ~600 |
| 4 | `feat(cronhub)`: install command in the dialog | `EnrollmentTokenDialog`, the hook for `info`, i18n, vitest; optional upgrade command. | S–M, ~350 |
| 5 | `test(cronhub)`: demo and E2E | `compose-test.sh` and `e2e.sh` package build and settings seed, the systemd-container E2E. | S, ~250 |
| 6 | `docs(cronhub)`: VM lab report | Rocky 9 and Ubuntu 22.04. | S |

PRs 2 and 3 can be developed in parallel (3 needs only the route paths). PR 4 follows PR 2, and PR 5 and the lab follow all of
them. Every PR gets an Opus review before it is pushed. Approval: the plugin goes to `pending_approval` after deploying PR 2, and runners are offline until an admin approves it.
Approve right after the deploy, or commit an approval snapshot (`approval_mode: git`).

**Optional Webkit core follow-ups (not required, separate Webkit PR):**
- Their own rate bucket for plugin public routes.
- Exposing `app.base_url` and the serving CA to plugins, which would make `install_origin` and `install_ca_pem` optional.
- A read-only artifact mount capability, for runner releases that are not tied to a server release.

**Open questions for the owner:**
1. **Public by default?** Should `install_public` default to `true` (exposes the version, the CA and the packages), or to
   `false` until an admin enables it?
2. **Signing.** Is a server compromise reaching root on newly installed hosts acceptable for the pilot, or do we need an
   offline signing key (minisign or cosign) whose public key is pinned outside the server before production? No signing
   infrastructure exists yet.
3. **Privilege phase of fresh hosts.** Should a fresh host get the release's final privilege phase at install? Nothing is in
   flight, so the installer could run `setup --catalog-launcher` and `setup --runner-user` before the first start. The
   alternative keeps PR #100's "one phase per postinst run" rule, under which a fresh host lands on Phase 2. Should
   distributions outside the lab list get a `--force` option?
4. **Hosts without curl** (minimal Debian): should the UI also offer a `wget` variant, or should curl be a stated requirement?
5. **Image size.** Is about 20–28 MB more acceptable, or should arm64 or rpm packages be off by default?
6. **Scope of v1.** Is the upgrade command in the UI part of v1? Should a re-run of the command exit 0 when the host is
   already enrolled with this id (`--if-needed`)?
7. **Pin format.** Is the SHA-256 of the CA certificate DER (which `openssl` and browsers show) fine, or do you want
   kubeadm's SPKI hash?
