import { execFileSync, spawn } from 'node:child_process';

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
 * Like compose(), but a failing command is a result, not an exception (the install E2E asserts on exit statuses), and it
 * is asynchronous, so that Playwright can enforce its own test timeout while a slow apt or dnf runs. Output is stdout then
 * stderr. A command that outlives `timeoutMs` is killed and reports status 124.
 */
export function composeStatus(args: string[], timeoutMs: number): Promise<{ status: number; out: string }> {
  const files = required('E2E_COMPOSE_FILES').split(':').flatMap((f) => ['-f', f]);
  return new Promise((resolve) => {
    const child = spawn(
      'docker',
      ['compose', '--project-name', required('E2E_COMPOSE_PROJECT'), '--project-directory', required('E2E_COMPOSE_DIR'), ...files, ...args],
      { stdio: ['ignore', 'pipe', 'pipe'] },
    );
    let stdout = '';
    let stderr = '';
    let timedOut = false;
    const timer = setTimeout(() => { timedOut = true; child.kill('SIGKILL'); }, timeoutMs);
    child.stdout.on('data', (d) => { stdout += d; });
    child.stderr.on('data', (d) => { stderr += d; });
    child.on('error', (e) => { clearTimeout(timer); resolve({ status: 255, out: `${stdout}${stderr}${e}` }); });
    child.on('close', (code) => { clearTimeout(timer); resolve({ status: timedOut ? 124 : (code ?? 255), out: `${stdout}${stderr}` }); });
  });
}

/** Runs SQL as the Webkit superuser of the throwaway test database (fixtures and fast-forwarded clocks only). */
export function sql(statement: string): string {
  return compose(['exec', '-T', 'db', 'psql', '-U', 'webkit', '-d', 'webkit', '-v', 'ON_ERROR_STOP=1', '-At', '-c', statement]).trim();
}

/** Runs a command as root inside the runner container. */
export function runnerExec(cmd: string[], input?: string, detach = false): string {
  return compose(['exec', '-T', ...(detach ? ['-d'] : []), 'runner', ...cmd], input);
}
