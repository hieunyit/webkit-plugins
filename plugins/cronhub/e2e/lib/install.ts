import { expect } from '@playwright/test';
import { adminApi } from './cronhub';
import { composeStatus } from './env';
import { readFixtures } from './state';

/** The systemd containers of docker-compose.install-e2e.yml (scripts/e2e.sh with E2E_INSTALL=1). */
export const HOSTS = { ubuntu: 'host-ubuntu', rocky: 'host-rocky', deleted: 'host-deleted' } as const;
export type Host = (typeof HOSTS)[keyof typeof HOSTS];

/** Runs a shell script as root in a host container. The install itself is slow (apt or dnf): the timeout is generous but bounded. */
export function run(host: Host, script: string, timeoutMs = 420_000): Promise<{ status: number; out: string }> {
  return composeStatus(['exec', '-T', host, 'sh', '-c', script], timeoutMs);
}

/**
 * Makes the container a host that the runner treats like a real one, as scripts/lib/runner-packages/systemd-host.sh does:
 * systemd is up, and neither /.dockerenv nor /run/systemd/container says "container" (so `setup` allows the final
 * privilege phase). The commands of the dialog say `sudo`, which a root shell in a container does not have: a shim runs
 * its arguments.
 */
export async function prepareHost(host: Host): Promise<void> {
  await expect
    .poll(async () => (await run(host, 'systemctl is-system-running', 20_000)).out.trim(), { timeout: 90_000, intervals: [1_000], message: `systemd of ${host}` })
    .toMatch(/^(running|degraded)$/);
  // A real host always has a machine id, and the installer's fresh-host marker is keyed on it: make sure the image's
  // systemd has written one (the Dockerfiles drop the machine-id units of the sysinit target).
  const r = await run(host, "rm -f /.dockerenv /run/systemd/container && { test -s /etc/machine-id || systemd-machine-id-setup >/dev/null; } && test -s /etc/machine-id && printf '#!/bin/sh\\nexec \"$@\"\\n' > /usr/local/bin/sudo && chmod 0755 /usr/local/bin/sudo && command -v curl");
  expect(r.status, r.out).toBe(0);
}

/** Every path that the installer leaves on a host, for "nothing is installed" checks (deb and rpm). */
export const NOTHING_INSTALLED =
  'test ! -e /etc/webkit-runner && test ! -e /var/lib/webkit-runner && test ! -e /usr/local/bin/webkit-runner && ' +
  '! dpkg -s webkit-runner >/dev/null 2>&1 && ! rpm -q webkit-runner >/dev/null 2>&1';

/** The admin API reads of a workspace that the install assertions need. */
export async function runnerRow(runnerId: string): Promise<{ last_seen_at: string | null; enabled: boolean } | undefined> {
  const list = await adminApi().ok('GET', `/cronhub/runners?scope_id=${readFixtures().group.id}`);
  return list.items.find((r: { id: string }) => r.id === runnerId);
}

/** The runner has sent a heartbeat the server accepted, after `sinceMs` (one that fails the protocol floor records nothing). */
export async function expectOnline(runnerId: string, sinceMs = 0, timeoutMs = 120_000): Promise<void> {
  await expect
    .poll(
      async () => {
        const r = await runnerRow(runnerId);
        const seen = r?.last_seen_at ? Date.parse(r.last_seen_at) : 0;
        return seen > sinceMs && Date.now() - seen < 90_000 ? 'online' : 'offline';
      },
      { timeout: timeoutMs, intervals: [2_000], message: `runner ${runnerId} never came online` },
    )
    .toBe('online');
}

/** The fields of an install command, read back from the text (it is what the operator pastes). */
export function parseCommand(command: string): { token: string; runnerId: string; groupId: string; env: string; pin: string } {
  const arg = (name: string) => new RegExp(`--${name} (\\S+)`).exec(command)?.[1] ?? '';
  return { token: arg('token'), runnerId: arg('runner'), groupId: arg('group'), env: arg('env'), pin: arg('ca-sha256') };
}

/** The token is nowhere on the host after the install: not in the journal, not in the configuration or state. */
export async function expectNoToken(host: Host, token: string): Promise<void> {
  const r = await run(
    host,
    `journalctl -u webkit-runner --no-pager 2>/dev/null | grep -qF -e '${token}' && exit 1; ` +
      `grep -rqF -e '${token}' /etc/webkit-runner /var/lib/webkit-runner 2>/dev/null && exit 1; exit 0`,
    60_000,
  );
  expect(r.status, `the token is on ${host}`).toBe(0);
}
