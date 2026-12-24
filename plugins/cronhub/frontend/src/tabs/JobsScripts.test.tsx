/// <reference types="vitest/globals" />
// Script jobs in the jobs list: the root badge and filters, the approve dialog an approver reads (diff against the
// active revision, root badge, contract and value differences) and the Manual run dialog with typed inputs.
import { ApiError } from '@hieunyit/webkit-core';
import type { Job } from '../api/client';
import { catalogJobFields } from '../testing/fixtures';
import { click, typeInto } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import JobsTab from './JobsTab';

const requestRaw = vi.fn();
const state = { granted: new Set<string>() };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: false }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/nav')>()), useCronHubNavigate: () => vi.fn() }));

const base: Job = {
  id: 'j', scope_id: 's', env: 'dev', slug: 'script-job', version: 1, active_revision_id: 'active-rev', paused_at: null, latest_revision_id: 'new-rev', latest_state: 'submitted',
  catalog_id: null, catalog_version: null, policy_id: 'p', policy_version: '1', mode: 'manual', target_ids: ['x'], schedule: null, timezone: null, offline_ttl_seconds: null, max_run_seconds: 3600,
  ...catalogJobFields, task_kind: 'script', script_version_id: 'v2', script_digest: 'b'.repeat(64), run_as: 'root', arguments: { level: 'high' },
};
const param = (name: string, type: string, over: Record<string, unknown> = {}) => ({ name, type, ...over });
const scriptOf = (n: number, parameters: unknown[], over: Record<string, unknown> = {}) => ({ script_id: 's1', slug: 'cleanup', name: 'Cleanup', version_number: n, interpreter: 'bash', parameters, archived: false, revoked: false, ...over });
const revision = (id: string, over: Record<string, unknown>) => ({
  id, job_id: 'j', revision_number: 2, state: 'submitted', active: false, created_by: 'someone', created_at: '2026-12-01T00:00:00Z', mode: 'manual', target_ids: ['x'], max_run_seconds: 3600, memory_max: null,
  policy_id: 'p', policy_version: '1', catalog_id: null, catalog_version: null, task_kind: 'script', script_version_id: 'v2', script_digest: 'b'.repeat(64), run_as: 'root', arguments: { level: 'high' }, ...over,
});
const NEW_PARAMS = [param('level', 'enum', { values: ['low', 'high'] }), param('count', 'integer', { min: 1, max: 5, manual: true }), param('mode', 'enum', { values: ['a', 'b'], manual: true })];
const OLD_PARAMS = [param('level', 'enum', { values: ['low'] }), param('legacy', 'boolean')];
let revisions: Record<string, unknown>;
let jobs: Job[];
let runFailure: unknown;
beforeEach(() => {
  document.body.replaceChildren();
  requestRaw.mockReset();
  state.granted = new Set();
  jobs = [base];
  runFailure = undefined;
  revisions = {
    'new-rev': revision('new-rev', { script: scriptOf(2, NEW_PARAMS) }),
    'active-rev': revision('active-rev', { state: 'published', active: true, run_as: 'backup', script_version_id: 'v1', arguments: { level: 'low' }, script: scriptOf(1, OLD_PARAMS) }),
  };
  requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
    if (path === '/cronhub/jobs') return { data: { items: jobs } };
    if (path === '/cronhub/runs' && init.method === 'GET') return { data: { items: [], total_size: 0 } };
    const rev = /\/revisions\/([^/]+)$/.exec(path)?.[1];
    if (rev) return { data: revisions[rev] };
    if (path === '/cronhub/scripts/{id}/versions/{version}/diff' || /\/versions\/2\/diff$/.test(path)) {
      return { data: { script_id: 's1', from_version: 1, to_version: 2, identical: false, additions: 1, deletions: 1, diff: '--- v1\n+++ v2\n@@ -1,1 +1,1 @@\n-echo old\n+echo new\n' } };
    }
    if (/\/versions\/2$/.test(path)) return { data: { id: 'v2', version_number: 2, content: 'echo brand-new\n' } };
    if (/\/jobs\/j\/runs$/.test(path) && init.method === 'POST') {
      if (runFailure) throw runFailure;
      return { data: { id: 'exec' } };
    }
    return { data: {} };
  });
});

const dialogText = () => document.body.querySelector('[role="dialog"]')?.textContent ?? '';
const rowButton = (label: string) => [...document.body.querySelectorAll<HTMLButtonElement>('table button')].find((b) => b.textContent === label)!;
const calls = (pattern: RegExp) => requestRaw.mock.calls.filter((c) => pattern.test(String(c[0])));
async function render(granted: string[], url = '/cronhub/jobs') {
  state.granted = new Set(granted);
  await mountAt(<JobsTab />, url);
  await settle();
}

describe('jobs list', () => {
  it('badges the jobs that run as root and states the task kind; catalog jobs get no badge', async () => {
    jobs = [base, { ...base, id: 'b', slug: 'plain-script', run_as: 'backup' }, { ...base, id: 'c', slug: 'catalog-job', ...catalogJobFields, catalog_id: 'c', catalog_version: '1' }];
    await render([]);
    const rows = [...document.body.querySelectorAll('table tbody tr')];
    expect(rows[0]!.querySelector('[data-testid="root-badge"]')).not.toBeNull();
    expect(rows[1]!.querySelector('[data-testid="root-badge"]')).toBeNull();
    expect(rows[1]!.textContent).toContain('taskKind.script');
    expect(rows[2]!.textContent).toContain('taskKind.catalog');
    expect(rows[2]!.querySelector('[data-testid="root-badge"]')).toBeNull();
  });

  it('sends the task_kind and run_as=root filters kept in the URL', async () => {
    await render([], '/cronhub/jobs?task_kind=script&run_as=root');
    const query = calls(/^\/cronhub\/jobs$/)[0]![1].query;
    expect(query).toMatchObject({ task_kind: 'script', run_as: 'root' });
  });
});

describe('approve dialog of a script revision', () => {
  it('shows the root badge, the interpreter, the diff against the active version, the contract and the value differences', async () => {
    await render(['cronhub:approve']);
    await click(rowButton('actions.approve'));
    await settle();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.querySelector('[data-testid="root-badge"]')).not.toBeNull();
    expect(dialog.textContent).toContain('job.script.rootApproveWarning');
    expect(dialog.textContent).toContain('job.script.reviewInterpreter');
    // the diff route of the two versions of the same script
    const diff = calls(/\/versions\/2\/diff$/);
    expect(diff).toHaveLength(1);
    expect(diff[0]![1].query).toMatchObject({ against: 1 });
    expect(dialog.textContent).toContain('echo new');
    expect(dialog.textContent).toContain('job.script.reviewRunAsChanged');
    // contract: legacy removed, count and mode added, level changed
    expect(dialog.textContent).toContain('job.script.paramRemoved');
    expect(dialog.textContent).toContain('job.script.paramAdded');
    expect(dialog.textContent).toContain('job.script.paramChanged');
    // values: level low -> high
    expect(dialog.textContent).toContain('job.diffChange');
  });

  it('shows the memory limit of the revision to the approver', async () => {
    revisions['new-rev'] = revision('new-rev', { memory_max: 2 * 1024 ** 3, script: scriptOf(2, NEW_PARAMS) });
    await render(['cronhub:approve']);
    await click(rowButton('actions.approve'));
    await settle();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.querySelector('[data-testid="memory-line"]')?.textContent).toContain('job.memoryLine');
  });

  it('keeps the self-approval notice for the author', async () => {
    revisions['new-rev'] = revision('new-rev', { created_by: 'me', script: scriptOf(2, NEW_PARAMS) });
    await render(['cronhub:approve']);
    await click(rowButton('actions.approve'));
    await settle();
    expect(document.body.querySelector('[data-testid="self-approval-notice"]')).not.toBeNull();
  });

  it('a script new to the job (the active revision is a catalog task) shows the whole source and requests no diff', async () => {
    revisions['active-rev'] = revision('active-rev', { state: 'published', active: true, task_kind: 'catalog', catalog_id: 'c', catalog_version: '1', script_version_id: null, script_digest: null, run_as: 'catalog', arguments: {}, script: null });
    await render(['cronhub:approve']);
    await click(rowButton('actions.approve'));
    await settle();
    expect(dialogText()).toContain('job.script.reviewWasCatalog');
    expect(dialogText()).toContain('echo brand-new');
    expect(calls(/\/diff$/)).toHaveLength(0);
  });

  it('the same version as the active one has nothing to diff', async () => {
    revisions['active-rev'] = revision('active-rev', { state: 'published', active: true, script: scriptOf(2, NEW_PARAMS) });
    await render(['cronhub:approve']);
    await click(rowButton('actions.approve'));
    await settle();
    expect(dialogText()).toContain('job.script.reviewSameVersion');
    expect(calls(/\/diff$/)).toHaveLength(0);
    expect(dialogText()).toContain('job.script.reviewContractSame');
  });

  it('the publish dialog names the script and the account but requests no source or diff', async () => {
    jobs = [{ ...base, latest_state: 'approved' }];
    await render(['cronhub:publish']);
    await click(rowButton('actions.publish'));
    await settle();
    expect(document.body.querySelector('[role="dialog"] [data-testid="root-badge"]')).not.toBeNull();
    expect(calls(/\/diff$/)).toHaveLength(0);
    expect(calls(/\/versions\/2$/)).toHaveLength(0);
  });
});

describe('Manual run of a script job', () => {
  beforeEach(() => {
    jobs = [{ ...base, latest_state: 'published', latest_revision_id: 'active-rev' }];
    revisions['active-rev'] = revision('active-rev', { state: 'published', active: true, run_as: 'backup', arguments: {}, script: scriptOf(2, NEW_PARAMS) });
  });
  const field = (name: string) => document.body.querySelector<HTMLInputElement & HTMLSelectElement>(`[name="${name}"]`)!;
  async function openRun() {
    await render(['cronhub:run']);
    await click(rowButton('actions.run'));
    await settle();
  }

  it('renders typed inputs only for manual parameters and sends them as arguments', async () => {
    await openRun();
    expect(field('arg_level')).toBeNull();
    expect(field('arg_mode').tagName).toBe('SELECT');
    expect(field('arg_count').getAttribute('inputmode')).toBe('numeric');
    await typeInto(field('arg_count'), '3');
    await typeInto(field('arg_mode'), 'b');
    await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input[name="reason"]')!, 'run it');
    await click(document.body.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!);
    await settle();
    const run = calls(/\/jobs\/j\/runs$/).find((c) => c[1].method === 'POST')!;
    expect(run[1].body).toEqual({ reason: 'run it', arguments: { count: 3, mode: 'b' } });
  });

  it('refuses a value outside the contract before sending', async () => {
    await openRun();
    await typeInto(field('arg_count'), '9');
    await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input[name="reason"]')!, 'run it');
    await click(document.body.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!);
    await settle();
    expect(calls(/\/jobs\/j\/runs$/).some((c) => c[1].method === 'POST')).toBe(false);
    expect(dialogText()).toContain('job.script.issue.range');
  });

  it('shows the server refusal on the field (422 /arguments/<name>)', async () => {
    runFailure = new ApiError({ status: 422, problem: { type: 'about:blank', title: 't', status: 422, code: 'validation_failed', errors: [{ pointer: '/arguments/count', code: 'out_of_range', message: 'x' }] } as never });
    await openRun();
    await typeInto(field('arg_count'), '3');
    await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input[name="reason"]')!, 'run it');
    await click(document.body.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!);
    await settle();
    expect(field('arg_count').getAttribute('aria-invalid')).toBe('true');
    expect(dialogText()).toContain('job.script.issue.server');
  });

  it('a catalog job sends no arguments', async () => {
    jobs = [{ ...base, ...catalogJobFields, catalog_id: 'c', catalog_version: '1', latest_state: 'published', latest_revision_id: 'active-rev' }];
    revisions['active-rev'] = revision('active-rev', { state: 'published', active: true, task_kind: 'catalog', catalog_id: 'c', catalog_version: '1', script_version_id: null, script_digest: null, run_as: 'catalog', arguments: {}, script: null });
    await render(['cronhub:run']);
    await click(rowButton('actions.run'));
    await settle();
    await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input[name="reason"]')!, 'run it');
    await click(document.body.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!);
    await settle();
    const run = calls(/\/jobs\/j\/runs$/).find((c) => c[1].method === 'POST')!;
    expect(run[1].body).toEqual({ reason: 'run it' });
  });
});
