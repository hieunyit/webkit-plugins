// Plan: cronhub-acceptance.md "Kết quả không xác định": an attempt whose result the host never received becomes
// `unknown`, is never retried automatically, blocks its runner, and only an authorized person's recorded decision
// releases it. The runner is killed mid-task (SIGKILL, like a host crash). The one shortcut is the clock: the lease is a
// fixed 120 s, so the test moves the lease expiry into the past in SQL; the dispatcher then observes the expiry itself.
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { actAndConfirm, adminApi, approveAndPublish, ensureAdminApiElevated, fillJobDialog, openTab, row } from '../lib/cronhub';
import { sql } from '../lib/env';
import { killRunner, runnerLog, startRunner, TASKS } from '../lib/runner';
import { patchRuntime, readFixtures, readRuntime } from '../lib/state';
import { elevate, newContext } from '../lib/ui';

test.describe.configure({ mode: 'serial' });

const SLUG = 'e2e-hang';
const hangLabel = `${TASKS.hang.id} @${TASKS.hang.version} · ${TASKS.hang.policyId} @${TASKS.hang.policyVersion}`;
let adminCtx: BrowserContext;
let admin: Page;
let reviewerCtx: BrowserContext;
let reviewer: Page;
let executionId = '';
let attemptId = '';

test.beforeAll(async ({ browser }) => {
  adminCtx = await newContext(browser, 'admin');
  admin = await adminCtx.newPage();
  reviewerCtx = await newContext(browser, 'reviewer');
  reviewer = await reviewerCtx.newPage();
  await openTab(admin, 'settings');
  await openTab(reviewer, 'jobs');
  await elevate(admin, 'admin');
  await elevate(reviewer, 'reviewer');
});
test.afterAll(async () => {
  await adminCtx.close();
  await reviewerCtx.close();
});

test('a job on a long-running task is published and starts on the runner', async () => {
  await openTab(admin, 'settings');
  await admin.getByLabel('Task and policy version').selectOption({ label: hangLabel });
  await admin.getByRole('button', { name: 'Save selected catalog and policy' }).click();
  await actAndConfirm(admin, 'E2E: switch to the long-running task', { confirmLabel: 'Save selected catalog and policy' });
  await expect(admin.getByText(`Task ${TASKS.hang.id} @${TASKS.hang.version}`)).toBeVisible();

  await openTab(admin, 'jobs');
  const dialog = await fillJobDialog(admin, { slug: SLUG, task: hangLabel, mode: 'Manual', runner: `${readRuntime().runnerName} · Development`, reason: 'E2E: long-running job' });
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  await expect(dialog).toBeHidden();
  await openTab(reviewer, 'jobs');
  await approveAndPublish(reviewer, SLUG);

  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: `Run now: ${SLUG}` }).click();
  const started = admin.waitForResponse((r) => /\/jobs\/[^/]+\/runs\?/.test(r.url()) && r.request().method() === 'POST');
  await actAndConfirm(admin, 'E2E: start the long-running job', { confirm: false, confirmLabel: 'Run now' });
  expect((await started).status()).toBeLessThan(300);
  await openTab(admin, 'executions');
  await expect(async () => {
    await admin.reload();
    await expect(row(admin, SLUG)).toContainText('Running');
  }, `runner log:\n${runnerLog()}`).toPass({ timeout: 60_000 });
  const run = (await adminApi().ok('GET', `/cronhub/runs?scope_id=${readFixtures().group.id}&job_id=${(await jobId())}`)).items[0];
  executionId = run.id;
  attemptId = run.attempt_id;
});

test('the runner dies mid-task: once the lease lapses the attempt is unknown and nothing is retried', async () => {
  test.setTimeout(200_000);
  killRunner();
  // Only the clock is shortcut; the claim, start and the dispatcher's observation of the expiry are the product's.
  sql(`UPDATE cronhub.execution_attempts SET lease_until = clock_timestamp() - interval '1 second' WHERE id = '${attemptId}' AND status = 'running'`);
  await openTab(admin, 'executions');
  // The dispatcher job runs every minute.
  await expect(async () => {
    await admin.reload();
    await expect(row(admin, SLUG)).toContainText('Unknown');
  }).toPass({ timeout: 150_000 });
  const attempts = sql(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id = a.target_id WHERE t.execution_id = '${executionId}'`);
  expect(Number(attempts)).toBe(1); // no automatic retry
  await admin.goto(`/cronhub/executions/${executionId}?scope=${encodeURIComponent(`cronhub.cronhub_group:${readFixtures().group.id}`)}`);
  await expect(admin.getByText(/attempts with an unknown result/)).toBeVisible();
});

test('an authorized user reconciles it with the evidence: If-Match version, reason and an audited outcome', async () => {
  const scope = readFixtures().group.id;
  const before = (await adminApi().ok('GET', `/cronhub/executions/${executionId}?scope_id=${scope}`)).targets[0].attempts[0];
  expect(before.status).toBe('unknown');

  await admin.goto(`/cronhub/executions/${executionId}?scope=${encodeURIComponent(`cronhub.cronhub_group:${scope}`)}`);
  await admin.getByRole('button', { name: /^Reconcile:/ }).click();
  const dialog = admin.getByRole('dialog');
  await expect(dialog.getByText(/Record the evidence you checked/)).toBeVisible();
  // Nothing may be decided without an outcome and the evidence.
  await dialog.getByRole('button', { name: 'Continue' }).click();
  await expect(dialog.getByText('Choose an outcome.')).toBeVisible();
  await dialog.getByLabel('Outcome').selectOption({ label: 'Failed' });
  const reason = 'E2E evidence: host log shows the task was killed with its runner';
  await dialog.getByLabel('Reason').fill(reason);
  await dialog.getByRole('button', { name: 'Continue' }).click();
  await expect(admin.getByTestId('wk-confirm-submit')).toBeVisible();
  const sent = admin.waitForRequest((r) => /\/attempts\/[^/]+\/reconcile\?/.test(r.url()) && r.method() === 'POST');
  const done = admin.waitForResponse((r) => /\/attempts\/[^/]+\/reconcile\?/.test(r.url()) && r.request().method() === 'POST');
  await admin.getByTestId('wk-confirm-submit').click();
  const request = await sent;
  expect(request.headers()['if-match']).toBe(`"v${before.version}"`);
  expect(request.postDataJSON()).toEqual({ outcome: 'failed', reason });
  expect((await done).status()).toBe(200);

  await expect(admin.getByRole('table')).toContainText('Failed');
  await expect(admin.getByText(/attempts with an unknown result/)).toHaveCount(0);

  // The decision is audited with its outcome, actor and reason, and the history of the attempt is kept.
  const events = await adminApi().ok('GET', '/audit-events?action=cronhub.reconcile&page_size=50');
  const event = events.items.find((e: { target?: { id?: string } }) => e.target?.id === attemptId);
  expect(event, `no cronhub.reconcile audit event for attempt ${attemptId}: ${JSON.stringify(events).slice(0, 500)}`).toBeTruthy();
  expect(event.action).toBe('cronhub.reconcile');
  expect(event.actor?.id ?? event.actor_id).toBe(readFixtures().people.admin.userId);
  expect(JSON.stringify(event)).toContain('failed');

  // A stale decision is refused: the attempt is final and its version moved on.
  const api = adminApi();
  await ensureAdminApiElevated(api);
  const stale = await api.request('POST', `/cronhub/attempts/${attemptId}/reconcile?scope_id=${scope}`, { outcome: 'succeeded', reason: 'E2E: too late' }, {
    'if-match': `"v${before.version}"`,
    'idempotency-key': crypto.randomUUID(),
  });
  expect([409, 412]).toContain(stale.status);
});

test('after the decision the runner is released: it claims a new run, which can be cancelled', async () => {
  // Restart the runner process (same credentials and state directory). Its spooled `unknown` is a late report for an
  // attempt that was already reconciled. The server answers 409, which the runner keeps retrying until 30 s after its
  // 120 s offer expired (a late result may still resolve an unknown attempt), and only then retires it and resumes
  // claiming. The runner computes that deadline itself from the offer expiry; the roughly 3-minute wait here is only a
  // consequence of this suite fast-forwarding the lease in SQL, not a product delay a user would see.
  test.setTimeout(420_000);
  startRunner();
  const scope = readFixtures().group.id;
  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: `Run now: ${SLUG}` }).click();
  // Wait for the answer: navigating away right after the click aborts the request and no run is created.
  const created = admin.waitForResponse((r) => /\/jobs\/[^/]+\/runs\?/.test(r.url()) && r.request().method() === 'POST');
  await actAndConfirm(admin, 'E2E: run again after the reconciliation', { confirm: false, confirmLabel: 'Run now' });
  expect((await created).status()).toBeLessThan(300);
  await openTab(admin, 'executions');
  const running = row(admin, SLUG).filter({ hasText: 'Running' });
  await expect(async () => {
    await admin.reload();
    await expect(running).toHaveCount(1);
  }, `runner log:\n${runnerLog()}`).toPass({ timeout: 300_000 });

  await running.getByRole('button', { name: `Cancel: ${SLUG}` }).click();
  await actAndConfirm(admin, 'E2E: stop the long-running task', { confirmLabel: 'Cancel' });
  await expect(async () => {
    await admin.reload();
    await expect(row(admin, SLUG).filter({ hasText: 'Cancelled' })).toHaveCount(1);
  }, `runner log:\n${runnerLog()}`).toPass({ timeout: 90_000 });
  const runs = await adminApi().ok('GET', `/cronhub/runs?scope_id=${scope}&job_id=${await jobId()}`);
  expect(runs.items.map((r: { status: string }) => r.status).sort()).toEqual(['cancelled', 'failed']);
});

async function jobId(): Promise<string> {
  const jobs = await adminApi().ok('GET', `/cronhub/jobs?scope_id=${readFixtures().group.id}&q=${SLUG}`);
  const job = jobs.items.find((j: { slug: string }) => j.slug === SLUG);
  patchRuntime({ jobs: { ...readRuntime().jobs, hang: { id: job.id, slug: SLUG } } });
  return job.id as string;
}
