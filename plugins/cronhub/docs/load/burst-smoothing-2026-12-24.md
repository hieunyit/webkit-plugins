# Runner burst smoothing and the source of `plugin_unavailable` (2026-12-24)

Follow-up to [report-2026-12-24-rerun2.md](report-2026-12-24-rerun2.md), item 3: at 1000 hosts and poll 5 s, 648 claims in the burst got
503 `plugin_unavailable` (D5), 4 UI requests got 503 (D6) and the database was 3 points over R3. Nothing was measured here: this
records the change and what the Webkit code at the pinned ref says. The next load run (`CRONHUB_LOAD_LOADGEN_ARGS="-runner-jitter=false"`
for the old behaviour, default for the new one) is what measures it.

## Where the 503 comes from

Read-only, Webkit `e13b58b0` (`go/internal/plugins/isolate.go`, `WrapHTTP`; `go/internal/plugins/plugins.go`, `Tiers`):

- `plugin_unavailable` is produced by the **host**, in the outermost wrapper of every plugin route, before the plugin handler runs.
  It has two reasons (the `reason` field of the problem): `rate_limit` (token bucket of the plugin: standard tier 500 req/s, burst 1000)
  and `concurrency` (a semaphore of `limits.concurrency` in-flight requests per replica: standard tier 64). CronHub declares only
  `limits.timeout: 30s`, so it has the standard tier.
- Both answers carry `Retry-After`: the concurrency one always 1 s, the rate-limit one the time to the next token (at least 1 s).
- These 503s are not counted as plugin failures (`st != 503` in the breaker accounting), so they never trip the breaker.
- The plugin never sees them and cannot log them. The 648 x 503 at 1000 hosts / 5 s are therefore the concurrency ceiling of 64
  simultaneous requests per replica, hit when the whole fleet claims in the same second.
- The only 503 the plugin emits itself is `unavailable` (a dependency missing, or the wait for the host transaction gate ended). It had no
  `Retry-After` and no log line; it now answers `Retry-After: 1` and logs once a second per process with the allowlisted keys
  `reason`, `method`, `err`, `count` (never the path).

Raising the ceiling is a Webkit-side setting (`limits.concurrency` in the manifest, up to the host `MaxConcurrency`, default 256); this change
does not touch it. It lowers the peak instead.

## What the runner does now (`cmd/webkit-runner`)

| Behaviour | Value |
|---|---|
| First cycle of a process | waits uniform [0, poll) |
| Regular poll | poll x (1 - 0.2 x jitter): never longer than the poll interval, up to 20 % shorter |
| 429 / 503 with `Retry-After` (seconds or HTTP-date) on heartbeat, claim, report | next cycle waits at least the hint (capped at 30 s, plus up to 25 % jitter); the existing backoff still applies when it is longer |
| same on credential renewal | the hint raises the retry delay |
| same on lease renewal | the hint raises the retry delay, but the existing rule stays: never later than half of the lease that is left, so a renewal is never pushed past the lease |
| same on the cancellation check | the checker pauses for the same bounded time |
| A managed-script fetch (Central claim) that fails transiently (network, 408, 429, 5xx) | retried with backoff or Retry-After inside 20 s and the offer expiry; if still failing the attempt is reported `unknown`, never `policy_denied` (nothing ran and nothing is wrong with the policy; `unknown` is what an unconfirmed start already gives) |
| Local sync / report failures | the hint raises the existing backoff |
| In-call credential renewal | total waiting is capped at 40 s (Retry-After included); the rest is the `nextRenew` cooldown, so the main loop keeps heartbeating well inside the 90 s offline threshold |
| Local sync | waits for the first accepted heartbeat of the process, so it inherits the start offset |
| Start offset | taken after the credential renewal check, and ended early by a wake or a drain |
| Invalid, negative, past or over-long header | ignored |

`cmd/cronhub-loadgen` repeats the same numbers for its simulated runners (the runner is `package main`, so the few lines are copied; see
`jitter_test.go`). `-runner-jitter=false` restores the fixed poll and ignores `Retry-After`, for a like-for-like comparison.

Tests (no sleeps, injected clock and jitter): `cmd/webkit-runner/retryafter_linux_test.go`, `cmd/cronhub-loadgen/jitter_test.go`,
`backend/unavailable_log_test.go`.

## Cost of the poll jitter

A poll is shortened by uniform [0, 20 %], mean 10 %, so a steady fleet sends about 1/0.9 = **11 % more claim requests** than a fixed poll
(1000 hosts / 5 s: about 200 to 222 claims/s). That is the price of the property "work is never delayed by more than one poll
interval"; a symmetric jitter (poll x [0.9, 1.1]) would keep the rate but can delay a claim by 10 % of a poll. The one-sided choice is kept
because the D1 and D2 thresholds are about delay; compare R3 in the next run with `-runner-jitter=false` to see the net effect. The
loadgen records `runner_jitter` in `summary.json` (loadgen_version `ch14-2`).
