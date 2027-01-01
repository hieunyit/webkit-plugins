/// <reference types="vitest/globals" />
// The script half of the revision editor (ADR 8): pick a script and version, the accounts every target offers, typed
// arguments from the parameters contract, the root warning, the body sent and the 422 pointers.
import { ApiError } from '@hieunyit/webkit-core';
import type { Job } from '../api/client';
import { catalogJobFields } from '../testing/fixtures';
import { act, click, flush, mount, typeInto } from '../testing/harness';
import { JobEditDialog } from './JobEditDialog';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111' }),
}));

const runner = (id: string, name: string, over: Record<string, unknown>) => ({ id, scope_id: 's', env: 'dev', name, last_seen_at: null, version: 1, enrolled_by: null, enrolled_by_name: null, revoked_at: null, disabled_at: null, enabled: true, ...over });
const RUNNERS = [
  runner('r1', 'alpha', { capabilities: ['managed_script/1'], profile: { accounts: ['backup', 'deploy'], root: true, interpreters: ['bash', 'sh'] } }),
  runner('r2', 'beta', { capabilities: ['managed_script/1'], profile: { accounts: ['backup'], root: false, interpreters: ['bash'] } }),
  runner('r3', 'old', { capabilities: [], profile: {} }),
  runner('r4', 'py-only', { capabilities: ['managed_script/1'], profile: { accounts: ['backup'], interpreters: ['python3'] } }),
];
const PARAMS = [
  { name: 'count', type: 'integer', min: 1, max: 10, required: true, description: 'How many' },
  { name: 'mode', type: 'enum', values: ['fast', 'slow'], default: 'fast' },
  { name: 'dry', type: 'boolean' },
  { name: 'path', type: 'string', manual: true },
];
const version = (n: number, over: Record<string, unknown> = {}) => ({ id: `ver-${n}`, script_id: 's1', version_number: n, sha256: `${String(n).repeat(64)}`, size_bytes: 10, interpreter: 'bash', parameters: PARAMS, created_by: 'u', created_at: '2026-12-01T00:00:00Z', reason: 'x', revoked: false, ...over });
const VERSIONS = [version(3, { revoked: true }), version(2), version(1, { parameters: [] })];
const scriptJob: Job = {
  id: 'j2', scope_id: 's', env: 'dev', slug: 'nightly-script', version: 5, active_revision_id: null, paused_at: null, latest_revision_id: 'rev2', latest_state: 'published',
  catalog_id: null, catalog_version: null, policy_id: 'std', policy_version: '1', mode: 'manual', target_ids: ['r1'], schedule: null, timezone: null, offline_ttl_seconds: null, max_run_seconds: 3600,
  ...catalogJobFields, task_kind: 'script', script_version_id: 'ver-2', script_digest: '2'.repeat(64), run_as: 'backup', arguments: { count: 4, dry: true },
};
const problem = (status: number, errors?: unknown[], code = 'validation_failed') => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code, errors } as never });

let writes: Array<{ path: string; init: Record<string, unknown> }>;
let writeImpl: () => unknown;
beforeEach(() => {
  document.body.replaceChildren();
  writes = [];
  writeImpl = () => ({ data: { id: 'j', version: 1 } });
  requestRaw.mockReset();
  requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
    if (init.method === 'GET') {
      if (path === '/cronhub/catalog') return { data: { items: [] } };
      if (path === '/cronhub/runners') return { data: { items: RUNNERS } };
      if (path === '/cronhub/settings') return { data: { version: 1, offline_max_seconds: 14400, max_run_cap_seconds: 7200, catalog_id: 'backup', catalog_version: '1', policy_id: 'ws-policy', policy_version: '7' } };
      if (path === '/cronhub/scripts') return { data: { items: [{ id: 's1', scope_id: 's', slug: 'cleanup', name: 'Cleanup', description: '', version: 1, created_at: '2026-12-01T00:00:00Z', created_by: 'u' }] } };
      if (path === '/cronhub/scripts/s1/versions') return { data: { items: VERSIONS } };
      if (path === '/cronhub/jobs/j2/revisions/rev2') return { data: { id: 'rev2', task_kind: 'script', script: { script_id: 's1', slug: 'cleanup', name: 'Cleanup', version_number: 2, interpreter: 'bash', parameters: PARAMS, archived: false, revoked: false } } };
    }
    writes.push({ path, init: init as unknown as Record<string, unknown> });
    return writeImpl();
  });
});

const q = (sel: string) => document.body.querySelector<HTMLInputElement & HTMLSelectElement>(sel)!;
const field = (name: string) => q(`[name="${name}"]`);
const submit = () => document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!;
const options = (name: string) => Array.from(field(name).options).map((o) => o.value);
async function selectMany(name: string, ids: string[]) {
  await act(async () => {
    for (const o of Array.from(field(name).options)) o.selected = ids.includes(o.value);
    field(name).dispatchEvent(new Event('change', { bubbles: true }));
  });
}
async function open(job: Job | null) {
  await mount(<JobEditDialog open job={job} onClose={() => undefined} />);
  await flush();
  await flush();
}
async function pickScript() {
  await typeInto(field('task_kind'), 'script');
  await flush();
  await typeInto(field('script_id'), 's1');
  await flush();
  await flush();
}

describe('JobEditDialog, script revision', () => {
  it('hides the catalog fields for a script and defaults to the newest version that is not revoked', async () => {
    await open(null);
    expect(field('task_policy')).not.toBeNull();
    await pickScript();
    expect(document.body.querySelector('[name="task_policy"]')).toBeNull();
    expect(field('script_version_id').value).toBe('ver-2');
    // a revoked version is listed but cannot be picked
    const revoked = Array.from(field('script_version_id').options).find((o) => o.value === 'ver-3')!;
    expect(revoked.disabled).toBe(true);
    expect(document.body.querySelector('[data-testid="script-version-info"]')?.textContent).toContain('job.script.versionInfo');
  });

  it('flags targets without managed_script/1 or the interpreter and does not let them be picked', async () => {
    await open(null);
    await pickScript();
    const disabled = Array.from(field('target_ids').options).filter((o) => o.disabled).map((o) => o.value);
    expect(disabled.sort()).toEqual(['r3', 'r4']);
    expect(document.body.textContent).toContain('job.script.targetsHint');
  });

  it('offers only the accounts every selected target advertises, and root only when all opted in', async () => {
    await open(null);
    await pickScript();
    expect(field('run_as').disabled).toBe(true);
    expect(document.body.textContent).toContain('job.script.runAsPickTargets');
    await selectMany('target_ids', ['r1', 'r2']);
    expect(options('run_as')).toEqual(['', 'backup']);
    await selectMany('target_ids', ['r1']);
    expect(options('run_as')).toEqual(['', 'backup', 'deploy', 'root']);
  });

  it('warns in red when root is chosen and drops a choice the targets stop offering', async () => {
    await open(null);
    await pickScript();
    await selectMany('target_ids', ['r1']);
    expect(document.body.querySelector('[data-testid="root-warning"]')).toBeNull();
    await typeInto(field('run_as'), 'root');
    const warning = document.body.querySelector('[data-testid="root-warning"]')!;
    expect(warning.textContent).toContain('job.script.rootWarning');
    expect(warning.querySelector('[data-testid="root-badge"]')).not.toBeNull();
    expect(document.body.textContent).toContain('job.script.rootSafeHint');
    await selectMany('target_ids', ['r1', 'r2']);
    expect(field('run_as').value).toBe('');
    expect(document.body.querySelector('[data-testid="root-warning"]')).toBeNull();
  });

  it('generates typed inputs from the contract: select for enum and boolean, defaults as placeholders, a quoting reminder', async () => {
    await open(null);
    await pickScript();
    expect(field('arg_count').getAttribute('inputmode')).toBe('numeric');
    expect(field('arg_mode').tagName).toBe('SELECT');
    expect(Array.from(field('arg_mode').options).map((o) => o.value)).toEqual(['', 'fast', 'slow']);
    expect(Array.from(field('arg_dry').options).map((o) => o.value)).toEqual(['', 'true', 'false']);
    expect(document.body.querySelector('label[for="' + field('arg_count').id + '"]')?.textContent).toContain('*');
    expect(document.body.querySelector('[data-testid="quoting-reminder"]')?.textContent).toContain('job.script.quotingReminder');
  });

  it('sends task_kind, version, account and typed arguments, and no catalog fields; the policy is the workspace one', async () => {
    await open(null);
    await typeInto(field('slug'), 'cleanup-job');
    await pickScript();
    await selectMany('target_ids', ['r1']);
    await typeInto(field('run_as'), 'deploy');
    await typeInto(field('arg_count'), '4');
    await typeInto(field('arg_dry'), 'true');
    await typeInto(field('reason'), 'new script job');
    await click(submit());
    expect(writes).toHaveLength(1);
    expect(writes[0]!.path).toBe('/cronhub/jobs');
    const body = writes[0]!.init.body as Record<string, unknown>;
    expect(body).toMatchObject({ task_kind: 'script', script_version_id: 'ver-2', run_as: 'deploy', arguments: { count: 4, dry: true }, policy_id: 'ws-policy', policy_version: '7', target_ids: ['r1'], slug: 'cleanup-job' });
    expect('catalog_id' in body && body.catalog_id !== undefined).toBe(false);
    expect('catalog_version' in body && body.catalog_version !== undefined).toBe(false);
    expect(Object.keys(body.arguments as object)).not.toContain('mode');
  });

  it('checks the contract before sending: a required value and the root character set', async () => {
    await open(null);
    await typeInto(field('slug'), 'cleanup-job');
    await pickScript();
    await selectMany('target_ids', ['r1']);
    await typeInto(field('run_as'), 'root');
    await typeInto(field('reason'), 'root job');
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('job.script.issue.required');
    await typeInto(field('arg_count'), '3');
    await typeInto(field('arg_path'), 'a b');
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('job.script.issue.rootCharset');
    await typeInto(field('arg_path'), '/var/tmp');
    await click(submit());
    expect(writes).toHaveLength(1);
    expect((writes[0]!.init.body as Record<string, unknown>).arguments).toEqual({ count: 3, path: '/var/tmp' });
  });

  it('a manual job does not require a manual parameter that has no value', async () => {
    await open(null);
    await typeInto(field('slug'), 'x');
    await pickScript();
    await typeInto(field('arg_dry'), '');
    // version 1 has no parameters: nothing is required and the arguments are empty
    await typeInto(field('script_version_id'), 'ver-1');
    await selectMany('target_ids', ['r1']);
    await typeInto(field('run_as'), 'backup');
    await typeInto(field('reason'), 'no parameters');
    await click(submit());
    expect((writes[0]!.init.body as Record<string, unknown>).arguments).toEqual({});
    expect(document.body.textContent).toContain('job.script.noParameters');
  });

  it('revising a script job prefills the script, version, account and values and sends them back', async () => {
    await open(scriptJob);
    await flush();
    expect(field('task_kind').value).toBe('script');
    expect(field('script_id').value).toBe('s1');
    expect(field('script_version_id').value).toBe('ver-2');
    expect(field('run_as').value).toBe('backup');
    expect(field('arg_count').value).toBe('4');
    expect(field('arg_dry').value).toBe('true');
    expect(Array.from(field('target_ids').selectedOptions).map((o) => o.value)).toEqual(['r1']);
    // the preview states what the revision pins and what changes
    expect(document.body.querySelector('section[aria-label="job.preview"]')?.textContent).toContain('job.script.versionLine');
    await typeInto(field('arg_count'), '5');
    await typeInto(field('reason'), 'more');
    await click(submit());
    expect(writes[0]!.path).toBe('/cronhub/jobs/j2/revisions');
    const body = writes[0]!.init.body as Record<string, unknown>;
    expect(body).toMatchObject({ task_kind: 'script', script_version_id: 'ver-2', run_as: 'backup', arguments: { count: 5, dry: true }, policy_id: 'std' });
    expect(writes[0]!.init.ifMatch).toBe('"v5"');
  });

  it('sends the memory limit of a script job as bytes, and nothing when it is left empty', async () => {
    await open(null);
    await typeInto(field('slug'), 'cleanup-job');
    await pickScript();
    await selectMany('target_ids', ['r1']);
    await typeInto(field('run_as'), 'backup');
    await typeInto(field('arg_count'), '4');
    await typeInto(field('memory_max'), '4G');
    await typeInto(field('reason'), 'limited');
    expect(document.body.querySelector('section[aria-label="job.preview"]')?.textContent).toContain('4 GiB');
    await click(submit());
    expect((writes[0]!.init.body as Record<string, unknown>).memory_max).toBe(4 * 1024 ** 3);

    writes.length = 0;
    document.body.replaceChildren();
    await open(null);
    await typeInto(field('slug'), 'cleanup-job');
    await pickScript();
    await selectMany('target_ids', ['r1']);
    await typeInto(field('run_as'), 'backup');
    await typeInto(field('arg_count'), '4');
    await typeInto(field('reason'), 'unlimited');
    await click(submit());
    expect((writes[0]!.init.body as Record<string, unknown>).memory_max).toBeUndefined();
  });

  it('refuses a memory limit outside 64M to 1T or that is not a size before sending', async () => {
    for (const bad of ['32M', '2T', 'lots']) {
      writes.length = 0;
      document.body.replaceChildren();
      await open(null);
      await typeInto(field('slug'), 'cleanup-job');
      await pickScript();
      await selectMany('target_ids', ['r1']);
      await typeInto(field('run_as'), 'backup');
      await typeInto(field('arg_count'), '4');
      await typeInto(field('memory_max'), bad);
      await typeInto(field('reason'), 'bad');
      await click(submit());
      expect(writes, bad).toHaveLength(0);
      expect(document.body.textContent).toContain('cronhub:validation.memoryMaxInvalid');
    }
  });

  it('revising: the current limit is in the field; untouched sends nothing, changed sends the new bytes, emptied sends null', async () => {
    const limited: Job = { ...scriptJob, memory_max: 2 * 1024 ** 3 };
    for (const [typed, expected] of [[undefined, undefined], ['512M', 512 * 1024 ** 2], ['', null]] as const) {
      writes.length = 0;
      document.body.replaceChildren();
      await open(limited);
      await flush();
      expect(field('memory_max').value).toBe('2G');
      if (typed !== undefined) await typeInto(field('memory_max'), typed);
      await typeInto(field('reason'), 'revise');
      await click(submit());
      const body = writes[0]!.init.body as Record<string, unknown>;
      expect(body.memory_max, String(typed)).toBe(expected);
      expect('memory_max' in body && expected === undefined ? body.memory_max : undefined).toBeUndefined();
    }
  });

  it('a job without a limit shows an empty field and an unchanged revision does not send one', async () => {
    await open(scriptJob);
    await flush();
    expect(field('memory_max').value).toBe('');
    await typeInto(field('reason'), 'same');
    await click(submit());
    expect((writes[0]!.init.body as Record<string, unknown>).memory_max).toBeUndefined();
  });

  it('puts a refused limit (a target without memory_max/1) on the field', async () => {
    writeImpl = () => { throw problem(422, [{ pointer: '/memory_max', code: 'invalid_format', message: 'Target 0 does not advertise memory_max/1' }]); };
    await open(scriptJob);
    await flush();
    await typeInto(field('memory_max'), '1G');
    await typeInto(field('reason'), 'limit');
    await click(submit());
    expect(document.body.textContent).toContain('memory_max/1');
  });

  it('lists the digest of the pinned version in the preview', async () => {
    await open(scriptJob);
    await flush();
    expect(document.body.querySelector('section[aria-label="job.preview"]')?.textContent).toContain('2'.repeat(12));
  });

  it('maps 422 pointers: a value to its input, the account and the targets to their fields', async () => {
    writeImpl = () => { throw problem(422, [
      { pointer: '/arguments/count', code: 'out_of_range', message: 'English' },
      { pointer: '/run_as', code: 'run_as_not_offered', message: 'English' },
      { pointer: '/target_ids/0', code: 'x', message: 'English' },
      { pointer: '/parameters/3/pattern', code: 'x', message: 'English' },
    ]); };
    await open(null);
    await typeInto(field('slug'), 'x');
    await pickScript();
    await selectMany('target_ids', ['r1']);
    await typeInto(field('run_as'), 'backup');
    await typeInto(field('arg_count'), '4');
    await typeInto(field('reason'), 'try');
    await click(submit());
    await flush();
    const text = document.body.textContent ?? '';
    expect(field('arg_count').getAttribute('aria-invalid')).toBe('true');
    expect(text).toContain('job.script.issue.server');
    expect(field('run_as').getAttribute('aria-invalid')).toBe('true');
    expect(text).toContain('job.script.runAsNotOffered');
    expect(text).toContain('job.script.targetRefused');
    expect(text).toContain('job.script.parameterRefused');
  });

  it('shows a revoked version refusal as a conflict message, not as a field error', async () => {
    writeImpl = () => { throw problem(409, undefined, 'script_revoked'); };
    await open(null);
    await typeInto(field('slug'), 'x');
    await pickScript();
    await selectMany('target_ids', ['r1']);
    await typeInto(field('run_as'), 'backup');
    await typeInto(field('arg_count'), '4');
    await typeInto(field('reason'), 'try');
    await click(submit());
    await flush();
    expect(document.body.textContent).toContain('cronhub:errors.scriptRevoked');
  });

  it('a catalog job opens in catalog mode without the script fields', async () => {
    await open({ ...scriptJob, task_kind: 'catalog', catalog_id: 'backup', catalog_version: '1', script_version_id: null, run_as: 'catalog', arguments: {} });
    expect(field('task_kind').value).toBe('catalog');
    expect(document.body.querySelector('[name="script_id"]')).toBeNull();
    expect(document.body.querySelector('[name="memory_max"]')).toBeNull();
  });
});
