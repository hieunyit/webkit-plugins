// Plan: cronhub-acceptance.md "Log và audit" (logs filtered of secrets, readable only with the right permission) and
// the execution-view E2E. The run goes through the real runner container: claim -> start -> dash -> report.
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { ApiSession } from '../lib/api';
import { actAndConfirm, adminApi, ensureAdminApiElevated, openTab, row } from '../lib/cronhub';
import { TASKS } from '../lib/runner';
import { readFixtures, readRuntime, storagePath } from '../lib/state';
import { elevate, newContext, signIn } from '../lib/ui';

test.describe.configure({ mode: 'serial' });

const SLUG = 'e2e-echo';
let adminCtx: BrowserContext;
let admin: Page;
let executionId = '';
let attemptId = '';

test.beforeAll(async ({ browser }) => {
  adminCtx = await newContext(browser, 'admin');
  admin = await adminCtx.newPage();
  await openTab(admin, 'jobs');
  await elevate(admin, 'admin');
});
test.afterAll(async () => {
  await adminCtx.close();
});

test('running the published job shows an execution that succeeds on the runner', async () => {
  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: `Run now: ${SLUG}` }).click();
  const requested = admin.waitForResponse((r) => /\/jobs\/[^/]+\/runs\?/.test(r.url()) && r.request().method() === 'POST');
  await actAndConfirm(admin, 'E2E: run the echo job', { confirm: false, confirmLabel: 'Run now' });
  const res = await requested;
  expect(res.status(), await res.text()).toBeLessThan(300);

  await openTab(admin, 'executions');
  const execRow = row(admin, SLUG);
  // The runner claims within a poll or two and reports a result; reload until the UI shows the final status.
  await expect(async () => {
    await admin.reload();
    await expect(execRow).toContainText('Succeeded');
  }).toPass({ timeout: 60_000 });
  await expect(execRow).toContainText('e2e-runner-1');
  await expect(execRow).toContainText('Manual');

  const jobId = readRuntime().jobs!.echo!.id;
  const runs = await adminApi().ok('GET', `/cronhub/runs?scope_id=${readFixtures().group.id}&job_id=${jobId}`);
  executionId = runs.items[0].id;
  attemptId = runs.items[0].attempt_id;
});

test('the execution page shows its attempt and the captured, redacted output', async () => {
  await admin.goto(`/cronhub/executions/${executionId}?scope=${encodeURIComponent(`cronhub.cronhub_group:${readFixtures().group.id}`)}`);
  await expect(admin.getByRole('heading', { name: SLUG })).toBeVisible();
  const attempts = admin.getByRole('table');
  await expect(attempts).toContainText('Succeeded');
  await expect(attempts).toContainText('e2e-runner-1');
  const log = admin.getByRole('region', { name: /Execution log/ });
  await expect(log).toContainText(TASKS.echo.output);
  await expect(log).toContainText('Exit code: 0');
  // The runner masks credential-looking lines before anything is stored or shown.
  await expect(log).toContainText('[REDACTED]');
  await expect(log).not.toContainText('hunter2');
});

test('a user without cronhub:logs sees the execution but neither the log nor the API', async ({ browser }) => {
  const limitedCtx = await newContext(browser);
  const limited = await limitedCtx.newPage();
  await signIn(limited, 'limited', 'recovery');
  await limitedCtx.storageState({ path: storagePath('limited') });
  const scope = readFixtures().group.id;

  await limited.goto(`/cronhub/executions/${executionId}?scope=${encodeURIComponent(`cronhub.cronhub_group:${scope}`)}`);
  await expect(limited.getByRole('heading', { name: SLUG })).toBeVisible();
  await expect(limited.getByRole('table')).toContainText('Succeeded');
  await expect(limited.getByText('Execution log')).toHaveCount(0);
  await expect(limited.getByRole('button', { name: /View log/ })).toHaveCount(0);

  // The UI hiding is only a convenience: the API refuses the same user.
  const denied = await limitedCtx.request.get(`/api/v1/cronhub/attempts/${attemptId}/logs?scope_id=${scope}`);
  expect(denied.status()).toBe(403);
  expect((await denied.json()).code).toBe('permission_denied');

  // The same call succeeds for the admin who holds cronhub:logs.
  const allowed = await adminApi().request('GET', `/cronhub/attempts/${attemptId}/logs?scope_id=${scope}`);
  expect(allowed.status).toBe(200);
  expect(allowed.json.output).toContain(TASKS.echo.output);
  await limitedCtx.close();
});

// cronhub-ui.md: `cronhub:logs` reads, `cronhub:download` downloads; plugin-cronhub.md "Đọc log, tải log": read + logs,
// download additionally, audited per request. The reviewer holds logs but not download; the admin holds everything.
test('log download requires cronhub:download, separate from cronhub:logs', async ({ browser }) => {
  const scope = readFixtures().group.id;
  const url = `/cronhub/executions/${executionId}?scope=${encodeURIComponent(`cronhub.cronhub_group:${scope}`)}`;

  // Reader without download: sees the log, no button, and the API refuses the same call.
  const readerCtx = await newContext(browser, 'reviewer');
  const reader = await readerCtx.newPage();
  await reader.goto(url);
  await expect(reader.getByRole('region', { name: /Execution log/ })).toContainText(TASKS.echo.output);
  await expect(reader.getByRole('button', { name: 'Download log' })).toHaveCount(0);
  const refused = await readerCtx.request.get(`/api/v1/cronhub/attempts/${attemptId}/logs/download?scope_id=${scope}`);
  expect(refused.status()).toBe(403);
  expect((await refused.json()).code).toBe('permission_denied');
  await readerCtx.close();

  // Holder of both: the button saves the stored, redacted output under the server's file name.
  await admin.goto(url);
  const button = admin.getByRole('button', { name: 'Download log' });
  await expect(button).toBeEnabled();
  const [download] = await Promise.all([admin.waitForEvent('download'), button.click()]);
  expect(download.suggestedFilename()).toBe(`attempt-${attemptId}.log`);
  const stream = await download.createReadStream();
  let body = '';
  for await (const chunk of stream) body += chunk.toString();
  expect(body).toContain(TASKS.echo.output);
  expect(body).toContain('[REDACTED]');
  expect(body).not.toContain('hunter2');

  // The access is audited with the actor and the attempt.
  const events = await adminApi().ok('GET', '/audit-events?action=cronhub.download_log&page_size=50');
  const event = events.items.find((e: { target?: { id?: string } }) => e.target?.id === attemptId);
  expect(event, `no cronhub.download_log audit event for ${attemptId}: ${JSON.stringify(events).slice(0, 400)}`).toBeTruthy();
  expect(event.actor?.id ?? event.actor_id).toBe(readFixtures().people.admin.userId);
});

// Registering a runner needs cronhub:manage on the workspace and nothing else (no service account, no role of the runner).
test('a user without cronhub:manage cannot register a runner', async ({ browser }) => {
  const scope = readFixtures().group.id;
  const ctx = await newContext(browser, 'reviewer');
  const cookies = await ctx.cookies();
  const api = new ApiSession(cookies.map((c) => `${c.name}=${c.value}`).join('; '));
  await api.request('GET', '/auth/sessions/current'); // learns the CSRF token of the session
  const res = await api.request('POST', `/cronhub/runners?scope_id=${scope}`, { env: 'dev', name: 'e2e-denied', reason: 'E2E: must be refused' }, { 'idempotency-key': crypto.randomUUID() });
  expect(res.status, JSON.stringify(res.json)).toBe(403);
  expect(res.json.code).toBe('permission_denied');
  const listed = (await adminApi().ok('GET', `/cronhub/runners?scope_id=${scope}`)).items;
  expect(listed.some((r: { name: string }) => r.name === 'e2e-denied')).toBe(false);
  await ctx.close();
});

// A runner id belongs to its first workspace: a manager of another workspace (here the admin, who manages both) cannot
// re-enroll or revoke it through that other workspace.
test('re-enroll and revoke through another workspace are refused', async () => {
  const scope = readFixtures().group.id;
  const { runnerId } = readRuntime();
  const api = adminApi();
  await ensureAdminApiElevated(api);
  const other = await api.ok('POST', '/groups', { name: `E2E CronHub other group ${Date.now()}` });
  const before = (await api.ok('GET', `/cronhub/runners?scope_id=${scope}`)).items.find((r: { id: string }) => r.id === runnerId);
  expect(before?.enabled).toBe(true);
  for (const op of ['reenroll', 'revoke']) {
    const res = await api.request('POST', `/cronhub/runners/${runnerId}/${op}?scope_id=${other.id}`, { reason: `E2E: ${op} through another workspace` }, { 'idempotency-key': crypto.randomUUID(), 'if-match': `"v${before.version}"` });
    expect(res.status, `${op}: ${JSON.stringify(res.json)}`).toBe(404);
  }
  const after = (await api.ok('GET', `/cronhub/runners?scope_id=${scope}`)).items.find((r: { id: string }) => r.id === runnerId);
  expect(after.enabled).toBe(true);
  expect(after.version).toBe(before.version);
});
