import { runnerExec } from './env';

const CONFIG = '/etc/webkit-runner/runner.json';
const CA = '/etc/webkit-runner/ca.pem';
const TOKEN = '/run/webkit-runner.enrollment';
const PIDFILE = '/run/webkit-runner.pid';
const LOG = '/var/log/webkit-runner.log';

/** Harmless local tasks: the runner only ever executes catalog entries pinned to a local executable. */
export const TASKS = {
  echo: { id: 'e2e.echo', version: '1.0.0', policyId: 'e2e-policy', policyVersion: '1.0.0', output: 'cronhub-e2e-output-line' },
  hang: { id: 'e2e.hang', version: '1.0.0', policyId: 'e2e-policy', policyVersion: '1.0.0' },
} as const;

function catalog() {
  const common = { executable: '/usr/bin/dash', working_directory: '/', uid: 65534, gid: 65534, capture_output: true };
  return [
    { id: TASKS.echo.id, version: TASKS.echo.version, policy_id: TASKS.echo.policyId, policy_version: TASKS.echo.policyVersion,
      ...common, args: ['-c', `echo ${TASKS.echo.output}; echo password=hunter2-should-be-masked`], timeout_seconds: 20 },
    { id: TASKS.hang.id, version: TASKS.hang.version, policy_id: TASKS.hang.policyId, policy_version: TASKS.hang.policyVersion,
      ...common, args: ['-c', 'echo started; exec sleep 300'], timeout_seconds: 120 },
  ];
}

/** Writes the root-owned configuration the runner insists on, using the real binding's UUIDs. */
export function configureRunner(runnerId: string, scopeId: string, env: string): void {
  const config = {
    server: 'https://webkit:8080',
    runner_id: runnerId,
    scope_id: scopeId,
    environment: env,
    ca_file: CA,
    state_dir: '/var/lib/webkit-runner',
    poll_seconds: 1,
    // Lets the center grant this machine the schedule of Local jobs (offline mode); the e2e Local case needs it.
    local_schedule: true,
    log_limit_bytes: 16384,
    tasks: catalog(),
  };
  runnerExec(['sh', '-eu', '-c', `mkdir -p /etc/webkit-runner && chmod 0755 /etc/webkit-runner && install -m 0644 /certs/server-ca.crt ${CA} && cat > ${CONFIG} && chmod 0644 ${CONFIG}`], JSON.stringify(config));
}

/** `webkit-runner enroll`: the token goes through stdin into a root-only file, as the runner guide recommends. */
export function enrollRunner(token: string): string {
  runnerExec(['sh', '-eu', '-c', `umask 077 && cat > ${TOKEN}`], token);
  try {
    return runnerExec(['/usr/local/bin/webkit-runner', 'enroll', '--config', CONFIG, '--token-file', TOKEN]);
  } finally {
    runnerExec(['rm', '-f', TOKEN]);
  }
}

export function startRunner(): void {
  runnerExec(['sh', '-c', `echo $$ > ${PIDFILE}; exec /usr/local/bin/webkit-runner run --config ${CONFIG} >> ${LOG} 2>&1`], undefined, true);
}

/** SIGKILL: no shutdown path runs, like a host crash mid-task. The attempt marker stays on disk. */
export function killRunner(): void {
  runnerExec(['sh', '-eu', '-c', `kill -9 "$(cat ${PIDFILE})"; rm -f ${PIDFILE}`]);
}

export function runnerLog(): string {
  try {
    return runnerExec(['sh', '-c', `cat ${LOG} 2>/dev/null || true`]);
  } catch (e) {
    return String(e);
  }
}

/**
 * A second runner that is bound but never started (no container, so no heartbeat that could overwrite what it
 * advertises). The real webkit-runner cannot advertise managed_script/1 yet, so the revision checks of script jobs are
 * exercised against a binding whose capabilities and profile are written directly. Creating, approving and publishing
 * a revision do not need the runner to be online.
 */
export const SCRIPT_PROFILE = { accounts: ['backup'], root: true, interpreters: ['bash', 'sh'], managed_scripts: true, launcher: true } as const;
