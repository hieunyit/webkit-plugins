/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import type { Job } from '../api/client';
import { catalogJobFields } from '../testing/fixtures';
import { click, flush, mount, typeInto } from '../testing/harness';
import { JobEditDialog } from './JobEditDialog';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111' }),
}));

const catalog = { items: [{ runner_id: 'r1', task_id: 'backup', task_version: '1', policy_id: 'std', policy_version: '1' }] };
const runners = { items: [{ id: 'r1', scope_id: 's', env: 'dev', name: 'run-1', last_seen_at: null, version: 1, enrolled_by: null, enrolled_by_name: null, revoked_at: null, disabled_at: null, enabled: true }] };
const job: Job = {
  id: 'j1', scope_id: 's', env: 'dev', slug: 'nightly', version: 3, active_revision_id: null, paused_at: null, latest_revision_id: 'rev', latest_state: 'published',
  catalog_id: 'backup', catalog_version: '1', policy_id: 'std', policy_version: '1', mode: 'manual', target_ids: ['r1'], schedule: null, timezone: null, offline_ttl_seconds: null, max_run_seconds: 3600, ...catalogJobFields,
};
const problem = (status: number, errors?: unknown[], code = 'x') => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code, errors } as never });

function route(path: string, init: { method: string }) {
  if (init.method === 'GET' && path === '/cronhub/catalog') return { data: catalog };
  if (init.method === 'GET' && path === '/cronhub/runners') return { data: runners };
  if (init.method === 'GET' && path === '/cronhub/settings') return { data: { version: 1, offline_max_seconds: 14400, max_run_cap_seconds: 7200, catalog_id: null, catalog_version: null, policy_id: null, policy_version: null } };
  if (init.method === 'GET' && path === '/cronhub/jobs/j1') return { data: { ...job, version: 4, target_ids: [] , mode: 'central', schedule: '0 * * * *', timezone: 'Asia/Tokyo' } };
  return undefined;
}
let writes: Array<{ path: string; init: Record<string, unknown> }>;
let writeImpl: () => unknown;
beforeEach(() => {
  document.body.replaceChildren();
  writes = [];
  writeImpl = () => ({ data: { id: 'j1', version: 4 } });
  requestRaw.mockReset();
  requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
    const r = route(path, init);
    if (r) return r;
    writes.push({ path, init: init as unknown as Record<string, unknown> });
    return writeImpl();
  });
});

const q = (sel: string) => document.body.querySelector<HTMLInputElement & HTMLSelectElement>(sel)!;
const field = (name: string) => q(`[name="${name}"]`);
const submit = () => document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!;

async function open(j: Job | null) {
  await mount(<JobEditDialog open job={j} onClose={() => undefined} />);
  await flush();
  await flush();
}

describe('JobEditDialog', () => {
  it('sends no timezone for a manual job', async () => {
    await open(job);
    await typeInto(field('reason'), 'tweak');
    await click(submit());
    expect(writes).toHaveLength(1);
    expect(writes[0]!.path).toBe('/cronhub/jobs/j1/revisions');
    const body = writes[0]!.init.body as Record<string, unknown>;
    expect(body.timezone).toBeUndefined();
    expect(body.schedule).toBeUndefined();
    expect(writes[0]!.init.ifMatch).toBe('\"v3\"');
  });

  it('sends schedule and a valid IANA timezone for a central job, and rejects an invalid zone locally', async () => {
    await open(job);
    await typeInto(field('mode'), 'central');
    await typeInto(field('schedule'), '0 3 * * *');
    await typeInto(field('timezone'), 'Mars/Base');
    await typeInto(field('reason'), 'move to central');
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('cronhub:validation.timezoneInvalid');
    await typeInto(field('timezone'), 'Asia/Ho_Chi_Minh');
    await click(submit());
    expect(writes[0]!.init.body).toMatchObject({ mode: 'central', schedule: '0 3 * * *', timezone: 'Asia/Ho_Chi_Minh' });
  });

  it('offers Local mode with an explanation, a required offline validity and sends it in seconds', async () => {
    await open(null);
    expect(Array.from(field('mode').options).map((o) => o.value)).toContain('local');
    await typeInto(field('mode'), 'local');
    expect(document.body.querySelector('[role="note"]')?.textContent).toContain('job.localExplanation');
    await typeInto(field('slug'), 'edge');
    await typeInto(field('task_policy'), 'backup@1|std@1');
    await typeInto(field('target_ids'), 'r1');
    await typeInto(field('schedule'), '*/5 * * * *');
    await typeInto(field('timezone'), 'Asia/Ho_Chi_Minh');
    await typeInto(field('offline_minutes'), '2');
    await typeInto(field('reason'), 'edge job');
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('cronhub:validation.offlineInvalid');
    await typeInto(field('offline_minutes'), '90');
    await click(submit());
    expect(writes[0]!.path).toBe('/cronhub/jobs');
    expect(writes[0]!.init.body).toMatchObject({ mode: 'local', schedule: '*/5 * * * *', timezone: 'Asia/Ho_Chi_Minh', offline_ttl_seconds: 5400 });
  });

  it('explains a refused offline validity instead of a generic range error', async () => {
    writeImpl = () => { throw problem(422, [{ pointer: '/offline_ttl_seconds', code: 'out_of_range', message: 'English text' }], 'validation_failed'); };
    await open(null);
    await typeInto(field('mode'), 'local');
    await typeInto(field('slug'), 'edge');
    await typeInto(field('task_policy'), 'backup@1|std@1');
    await typeInto(field('target_ids'), 'r1');
    await typeInto(field('schedule'), '* * * * *');
    await typeInto(field('timezone'), 'UTC');
    await typeInto(field('reason'), 'edge');
    await click(submit());
    await flush();
    expect(document.body.textContent).toContain('job.offlineRefused');
  });

  it('sends no offline validity for a central job', async () => {
    await open(job);
    await typeInto(field('mode'), 'central');
    await typeInto(field('schedule'), '0 3 * * *');
    await typeInto(field('reason'), 'x');
    await click(submit());
    expect((writes[0]!.init.body as Record<string, unknown>).offline_ttl_seconds).toBeUndefined();
  });

  it('sends the overlap policy of the job, and max_parallel only with parallel', async () => {
    await open({ ...job, concurrency_policy: 'queue' });
    expect(field('concurrency_policy').value).toBe('queue');
    expect(document.body.querySelector('[name="max_parallel"]')).toBeNull();
    await typeInto(field('reason'), 'keep queue');
    await click(submit());
    expect(writes[0]!.init.body).toMatchObject({ concurrency_policy: 'queue' });
    expect((writes[0]!.init.body as Record<string, unknown>).max_parallel).toBeUndefined();
  });

  it('asks for 2 to 8 runs with the parallel policy and sends the number', async () => {
    await open(job);
    await typeInto(field('concurrency_policy'), 'parallel');
    await typeInto(field('max_parallel'), '9');
    await typeInto(field('reason'), 'parallel');
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('cronhub:validation.maxParallelInvalid');
    await typeInto(field('max_parallel'), '3');
    await click(submit());
    expect(writes[0]!.init.body).toMatchObject({ concurrency_policy: 'parallel', max_parallel: 3 });
  });

  it('offers the overlap policy for a Local job and sends it', async () => {
    await open({ ...job, concurrency_policy: 'queue' });
    await typeInto(field('mode'), 'local');
    expect(field('concurrency_policy').value).toBe('queue');
    await typeInto(field('schedule'), '*/5 * * * *');
    await typeInto(field('timezone'), 'UTC');
    await typeInto(field('offline_minutes'), '90');
    await typeInto(field('concurrency_policy'), 'parallel');
    await typeInto(field('max_parallel'), '3');
    await typeInto(field('reason'), 'local');
    await click(submit());
    expect(writes[0]!.init.body).toMatchObject({ mode: 'local', concurrency_policy: 'parallel', max_parallel: 3 });
  });

  it('keeps the Local explanation of the policy next to the field', async () => {
    await open({ ...job, mode: 'local', schedule: '*/5 * * * *', timezone: 'UTC', offline_ttl_seconds: 3600 });
    expect(document.body.textContent).toContain('job.concurrencyPolicyHintLocal');
  });

  it('shows the refused max_parallel on its field (422 /max_parallel)', async () => {
    writeImpl = () => { throw problem(422, [{ pointer: '/max_parallel', code: 'out_of_range', message: 'English text' }], 'validation_failed'); };
    await open({ ...job, concurrency_policy: 'parallel', max_parallel: 4 });
    await typeInto(field('reason'), 'x');
    await click(submit());
    await flush();
    expect(document.body.querySelector('[name="max_parallel"][aria-invalid="true"]')).not.toBeNull();
  });

  it('requires a reason', async () => {
    await open(job);
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('cronhub:validation.reasonRequired');
  });

  it('maps server field errors onto fields', async () => {
    writeImpl = () => { throw problem(422, [{ pointer: '/reason', code: 'too_long', message: 'English text' }], 'validation_failed'); };
    await open(job);
    await typeInto(field('reason'), 'ok');
    await click(submit());
    await flush();
    expect(document.body.querySelector('[aria-invalid="true"]')).not.toBeNull();
  });

  it('keeps local edits on 412 and offers the latest server copy for comparison', async () => {
    writeImpl = () => { throw problem(412, undefined, 'etag_mismatch'); };
    await open(job);
    await typeInto(field('reason'), 'my reason');
    await click(submit());
    await flush();
    await flush();
    // the user's typed values are still in the form
    expect(field('reason').value).toBe('my reason');
    // the latest copy is read with the single-record endpoint (no list scan) and the comparison dialog is up
    const reload = requestRaw.mock.calls.find((c) => c[0] === '/cronhub/jobs/j1' && c[1].method === 'GET');
    expect(reload?.[1].query).toEqual({ scope_id: '11111111-1111-4111-8111-111111111111' });
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/jobs')).toBe(false);
    expect(document.body.querySelectorAll('[role="dialog"]').length).toBeGreaterThan(1);
  });

  it('prefills the run maximum of the job in minutes and sends it in seconds', async () => {
    await open({ ...job, max_run_seconds: 5400 });
    expect(field('max_run_minutes').value).toBe('90');
    expect(document.body.textContent).toContain('job.maxRunHung');
    await typeInto(field('max_run_minutes'), '120');
    await typeInto(field('reason'), 'longer');
    await click(submit());
    expect(writes).toHaveLength(1);
    expect((writes[0]!.init.body as Record<string, unknown>).max_run_seconds).toBe(7200);
  });

  it('revising with an untouched run maximum sends nothing, so a value that is not whole minutes is kept exactly', async () => {
    await open({ ...job, max_run_seconds: 3630 });
    await typeInto(field('reason'), 'tweak');
    await click(submit());
    expect(writes).toHaveLength(1);
    expect((writes[0]!.init.body as Record<string, unknown>).max_run_seconds).toBeUndefined();
  });

  it('leaves the run maximum out for a new job so the server default applies, and checks the range', async () => {
    await open(null);
    expect(field('max_run_minutes').value).toBe('');
    await typeInto(field('slug'), 'fresh');
    await typeInto(field('task_policy'), 'backup@1|std@1');
    await typeInto(field('target_ids'), 'r1');
    await typeInto(field('max_run_minutes'), '361');
    await typeInto(field('reason'), 'x');
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('cronhub:validation.maxRunInvalid');
    await typeInto(field('max_run_minutes'), '');
    await click(submit());
    expect(writes).toHaveLength(1);
    expect((writes[0]!.init.body as Record<string, unknown>).max_run_seconds).toBeUndefined();
  });

  it('shows the cap refusal on the run maximum field (422 /max_run_seconds)', async () => {
    writeImpl = () => { throw problem(422, [{ pointer: '/max_run_seconds', code: 'out_of_range', message: 'above the cap' }], 'validation_failed'); };
    await open({ ...job, max_run_seconds: 21600 });
    await typeInto(field('reason'), 'try');
    await click(submit());
    expect(document.body.textContent).toContain('job.maxRunRefused');
  });
});
