import { execFileSync, spawnSync } from 'node:child_process';

export function required(name: string): string {
  const value = process.env[name];
  if (!value) throw new Error(`${name} is not set; run the suite through scripts/e2e.sh`);
  return value;
}

export const baseURL = (): string => required('E2E_BASE_URL');

/**
 * Runs `docker compose` against the stack scripts/e2e.sh started (its own project name and files). Only
 * subcommands on that project are issued; the script owns teardown.
 */
export function compose(args: string[], input?: string): string {
  const files = required('E2E_COMPOSE_FILES').split(':').flatMap((f) => ['-f', f]);
  return execFileSync(
    'docker',
    ['compose', '--project-name', required('E2E_COMPOSE_PROJECT'), '--project-directory', required('E2E_COMPOSE_DIR'), ...files, ...args],
    { encoding: 'utf8', input, stdio: ['pipe', 'pipe', 'pipe'], maxBuffer: 16 << 20 },
  );
}

/**
 * Like compose(), but a failing command is a result, not an exception: the install E2E asserts on exit statuses.
 * Output is stdout and stderr together, in arrival order per stream (stdout first).
 */
export function composeStatus(args: string[], timeoutMs: number): { status: number; out: string } {
  const files = required('E2E_COMPOSE_FILES').split(':').flatMap((f) => ['-f', f]);
  const r = spawnSync(
    'docker',
    ['compose', '--project-name', required('E2E_COMPOSE_PROJECT'), '--project-directory', required('E2E_COMPOSE_DIR'), ...files, ...args],
    { encoding: 'utf8', timeout: timeoutMs, maxBuffer: 16 << 20 },
  );
  return { status: r.status ?? 255, out: `${r.stdout ?? ''}${r.stderr ?? ''}` };
}

/** Runs SQL as the Webkit superuser of the throwaway test database (fixtures and fast-forwarded clocks only). */
export function sql(statement: string): string {
  return compose(['exec', '-T', 'db', 'psql', '-U', 'webkit', '-d', 'webkit', '-v', 'ON_ERROR_STOP=1', '-At', '-c', statement]).trim();
}

/** Runs a command as root inside the runner container. */
export function runnerExec(cmd: string[], input?: string, detach = false): string {
  return compose(['exec', '-T', ...(detach ? ['-d'] : []), 'runner', ...cmd], input);
}
