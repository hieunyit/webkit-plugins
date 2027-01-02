# Design: one-line runner install

**Status:** Implemented: PRs 0 to 5 are done (the demo and the install E2E are PR 5); PR 6, the VM lab report, is done as an evidence-mapping report ([lab report](../lab/runner-oneline-install-lab-2027-01-01.md)), not as new VM runs: its checklist is not closed, and the gaps are `ls -Z` and AVCs, an expired token then Re-enroll, `install.sh --upgrade`, removal and the §6.3 reset on a VM, plus `install.sh` on Rocky 9 (SELinux enforcing) and Ubuntu 22.04 with the current tree. The owner accepted the recommended defaults of §12 on 2027-01-01. Revised
2027-01-01 for the current system; first written 2026-12-28.

**Base:**
- webkit-plugins `origin/master@6a7405e` (PR #118 merged);
- plugin version `0.6.0`;
- Webkit pin `v1.0.1-0.20261231164335-b202fa561ec3` (`b202fa5`; still valid at `a4c308a`).

**Depends on:** the runner deb/rpm packages and `scripts/build-runner-packages.sh`. PR #100 was taken over as PR #117,
which is merged (§11, PR 0). The `postinst` process check after a Phase 3 restart (`verify_runner_process`, PR #118) is
merged. The HTTPS demo stack (PR #103, a server CA and a machine CA) is merged.

**What changed since 2026-12-28:**

| Change | Where | Effect on this design |
| --- | --- | --- |
| Registering a runner no longer uses a service account. The core manages the runner identity. | Webkit #219, plugin PR #111 | The token is minted inside CronHub's bind or re-enroll transaction, from a `module.EnrollmentIntent` (§2). The dialog asks for name, environment and reason only. |
| `enrolled_by` is stored and shown by name. | PR #111, PR #116 (`users_public`) | The installer adds nothing here. The registering human is recorded when the token is minted, not when the host installs (§2.4). |
| Backward compatibility is removed. | PRs #104–#110 | No drain exit 5, no "drain-capable" marker, no pre-0.6 `attempt.json`, no protocol step-down. The installer and the `postinst` it reuses know only the current runner (§6, §7). |
| There is a protocol floor. | PRs #110, #114 | A heartbeat below the floor gets 422 `runner_protocol_too_old`. The served package always meets the floor of the server that serves it (§7). |
| A deleted workspace revokes its runners and answers 404 to writes. | Webkit #223 (the core revokes the credentials and refuses a missing group), PR #116 (`GroupScope()`, `scope.deleted`, `requireLiveScope`) | Register and re-enroll are impossible on a deleted workspace. A command minted before the deletion fails at enrollment (§8). |

## 0. Goal and owner decisions

After **Register runner** (or **Re-enroll**), the dialog shows one command. Pasted on the runner host, the command:

1. downloads the runner over HTTPS;
2. installs it;
3. writes `runner.json`;
4. enrolls with the one-time token;
5. enables and starts the service.

There is no git clone and no build on the host. The flow is GitLab Runner's, with the URL and the token as arguments; the script is downloaded to a file and then
run with `sudo sh`, not piped (§5).

Owner decisions (2026-12-28), checked against this revision:

- **Security level:** "don't over-secure, GitLab level is enough." This is practical security, with no over-hardened UX:
  - no script hash in the command;
  - no extra caps on downloads beyond Webkit's rate limiting.
- **Served by the CronHub server itself.** There is no GitHub Release and no deb/rpm repository.
  - All four packages are embedded: deb and rpm, for amd64 and arm64.
  - The extra ~20–28 MB in the image is accepted.
- **The token goes in the command**, as an argument. It is the core's one-time enrollment token, valid for 10 minutes
  (§2).
- **TLS:**
  - With a trusted certificate, the command needs nothing extra.
  - With a self-signed certificate or a private CA, the command adds `--ca-sha256`: the SHA-256 of the CA certificate's DER.
    It uses `curl -k` (or `wget --no-check-certificate`) only to fetch `ca.pem`. The command checks that file's
    fingerprint inline, then fetches `install.sh` with `--cacert`, so no unverified code runs (§5).
- **No offline signing.** This is an accepted risk (§9).
- **A fresh host goes straight to the final privilege phase:** Phase 3 when the release contains it. An existing host keeps
  one phase per `postinst` run. Unlisted distributions are refused, and there is no `--force`.
- **Public install routes are ON by default**, like GitLab's public packages. Admins can switch them off with the plugin
  setting `cronhub.install_public`.
- **Smaller defaults:**
  - a `wget` variant;
  - a re-run on an enrolled host exits 0 with a message;
  - the UI upgrade command comes in a later version.

**Webkit core changes required: none.** Every PR in §11 is plugin-only. Optional core follow-ups are listed in §11.3.

## 1. Platform facts (Webkit `b202fa5`, still valid at `a4c308a`)

| Fact | Source | Consequence |
| --- | --- | --- |
| A plugin may register `module.Public()` routes, but only ones listed under `capabilities.public_routes` (method, path relative to `/api/v1`, a reason for each). | `go/module/plugin.go` (`PublicRoutes`, `AllowsPublicRoute`), `go/internal/plugins/verify.go` | Anonymous downloads need no core change. The new capability changes the approval hash (§11.2). |
| A plugin reads only the settings it registers through `Module.Settings()` (`SettingDef`), and each registered key must match `capabilities.settings`. Admins edit them through `PATCH /api/v1/plugins/{plugin_id}/settings`. | `go/internal/plugins/seal.go` (`pluginSettings`), `verify.go`, `go/internal/plugins/api.go` | The three `cronhub.install_…` settings need `capabilities.settings`. `MatchCapability` matches an exact name, `*`, or a trailing `.*` or `:*`. `cronhub.*` would cover the keys, but it would also admit every later `cronhub.` setting without a re-approval, so the keys are listed one by one. That also changes the approval hash. |
| An isolated plugin may not read host files or the environment. `go:embed` and `http.ServeFileFS` on an `embed.FS` are allowed. Build-constrained files are forbidden. | `tools/webkit-plugin/analyzer/pluginlint/pluginlint.go` | The packages are embedded. A mounted directory would need a core capability. |
| Plugin routes have the tier deadline (`limits.timeout: 30s`) unless they are `Streaming()`, which also lifts the server write deadline. The core's per-IP `RegularAPIRule` wraps every `/api/v1` route. `WrapHTTP` then applies one token bucket and one concurrency pool per plugin, shared by all its routes: tier `standard` gives 500 requests/s (burst 1000) and **64 requests in flight**, and a full pool answers 503 `plugin_unavailable`. | `go/internal/plugins/isolate.go` (`WrapHTTP`), `go/internal/plugins/plugins.go` (tier defaults), `go/module/router.go`, `go/webkit/serve.go` | Package routes are `Streaming()`. Anonymous downloads share the pool with every CronHub route, runner heartbeats included, so a stalled reader must not hold a slot: each write gets an idle deadline (§4). Rate limiting is left to the core; there is no download cap. |
| The plugin cannot see the TLS certificate or `app.base_url`. | `go/module/deps.go` | The origin and the CA come from plugin settings. |
| The core mints the enrollment token in `Machines.CreateEnrollmentInTx`. The token is `wken_` plus 43 characters, the TTL is **fixed at 10 minutes**, and only the token's hash is stored. Minting needs the machine CA to be configured and a transactional replay (the `Idempotency-Key` of the bind or re-enroll). | `go/module/machines.go`, `go/internal/core/auth/machine_tx.go` | The plugin cannot change the TTL (§12, Q3). |
| `POST /api/v1/auth/machine-enrollments` needs TLS terminated by the Webkit process (`r.TLS`), no session cookie, `Authorization: Bearer wken_…` and `{plugin_id, runner_id, csr_pem}`. It answers a 24 h client certificate, a `wkmt_` token, `scope_id`, `env` and `generation`. Every refusal is the same 401. | `go/internal/core/auth/machine_credentials.go` (`ExchangeMachine`) | `install_origin` must be the TLS endpoint of Webkit itself, not a TLS-terminating proxy. The installer cannot tell why enrollment failed (§6). |
| The exchange and every later machine request require the credential's group to still exist. | `machineBindingSQL` in `machine_credentials.go` | A token minted for a workspace that is then deleted cannot be used (§8). |
| The runner needs an `https` origin and TLS 1.3, and ignores proxies. `ca_file` replaces the system roots. `enroll --token -` reads the token from stdin. `enroll` overwrites `credentials.json`. It checks that the `scope_id` and `env` in the reply match `runner.json`. | `cmd/webkit-runner/api_linux.go`, `main_linux.go` (`readEnrollmentToken`), `enroll_linux.go` | The pinned CA becomes `ca_file`. `runner.json` must carry the same scope and environment as the binding. |
| `postinst` skips `setup` and the phase flips while `runner.json` is missing. | `cmd/webkit-runner/packaging/postinst` | The installer writes `runner.json` before it installs the package. |

## 2. Enrollment token (no service account)

### 2.1 Who mints it

A user who holds **`cronhub:manage` on the workspace** mints the token, with **Register runner** (`POST
/cronhub/runners?scope_id=…`: name, env, reason) or **Re-enroll** (`POST /cronhub/runners/{id}/reenroll`: reason, `If-Match`).
Both requests need an `Idempotency-Key`.

Inside that one CronHub transaction, `changeRunner` in `backend/control_binding.go` does the following:

1. It checks that the actor is a user. A machine or service actor is refused with `permission_denied`.
2. For bind, it validates the name and env, creates the `cronhub.runners` row and picks the new runner id.
3. For re-enroll, it locks the binding, checks the version, and calls `RevokeInTx` on the old credential.
4. It calls `Machines.CreateEnrollmentInTx` with this intent:

   ```go
   module.EnrollmentIntent{
       Human:    module.HumanIntent{Permission: "cronhub:manage", Scope: &module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: scope}, RequireElevated: true},
       RunnerID: runnerID,
       Env:      env,
       Protocol: "1",
   }
   ```

   The core checks the human proof: `cronhub:manage` on exactly that scope. An elevated session is asked for only when the
   deployment sets `policies.step_up`. The core then writes the pending machine credential in the same transaction, with a
   new generation from `core.machine_generation`.
5. It writes `cronhub.runner_bindings` with `enrolled_by = actor.ID` and the new `generation`. For re-enroll it also
   clears `revoked_at` and `disabled_at` and resets the catalog, capabilities and profile.

There is no service account, no role and no role binding. The credential **is** the runner's identity: it holds exactly
`cronhub:runner` on that workspace until one of these happens:
- CronHub revokes it (Revoke, Disable or Re-enroll);
- it expires;
- the operator disables the plugin;
- the workspace's group is deleted.

### 2.2 What the token is and what it can do

- **Form:** `wken_` plus 43 URL-safe characters (32 random bytes).
- **Storage:** the core stores only its SHA-256.
- **Disclosure:** the reply to bind or re-enroll (`enrollment_token`, `expires_at`) carries it once. CronHub's mutation
  receipt drops it, so an idempotent replay answers **without** a token. The dialog then shows `runner.tokenReplayed` and
  **must not build a command**.
- **Scope:** one runner id, on one workspace, with one environment and protocol `1`. A runner id stays bound to its first
  workspace, environment and protocol. The command's `--group` and `--env` therefore come from the binding, never from
  user input.
- **TTL:** 10 minutes from the mint, fixed in the core.
- **One-time:** the exchange replaces the token's hash with the machine credential's hash, so a second use fails.
- **What it grants:** only the exchange. It authenticates no CronHub route. A stolen, unused token lets someone enroll
  *as that runner* within the 10 minutes (§9).

### 2.3 How the installer uses it

The installer never sends the token to a CronHub route, and no URL carries it. The installer hands it to the runner on
stdin: `webkit-runner enroll --token - --config /etc/webkit-runner/runner.json`.

The runner then:
1. generates a P-256 key;
2. posts `{plugin_id: "cronhub", runner_id, csr_pem}` with `Authorization: Bearer wken_…` to
   `/api/v1/auth/machine-enrollments` over TLS 1.3 (the pinned CA, or the system roots);
3. checks that the reply's `scope_id` and `env` match `runner.json`;
4. writes `credentials.json` to the state directory.

The core audits `auth.machine_issued`, with the runner as the actor. The credential lives 24 hours. The server accepts a
renewal once less than 12 hours are left, and the runner renews over mTLS (`/api/v1/auth/machine-renewals`) once less than
11 hours are left, so about every 13 hours.

### 2.4 `enrolled_by`

`enrolled_by` is the user who minted the token: the human of the bind or re-enroll transaction, not whoever ran the command
on the host.
- Re-enroll overwrites it with the re-enrolling user.
- `GET /cronhub/runners` shows it by name (`enrolled_by_name`, read through `users_public`). The name is null when the user
  no longer exists; `enrolled_by` keeps the id.
- It is for display only. Disabling that user does not stop the runner.

The install is anonymous. The token alone identifies the binding, so the installer adds nothing to `enrolled_by` or to the
audit trail. Who ran the install is in the host's sudo log.

## 3. Artifacts

- **Built:** `scripts/build-runner-packages.sh VERSION plugins/cronhub/backend/runnerdist` (PR #117) builds the four
  packages and `SHA256SUMS` reproducibly (same commit, version and Go toolchain).
  - It needs `go` and the Go module proxy (for the pinned nfpm).
  - The CI packages job (`.github/workflows/test.yml`) runs it, and so do `scripts/compose-test.sh` and
    `E2E_INSTALL=1 scripts/e2e.sh` (PR 5, through `scripts/lib/install-demo.sh`) into a temporary directory that they copy into the staged plugin. The image build must run
    it before `deploy/Dockerfile`.
  - PR 3 (§11) adds one step to it: copy the installer template, `cmd/webkit-runner/packaging/install.sh`, next to the
    packages and list it in `SHA256SUMS`.
- **Embedded:** `//go:embed all:runnerdist`.
  - Only `runnerdist/.keep` is committed. The packages, the template copy and `SHA256SUMS` are gitignored, so no binary is
    committed.
  - Do not name the directory `dist`: Webkit's `.dockerignore` drops `**/dist`.
  - The staging step copies the plugin with `tar`, so untracked packages reach the build. A production build from
    `git archive` would drop them; PR 3 documents the build step.
- **Checked at `New()`:** the plugin checks the files against `SHA256SUMS`, and the package version against `plugin.yaml`'s
  `version`. If anything is missing or inconsistent, `available` is false and the dialog shows the token-only dialog of
  today. The plugin keeps running.
- **Why packages and not a bare binary:** the `postinst`, `prerm` and `postrm` of PR #117 then work unchanged:
  - the needrestart rule;
  - the restart through the drain probe, and the Phase 3 process check after it (`verify_runner_process`, #118);
  - the Phase 2/3 flips;
  - the SELinux file contexts.

  Upgrade and removal go through apt or dnf. A served `.deb` or `.rpm` file is not a repository.
- **Version lockstep:** the server offers only its own release, which also meets its own protocol floor (§7). This matches
  "server first, then runners".

## 4. Endpoints and settings

| Route (under `/api/v1`) | Auth | Content |
| --- | --- | --- |
| `GET /cronhub/install.sh` | Public | The installer, rendered at `New()` with the version, the package names and their SHA-256. |
| `GET /cronhub/install/ca.pem` | Public | Exactly one certificate: the CA from the setting, parsed and re-encoded as canonical PEM from its DER (LF line endings, 64-character lines, no other text), so the command's inline check (§5) hashes the same DER as `info`'s `ca_sha256`. 404 if none is set. |
| `GET /cronhub/install/packages/{name}` | Public, `Streaming()` | Allowlisted names only, served with `http.ServeFileFS` (Range, ETag, `immutable`). Each write of the response gets a fresh idle deadline of about 30 s (`http.ResponseController.SetWriteDeadline`), so a reader that stops reading is dropped and frees its slot of the plugin's 64-request pool (§1). This is not a size, rate or duration cap. |
| `GET /cronhub/install/info?scope_id=…` | `cronhub:manage` on that workspace | `{available, public, runner_version, origin, ca_sha256?}` for the dialog. 404 for an unknown workspace, and for a deleted one through an explicit check: #116 keeps reads of a deleted workspace, and `info` is a read. |

`info` takes `scope_id` because `cronhub:manage` is a scoped permission: the dialog always has the workspace, and the check
matches the one on bind.

**Settings:** registered as `SettingDef`s, and declared by name in `capabilities.settings`: `cronhub.install_public`,
`cronhub.install_origin`, `cronhub.install_ca_pem`. A pattern such as `cronhub.install_*` would match nothing, because
`MatchCapability` expands only a trailing `.*` or `:*` (§1).
- `cronhub.install_public`: boolean, default `true`. When it is false, the three public routes answer 404.
- `cronhub.install_origin`: the HTTPS origin runners use, where TLS is terminated by Webkit itself (§1). When it is empty,
  the UI uses the page origin. The plugin accepts only a bare `https://host[:port]` origin (no path, query, user info or
  shell metacharacters), because the browser pastes it into a root shell command.
- `cronhub.install_ca_pem`: one CA certificate. The plugin computes the DER's SHA-256 itself.

These are plugin-wide settings. The workspace settings at `/cronhub/settings` are a different thing.

The public routes expose the version, the CA certificate and the packages, and none of these is secret. No URL ever carries
the token.

## 5. The command

The UI builds the command from:
- the bind or re-enroll reply (`id`, `enrollment_token`, `expires_at`);
- the workspace id, and the binding's environment;
- `info`.

Without a token (a replayed request), it builds no command.

Register, trusted certificate:

```sh
s=$(mktemp) && curl -fsSL https://cronhub.example.com/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --url https://cronhub.example.com --token wken_… --runner 1b0e… --group 7c41… --env prod
```

Register, self-signed certificate or private CA (the demo stack):

```sh
t=$(mktemp) && s=$(mktemp) && curl -fsSLk https://cronhub.example:8443/api/v1/cronhub/install/ca.pem -o "$t" && [ "$(sed '/^-----/d' "$t" | base64 -d | sha256sum | cut -c1-64)" = 4a7d…90 ] && curl -fsSL --cacert "$t" https://cronhub.example:8443/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --url https://cronhub.example:8443 --ca-sha256 4a7d…90 --token wken_… --runner 1b0e… --group 7c41… --env prod
```

Only `ca.pem` is fetched without verification. The `[ … ] &&` check stops the command before `install.sh` is fetched
when the fingerprint does not match, so nothing runs as root and the token is never handed to unverified code. The
temporary files are left in place (no `; rm`: it would run, and hide the exit status, even after a failed check); they
hold only the public CA and the public installer.

**Why a file and not a pipe.** `install.sh` is downloaded to `$s`, and `sudo sh "$s"` runs only after the download
succeeded. With `curl … | sudo sh`, a failed download (a 404, a reset, or a server that serves another CA, so that the
TLS check of the `install.sh` fetch fails) still starts `sh` on an empty script, and the whole command exits 0 with
nothing installed. The `&&` chain gives the command curl's or wget's non-zero status instead, and `sudo` never runs.

wget variant (the UI has a curl/wget switch):

```sh
s=$(mktemp) && wget -q -O "$s" https://cronhub.example.com/api/v1/cronhub/install.sh && sudo sh "$s" --url https://cronhub.example.com --token wken_… --runner 1b0e… --group 7c41… --env prod
```

- With a pin, the wget variant does the same: `wget -q --no-check-certificate -O "$t" …/install/ca.pem`, the same
  inline check, then `wget -q --ca-certificate="$t" -O "$s" …/install.sh && sudo sh "$s" … --ca-sha256 …`.
- The **Re-enroll** dialog adds `--reenroll`. Without it, the installer finds the local credential of the same runner and
  exits 0 without using the token (§6, step 2), and the new token would expire unused.

**TLS:**
- The command has already checked the pin before `install.sh` runs (above). `install.sh` itself, unchanged, also fetches
  `ca.pem` and checks the DER fingerprint with coreutils only:
  `sed` strips the armor, then `base64 -d | sha256sum`. Colon-separated hex is also accepted. It stores the CA as
  `/etc/webkit-runner/server-ca.pem` (root, 0644).
- From then on, every download uses that CA (`--cacert`, or `--ca-certificate` for wget). So do the runner's enrollment
  and its mTLS (`ca_file`).
- Without `--ca-sha256`, the system CAs are used and there is no `ca_file`.

**Integrity:** `install.sh` checks each package against the SHA-256 written into it. The user does not see this check.

**Tools:** curl or wget, `sh`, coreutils, `systemctl`, and apt-get or dnf. All are present by default on Rocky 8/9,
Ubuntu 20.04–24.04 and Debian 11/12. `openssl` is not needed.

## 6. The installer

`install.sh` is POSIX `sh` and is shellchecked. All its code sits in functions, and `main "$@"` on the last line runs it,
so a truncated download runs nothing. It never prints the token.

1. **Preflight.**
   - It needs root, systemd, `/run/dbus`, `x86_64` or `aarch64`, and a lab distribution (the `postinst` flip list).
     Anything else is refused, with no `--force`.
   - It validates the arguments: an https `--url`, UUIDs, the environment pattern, and a `wken_` token of the right length.
   - It decides whether the host is fresh (§6.1).
2. **Existing install.**
   - **`runner.json` with another `runner_id` or workspace:** refused, because the host belongs to another binding. The
     message prints the manual reset (§6.3).
   - **Same runner id and a credential present:** prints "already enrolled as this runner (credential present locally);
     if CronHub shows it Offline, use Re-enroll", then **exits 0** without using the token. The check is local: after a
     revoke or a deleted workspace, the core has already dropped the credential (§8).
   - **`--reenroll`, with a token from Re-enroll:** the old credential is already revoked by the re-enroll transaction.
     The installer runs the probe `drain --wait --timeout 0`:
     - exit 0: it stops the service and goes on;
     - exit 4 (attempts in flight): a drain cannot finish. An attempt record clears only once its result is reported
       (`inFlight` in `drain_linux.go` counts the files in `attempts/`), and every report on the revoked credential gets
       401. So the installer prints a warning: those runs end `unknown` on the server by lease expiry, and their results
       cannot be delivered. An `unknown` attempt blocks the runner until a manager reconciles it in CronHub. The installer
       then stops the service and goes on (§12, Q6).
     - any other status: it stops without changing anything and prints the status.

     There is no other exit status to handle (no exit 5).
3. **Trust:** the CA pin as in §5, or the system CAs.
4. **Download:** the deb or rpm for the distribution family and architecture, into a temporary directory, checked against
   its SHA-256.
5. **`runner.json`** (root, 0644), written before the package so that `postinst` runs `setup`.
   - Contents: `server`, `runner_id`, `scope_id`, `environment`, `state_dir`, `poll_seconds`, `log_limit_bytes`, `ca_file`
     when pinned, `execution.catalog_exec: "launcher"`, and `tasks: []`. The launcher pin is what makes `postinst`'s
     `setup` install the task launcher units (it installs them only when `runner.json` asks for the launcher); the
     Phase 2 flip that Phase 3 builds on refuses a host without them. Found by the install E2E: without it a fresh host
     stayed on Phase 1.
   - The pin is written on every install, including a container host (LXC, LXD, nspawn). There `postinst` skips the
     flips and the service keeps Phase 1, but catalog entries run through the launcher, the model managed scripts
     already use. A host written by an earlier `install.sh` (no `execution` block) gains no pin on a re-run or an
     upgrade; nothing was released with that form.
   - `--smoke-task` adds `report.health` and installs `report-v1`.
   - An existing file with the same ids is kept as it is.
6. **Package:** `apt-get install -y ./pkg.deb` or `dnf install -y ./pkg.rpm`, skipped if the same version is already
   installed. `postinst` does the rest, as in PR #117.
7. **SELinux:** if it is enabled, `restorecon -RF` on the files the installer wrote. rpm sets the contexts of the package's
   own files.
8. **Enroll:** `printf '%s\n' "$token" | webkit-runner enroll --token - --config /etc/webkit-runner/runner.json` (§2.3).
   The variable is unset afterwards. Under Phase 3, `enroll` re-runs itself as the state directory's owner and hands the
   token over on stdin.
9. **Start:** `systemctl enable --now webkit-runner.service`, then a wait for `is-active`. On a fresh host this is the
   first start of the runner, so `postinst` has not checked the process: its `verify_runner_process` runs only after it
   restarted an active unit. When `20-runner-user.conf` is installed (Phase 3), the installer therefore applies the same
   rule to `MainPID` (all four uids are the `webkit-runner` uid, `CapEff` is 0, `Groups` holds at most its own gid). On a
   mismatch it prints the cause, stops the unit and exits 1. The summary prints the version, the runner id and the
   privilege phase. It also says that the runner shows **Online** in CronHub after its first
   accepted heartbeat.

**Failures:** every step can be repeated. A failed enrollment leaves the package and `runner.json` in place and the service
disabled. The core answers every refusal with the same 401, so the message lists all the causes:
- the token expired (after 10 minutes) or was already used;
- the binding was revoked or re-enrolled since, or the workspace was deleted;
- the plugin is disabled or `pending_approval`;
- `--url` is not the Webkit TLS endpoint.

The fix in every case is to Re-enroll in the UI (or register again if the workspace is gone) and run the new command.

### 6.1 Fresh host: the final phase at once

The installer signals a fresh host to `postinst` with a marker file. dpkg and rpm forward no arguments, and an environment
variable is lost on `dpkg --configure -a`.

- **Fresh** means all of these:
  - the package is not installed;
  - `/var/lib/webkit-runner` does not exist;
  - `/etc/webkit-runner` is absent or empty.
- **Marker:** only on a fresh host, the installer writes `/etc/webkit-runner/fresh-install` (root, 0644), containing
  `/etc/machine-id`.
- **`postinst`** (PR 2, §11) reads the marker with the existing `trusted_file` rules and honours it only if all of these
  hold:
  - the machine id matches;
  - the state directory has no credential and no `attempts/`;
  - the unit is neither active nor enabled.

  It then does the Phase 2 flip and, in the same run, the Phase 3 step when the release contains it. The normal skip
  reasons still apply: a container, an unlisted distribution, an old systemd, an `in_process` pin, `runner-user.disabled`.
- **Consumed once:** `postinst` deletes the marker on every path, and so does the installer's trap. A `postinst` without
  the PR 2 step ignores the marker: the host then takes one phase per run, as before.

### 6.2 Upgrade and uninstall

- **Upgrade:** `install.sh --upgrade --url …` (no token) installs this server's package. `postinst` then runs the drain
  probe as in PR #117:
  - exit 0: it restarts the runner and, on a Phase 3 host, checks the new process (`verify_runner_process`, #118);
  - exit 4: it leaves the old process running and prints the drain command.

  The UI command for upgrades comes in a later version. Runners are never upgraded automatically.
- **Uninstall:** `webkit-runner drain --wait`, then `apt-get remove` or `dnf remove webkit-runner`, with PR #117's
  semantics: the configuration and the state are kept. Then revoke the binding in CronHub. (It is already revoked if the
  workspace was deleted.)

### 6.3 Moving a host to another binding

This applies to a host whose binding was revoked, or whose workspace was deleted, when it should join another workspace or
get a new binding. The installer does not do this itself (no `--replace`; §12, Q1). The refusal message prints the steps:

```sh
sudo webkit-runner drain --wait --config /etc/webkit-runner/runner.json   # or systemctl stop webkit-runner when the credential is gone
sudo systemctl disable --now webkit-runner.service
sudo rm /etc/webkit-runner/runner.json /var/lib/webkit-runner/credentials.json
```

Undelivered results in the state directory belong to the old binding and can never be delivered. The operator removes them
too, after a look. Then run the new command. The package stays installed, so only `runner.json` and the enrollment are
new.

## 7. Protocol floor and capabilities

The packaged runner must pass the server's floor (`backend/protocol_floor.go`) at its first heartbeat. Otherwise the server
answers 422 `runner_protocol_too_old`, records nothing, and the runner never shows Online. The floor is:

- **always:** a `profile`, and `slots/1`, `long_run/1`, `cancel_signal/1`, `catalog_root/1`, `catalog_digest/1`,
  `root_withheld/1`;
- **with `local_schedule/1`:** also `local_overlap/1` and `local_run_as/1`;
- **the binding:** `protocol_version: 1`. This matches the `Protocol: "1"` of the enrollment intent, and a runner id stays
  bound to its first protocol.

The runner of this release sends all of them:
- `advertisedCapabilities` adds the first three;
- `heartbeatBody` always adds `catalog_root/1`, `catalog_digest/1` and `root_withheld/1`;
- the Local pair is added with `local_schedule/1`.

`managed_script/1`, `task_launcher/1`, `catalog_launcher/1` and `memory_max/1` are optional and depend on the host's
configuration and launcher. They are not part of the floor.

The install meets the floor by construction: the server serves only its own release (§3). No compat path exists or is
needed:
- no step-down;
- no pre-0.6 state;
- no drain-capable marker;
- no exit 5 in the drain probe.

A host that keeps an older package after a server upgrade is refused at its heartbeat until `install.sh --upgrade` is run
on it. The runner logs the refusal with its code.

After a re-enroll, the binding's stored capabilities are `{}`. `local_sync` is therefore refused (with the same 422) until
the first accepted heartbeat. The current runner syncs only after one, so this is harmless.

Tests:
- The server's floor literals are already pinned by `TestFloorConstantsPinned` (#115).
- PR 1 adds the runner-side twin: a test in `cmd/webkit-runner` that the heartbeat body of a default `runner.json`, with
  and without `local_schedule`, carries the pinned list.
- The E2E (PR 5) checks that the installed runner's first heartbeat is accepted.

## 8. Workspace deleted

What PR #116 (plugin) and Webkit #223 (core) changed, as it affects the install:

- **No command for a deleted workspace.** The workspace is hidden: it is gone from the picker and from `GET
  /cronhub/scopes`. Bind, re-enroll and every other admin write to it answer 404. `info` is a read, and #116 keeps reads of a deleted
  workspace, so `info` checks for the deletion explicitly and answers 404 too. The dialog never
  opens with a token.
- **A command minted just before the deletion** fails at step 8: the exchange requires the group to exist. The core also
  revokes the group's runner credentials in the deletion transaction. The installer reports the generic enrollment failure
  (§6), and the host keeps the package, `runner.json` and a disabled service. Either remove the package, or reuse the host
  for another workspace (§6.3).
- **An already-installed host** loses its credential at the deletion. What stops and what does not:
  - Central jobs stop at once.
  - A Local-mode runner keeps firing its snapshot offline until `valid_until`, and those runs leave no record. Stop the
    service on the host for an immediate stop (plugin README, workspace-deletion note).
  - A re-run of the install command exits 0 with the "credential present locally" message (§6, step 2), because the check
    is local.
- **The public routes do not depend on any workspace**, so a deletion does not affect them.

## 9. Accepted risks (GitLab level)

- **The token on the command line:**
  - It is visible to local users in `ps` while the install runs (unless `/proc` is mounted with `hidepid`). It stays in the
    shell history and the sudo log. That is harmless only because the token is dead once used or after 10 minutes.
  - It is one-time, valid for 10 minutes, spent within seconds, and bound to one runner id, workspace and environment.
  - A stolen, unused token lets someone enroll as that runner until the binding is revoked. On a real install, "enrollment
    refused" after a token that was never used therefore means: Revoke, then Re-enroll.
  - The runner it enrolls can only do what `cronhub:runner` on that workspace allows.
- **Running a downloaded script as root:** mitigated by HTTPS (with the pin on self-signed servers), the `main` wrapper,
  and the package hashes inside the script. The command downloads `install.sh` to a file and runs it only after the
  download succeeded (§5), so a failed or truncated download, or a server that serves another CA, ends with a non-zero
  status and nothing runs as root. It is not a pipe into `sudo sh`, which would exit 0 on an empty script.
- **`-k` (self-signed only) is no longer an accepted risk.** Only `ca.pem` is fetched without verification. The command
  checks its fingerprint inline, in the user's own shell, before it fetches `install.sh` with `--cacert` (§5), as
  `kubeadm join` checks the CA hash before it trusts anything. An on-path attacker can serve a wrong CA, which fails the
  check, and the command stops before anything runs as root or sees the token.
- **No offline signing (owner decision 2026-12-28):** a compromised server or CronHub admin session gets root on hosts
  installed during the compromise. This is a new trust edge: otherwise the center never sends code to runners. The same
  holds for anyone who can edit the plugin settings: `cronhub.install_origin` and `cronhub.install_ca_pem` decide where
  future commands download from. The core audits setting changes. The packages are reproducible, so `SHA256SUMS` can be
  compared with a CI build of the same commit and version.
- **Public routes:** they expose the runner version, the CA and the packages. The core's per-IP rate rule limits the
  number of requests, not bytes. Anonymous downloads share CronHub's `WrapHTTP` token bucket and its 64-request
  concurrency pool (§1), and `Streaming()` lifts the write deadline. Without more, slow anonymous readers could hold every
  slot and take every CronHub route to 503, runner heartbeats included. The per-write idle deadline (§4) drops a stalled
  reader, so a slot is held only by a download that keeps moving. The owner decided on no download caps, so a fast flood
  of downloads stays limited only by the per-IP rule and the bucket. `cronhub.install_public` can switch the routes off.

## 10. UI, API, i18n, audit

- **API:**
  - Add `GET /cronhub/install/info` (with `scope_id`, `x-permission: cronhub:manage`) and the three public routes
    (`security: []`) to `api/cronhub.openapi.yaml`.
  - Regenerate `frontend/api/schema.*` with Webkit `gen-api`.
  - The bind and re-enroll replies are unchanged; the command is assembled in the browser.
- **UI:** the changes go in `EnrollmentTokenDialog`, which register and re-enroll share
  (`RunnerRegisterDialog`, `RunnersTab`, `useEnrollmentToken`):
  - the command, with a **Copy command** button and the curl/wget switch;
  - `--reenroll` when the dialog comes from Re-enroll;
  - a countdown to `expires_at`, and "expired, use Re-enroll" when it reaches zero;
  - a short warning: one-time, runs as root;
  - the fingerprint, when pinned;
  - the raw token, under "Manual install".

  Other states:
  - If `available` is false: the dialog of today.
  - If `public` is false: the command, plus a notice that one-line installs are off on this server, pointing to the
    `cronhub.install_public` plugin setting.
  - A replayed request (no token): today's `runner.tokenReplayed` notice, and no command.
  - The step-up prompt, when the deployment sets `policies.step_up`, is unchanged.
- **i18n** (en and vi, parity test): `runner.installCommand`, `copyCommand`, `commandCopied`, `installExpiresIn`,
  `installExpired`, `installWarning`, `installFingerprint`, `installDownloader`, `installDisabled`, `installUnavailable`,
  `installManual`.
- **Audit:** no new action.
  - Bind and re-enroll are already audited by CronHub, with the human as the actor.
  - The core audits the credential issue (`auth.machine_issued`, with the runner as the actor) and setting changes.
  - Downloads are anonymous and appear only in the access log.

## 11. Implementation plan

### 11.1 PRs

Each PR below can be reviewed on its own. **None of them needs a Webkit core change.** **Only PR 3 changes the plugin
approval hash.**

| # | PR | Files | Tests | Webkit core | Approval hash |
| --- | --- | --- | --- | --- | --- |
| 0 | **Done:** PR #100, taken over as **PR #117** (merged), plus **PR #118** (merged) | `scripts/build-runner-packages.sh`, `scripts/lib/runner-packages/*`, `cmd/webkit-runner/packaging/nfpm.yaml`, `packaging/pkg/{prerm,postrm,posttrans,copyright}`, `packaging/needrestart.conf`, the `postinst` changes, `postinst_package_linux_test.go`, runner README | its deb, rpm and systemd container suites (`scripts/test-runner-packages.sh`), CI job; #118 adds the post-restart process check (`verify_runner_process`) and its systemd step | none | no (`plugin.yaml` unchanged) |
| 1 | `feat(cronhub)`: `install.sh` | new `cmd/webkit-runner/packaging/install.sh` (the template, with `@VERSION@` and `@SHA256_<pkg>@` placeholders); new `cmd/webkit-runner/install_sh_linux_test.go`; a runner-side floor-literal test; runner README (en, vi), "One-line install" | shellcheck; a harness in the style of `postinst_linux_test.go` with stubbed curl, wget, apt, dnf, systemctl and runner; the cases in §11.4 | none | no |
| 2 | `feat(cronhub)`: fresh-host marker in `postinst` | `cmd/webkit-runner/packaging/postinst` (step 2c reads the marker), `postinst_phase3_linux_test.go`, `freshhost_linux_test.go`, the runner-privilege doc (Q4 exception) | marker honoured; marker refused with a cloned machine id, a credential present, an `attempts/` dir, an enabled unit, a symlink, or a non-root owner; marker deleted on every path; container and `runner-user.disabled` still skip | none | no |
| 3 | `feat(cronhub)`: install endpoints | new `backend/install.go` (embed, rendering, routes, `info`), new `backend/install_settings.go` (`SettingDef`s), `backend/runnerdist/.keep`, `.gitignore`, `backend/plugin.go` (register routes and settings), **`plugin.yaml`** (`public_routes`, `settings`), `api/cronhub.openapi.yaml`, `frontend/api/schema.*`, `scripts/build-runner-packages.sh` (copy the template), README (en, vi) upgrade note with the re-approval, build notes | public routes without a session; allowlisted names only; ETag and Range; the rendered script carries the package hashes and no placeholder; an empty `runnerdist` gives `available: false` and the plugin keeps serving; CA parse and fingerprint (matching `openssl x509 -fingerprint -sha256`); `ca.pem` serves exactly one certificate as canonical PEM re-encoded from the parsed DER, and the command's inline check (`sed '/^-----/d' | base64 -d | sha256sum`) over the served file equals `info`'s `ca_sha256` (also for a setting with extra text, CRLF or a chain, which is refused or reduced to the one CA); a package reader that stops reading is dropped by the per-write idle deadline (`SetWriteDeadline`, about 30 s) and frees its slot, while a slow but moving reader completes; `install_public=false` gives 404 on all three routes; `info` needs `cronhub:manage` on the exact `scope_id`, with 403 without it and 404 for a deleted workspace (reuse the #116 test helpers); `verify` passes with the new capabilities | none | **YES**: `capabilities.public_routes` (3 entries, each with a reason) and `capabilities.settings` (the three `cronhub.install_…` keys, listed one by one) |
| 4 | `feat(cronhub)`: install dialog | `frontend/src/components/EnrollmentTokenDialog.tsx`, `RunnerRegisterDialog.tsx`, `tabs/RunnersTab.tsx`, `hooks/useEnrollmentToken.ts`, new `hooks/useInstallInfo.ts`, `frontend/i18n/{en,vi}.json` | vitest: the curl and wget commands, with and without a pin, and the quoting; the pinned command fetches only `ca.pem` with `-k`/`--no-check-certificate`, checks the fingerprint inline, then fetches `install.sh` with `--cacert "$t"`/`--ca-certificate="$t"`, with no `; rm`; executed in a shell with a wrong pin, it stops before `install.sh` is fetched; `--reenroll` only from Re-enroll; no command on a replay; the countdown and the expired state; the disabled and unavailable states; the token removed from the DOM on close (as today); i18n parity | none | no |
| 5 | **Done:** `test(cronhub)`: demo and E2E | `scripts/compose-test.sh`, `scripts/e2e.sh` (build the packages into `runnerdist` before staging), `scripts/create-test-admin.sh` (set `install_ca_pem` to the server CA, and `install_origin`), new E2E spec, `.github/workflows/test.yml` if needed | register in the UI, then run the command in systemd containers: PR #117's Ubuntu 24.04 image, plus a Rocky 9 systemd image that PR 5 adds; the runner shows Online (its first heartbeat passes the floor); a smoke job runs; a re-run exits 0; a pinned command with a wrong pin (or a server serving another CA) exits non-zero before `install.sh` is fetched, with nothing installed or run as root; Re-enroll with `--reenroll`; a deleted workspace: the command minted before the deletion fails at enroll with the listed causes | none | no (the dev compose auto-approves) |
| 6 | **Done as an evidence-mapping report, not as VM runs:** `docs(cronhub)`: VM lab report | new `docs/lab/runner-oneline-install-lab-<date>.md`, `docs/README*.md` | Rocky 9 (SELinux enforcing) and Ubuntu 22.04: the command from the UI, `ls -Z` with no AVCs, the phase reached (Phase 3 on a fresh host), an expired token followed by Re-enroll, `--upgrade`, removal, the §6.3 reset. **Open VM gaps** (see "Remaining to run on a VM" in [the report](../lab/runner-oneline-install-lab-2027-01-01.md)): everything in this list except the Phase 3 runner itself, which PR #124's VM runs cover without `install.sh` | none | no |

All paths are under `plugins/cronhub/`, except `scripts/`, `.github/` and the root `.gitignore`.

**PR 5 as built:**
- **Demo:** `compose-test.sh` builds the packages into a temporary directory, copies them into the staged plugin's `runnerdist` (the worktree's stays empty) and, once Webkit is healthy, sets
  `cronhub.install_ca_pem` (the demo's **server** CA, the one runners pin: the machine CA only signs client certificates)
  and `cronhub.install_origin`, then checks that `ca.pem`, `install.sh` and a package are served and agree. The core
  settings API needs an elevated MFA session, which a script that only creates an invitation does not have, so the demo
  writes the two rows into its disposable database (`scripts/lib/install-demo.sh`); the E2E uses the real
  `PATCH /plugins/cronhub/settings`.
- **E2E:** `e2e/tests/08-one-line-install.spec.ts`, run by `E2E_INSTALL=1 scripts/e2e.sh` (CI job `install-e2e`) against
  three privileged systemd containers (`docker-compose.install-e2e.yml`: Ubuntu 24.04, Rocky 9 and a second Ubuntu for
  the deleted-workspace case), built from the Dockerfiles of `scripts/lib/runner-packages`. The command is the text of
  the dialog (`install-command`), also rebuilt from `info` and the token with the dialog's own builder and required to be
  identical. The containers are made to look like hosts (as `systemd-host.sh` does), so a fresh install reaches Phase 3.

### 11.2 Order and the approval

```
PR 0 (#117) ──► PR 1 (install.sh) ──► PR 3 (endpoints, re-approval) ──► PR 4 (dialog) ──► PR 5 (E2E) ──► PR 6 (lab)
        └─────► PR 2 (postinst marker) ───────────────────────────────────────────────────┘
```

- **PR 0 is done.** PR #117 (which took over PR #100) is merged. It removed the drain probe's exit-5 branch from
  `postinst` and `prerm`. PR #118 is merged: `postinst` checks the runner process after every Phase 3 restart
  (`verify_runner_process`).
- **PR 1 and PR 2 touch PR #117's files** (`packaging/`, the `postinst` tests). PR 1 and PR 2 can be developed in parallel
  with each other.
- PR 3 embeds the template from PR 1. PR 4 needs PR 3's generated schema. PR 5 needs PR 1–4. PR 2 must be in before PR 5,
  because the E2E checks the phase a fresh host reaches.
- **The re-approval:** after PR 3 is deployed, CronHub is `pending_approval`. While it is pending, `WrapHTTP` gates
  **every** CronHub route, the runner protocol included. Schedule the super-admin approval (Admin > Plugins) together with
  the deploy, or ship the new hash in the deploy's approval snapshot, and apply the runner-lease caution of the README. The
  dev compose auto-approves. `public_routes` and `settings` go in the same PR, so there is a single approval. Any later
  route or setting would need another one.

### 11.3 Webkit core follow-ups (optional, not needed)

If we want any of these, each one is a separate Webkit PR:
- a rate bucket of their own for plugin public routes;
- exposing `app.base_url` and the serving CA to plugins, so the two settings can go away;
- a read-only artifact mount, instead of embedding;
- a configurable enrollment TTL (today 10 minutes, fixed in `machine_tx.go`). Only if the owner asks for it (§12, Q3);
- a reason code on the 401 of the enrollment exchange, so the installer can tell "expired" from "revoked" and "workspace
  deleted". Only if support asks for it (§12, Q4).

### 11.4 Installer harness cases (PR 1)

- arguments: bad URL, bad UUIDs, bad env, a token with the wrong prefix or length;
- a pin mismatch and a package hash mismatch;
- `runner.json` written before the package;
- the wget path;
- a re-run exiting 0 without calling `enroll`;
- a foreign runner id or workspace: refused, with the reset steps printed;
- `--reenroll`: probe 0 stops the service and goes on; probe 4 warns that the in-flight runs end `unknown`, then stops and
  goes on; any other status stops with nothing changed;
- an enrollment failure: package and `runner.json` kept, the service disabled, the causes listed;
- the fresh-host marker written only on a fresh host, and removed by the trap;
- Phase 3 after the first start: a runner process with another uid, a non-zero `CapEff` or a supplementary group stops
  the unit and exits 1 (the stubbed `/proc/<pid>/status` of `verify_runner_process`'s tests);
- the token never in the output or in the environment of the child processes, except `enroll`'s stdin.

### 11.5 Assumptions to check in PR 1 and PR 3

- the package size;
- `http.write_timeout` against a ~7 MB download (`Streaming()` lifts the request and write deadlines, `module/router.go`);
- whether `tasks: []` passes validation;
- whether `setup` works before enrollment;
- what the re-enrolled runner does with the attempt records left in `attempts/` by the revoked credential (§6, step 2):
  whether it reports them under the new generation, or drops them;
- whether production host builds keep untracked plugin files.

## 12. Owner questions and decisions

| # | Question | Recommended default | Decision |
| --- | --- | --- | --- |
| Q1 | Moving a host whose binding was revoked, or whose workspace was deleted, to a new binding: should the installer offer `--replace`? | **No flag.** The installer refuses and prints the three-step manual reset (§6.3). Dropping undelivered results stays a deliberate human act. | Owner accepted the recommended default on 2027-01-01. |
| Q2 | A re-run on a host whose credential was revoked (deleted workspace, Revoke) exits 0, because the check is local. Should it ask the server? | **Keep the local check and exit 0**, with the message "credential present locally; if CronHub shows it Offline, use Re-enroll". A server check would need a new authenticated route or a probe with the machine credential, for little gain. | Owner accepted the recommended default on 2027-01-01. |
| Q3 | The enrollment TTL is 10 minutes, fixed in the core. Is that long enough for the paste-and-run flow? | **Accept 10 minutes.** The countdown shows it, and Re-enroll is one click. A longer TTL needs a core change (§11.3). | Owner accepted the recommended default on 2027-01-01. |
| Q4 | The 401 of the enrollment exchange does not say why. Should we ask the core for a reason code? | **No, for now.** The installer lists the causes (§6). Revisit if support tickets show confusion. | Owner accepted the recommended default on 2027-01-01. |
| Q5 | Should the default `runner.json` of the one-line install enable `local_schedule`? | **No.** The install is Central-only with `tasks: []`. Local mode stays an operator edit of `runner.json`, documented in the runner README. | Owner accepted the recommended default on 2027-01-01. |
| Q6 | `--reenroll` on a host with attempts in flight: the old credential is already revoked, so the runs cannot be reported and a drain cannot finish. Should the installer stop the runner anyway? | **Yes, with a warning.** The runs are already lost to the server (they end `unknown` by lease expiry), and waiting would leave the host stuck. The warning says that an `unknown` attempt blocks its runner until a manager reconciles it (`POST /cronhub/attempts/{id}/reconcile`), so the re-enrolled runner claims nothing new until then. The alternative is to refuse, which leaves the host unusable until someone stops the service by hand. | Owner accepted the recommended default on 2027-01-01. |
