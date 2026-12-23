/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import ScriptDetailPage from './ScriptDetailPage';

const requestRaw = vi.fn();
const state = { granted: new Set<string>() };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: false }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/nav')>()),
  useRouteParam: () => 's1',
  useBackToList: () => vi.fn(),
  useCronHubNavigate: () => vi.fn(),
}));

const script = { id: 's1', scope_id: 'sc', slug: 'backup', name: 'Backup', description: 'Nightly dump', version: 3, created_at: '2026-12-01T00:00:00Z', created_by: 'u', create_reason: 'c', latest_version_id: 'v2', latest_version_number: 2, latest_sha256: 'cd'.repeat(32), latest_interpreter: 'bash', latest_size_bytes: 20 };
const meta = (n: number, extra: Record<string, unknown> = {}) => ({ id: `v${n}`, script_id: 's1', version_number: n, sha256: `${n}`.repeat(64), size_bytes: 10 * n, interpreter: 'bash', parameters: [{ name: 'mode', type: 'enum', values: ['a', 'b'], manual: true }], created_by: 'u', created_at: '2026-12-01T00:00:00Z', reason: `why ${n}`, revoked: false, ...extra });
const problem = (status: number, code: string) => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code } as never });

let versionBody: (n: number) => unknown;
beforeEach(() => {
  document.body.replaceChildren();
  requestRaw.mockReset();
  state.granted = new Set();
  versionBody = (n) => meta(n);
  requestRaw.mockImplementation(async (path: string) => {
    if (path === '/cronhub/scripts/s1') return { data: script };
    if (path === '/cronhub/scripts/s1/versions') return { data: { items: [versionBody(2), versionBody(1)], total_size: 2 } };
    const v = /versions\/(\d+)$/.exec(path);
    if (v) return { data: versionBody(Number(v[1])) };
    if (path.endsWith('/diff')) return { data: { script_id: 's1', from_version: 1, to_version: 2, identical: false, additions: 1, deletions: 0, from_sha256: 'a', to_sha256: 'b', diff: '@@ -1 +1,2 @@\n a\n+b' } };
    return { data: {} };
  });
});

const text = () => document.body.textContent ?? '';
const buttonsNamed = (label: string) => [...document.body.querySelectorAll<HTMLButtonElement>('button')].filter((b) => b.textContent === label || b.getAttribute('aria-label')?.includes(label));
async function render(granted: string[]) {
  state.granted = new Set(granted);
  await mountAt(<ScriptDetailPage />, '/cronhub/scripts/s1');
  await settle();
}

describe('ScriptDetailPage', () => {
  it('writer: sees the source with line numbers, the contract, the diff picker and write actions', async () => {
    versionBody = (n) => meta(n, { content: '#!/bin/bash\necho hi\n' });
    await render(['cronhub:write']);
    expect(text()).toContain('backup');
    const source = document.body.querySelector('[role="region"][aria-label="script.sourceOf"]');
    expect(source?.textContent).toContain('echo hi');
    expect(source?.querySelectorAll('tr')).toHaveLength(3);
    expect(text()).toContain('script.diffTitle');
    expect(buttonsNamed('actions.addVersion').length).toBeGreaterThan(0);
    expect(buttonsNamed('actions.archive').length).toBeGreaterThan(0);
    expect(buttonsNamed('actions.revokeVersion')).toHaveLength(0);
    expect(text()).not.toContain('script.metadataOnly');
  });

  it('approver without write: sees the source and the diff but cannot add a version or archive', async () => {
    versionBody = (n) => meta(n, { content: 'echo hi\n' });
    await render(['cronhub:approve']);
    expect(document.body.querySelector('[role="region"][aria-label="script.sourceOf"]')).not.toBeNull();
    expect(text()).toContain('script.diffTitle');
    expect(buttonsNamed('actions.addVersion')).toHaveLength(0);
    expect(buttonsNamed('actions.archive')).toHaveLength(0);
  });

  it('viewer: a metadata-only response shows digest and contract, no source, no diff, no write actions, and is not an error', async () => {
    await render([]);
    expect(text()).toContain('script.noSourceForYou');
    expect(text()).toContain('script.metadataOnly');
    expect(document.body.querySelector('[role="region"][aria-label="script.sourceOf"]')).toBeNull();
    expect(text()).not.toContain('script.diffTitle');
    expect(text()).toContain('mode');
    expect(text()).toContain('enum (a, b)');
    expect(text()).toContain('cdcdcdcdcdcd');
    expect(buttonsNamed('actions.addVersion')).toHaveLength(0);
    expect(requestRaw.mock.calls.some((c) => String(c[0]).endsWith('/diff'))).toBe(false);
    expect(document.body.querySelector('[role="alert"]')).toBeNull();
  });

  it('viewer never sees source even when a response unexpectedly omits or carries nothing: no content key is rendered as text', async () => {
    versionBody = (n) => meta(n, { content: undefined });
    await render([]);
    expect(text()).toContain('script.noSourceForYou');
  });

  it('manager: offers revoke on a version that is not revoked, with a reason dialog that sends no If-Match', async () => {
    versionBody = (n) => meta(n, n === 1 ? { revoked: true, revoked_at: '2026-12-02T00:00:00Z', revoke_reason: 'bad' } : {});
    await render(['cronhub:manage']);
    expect(buttonsNamed('actions.revokeVersion')).toHaveLength(1);
    expect(text()).toContain('script.revokedBadge');
    await click(buttonsNamed('actions.revokeVersion')[0]!);
    expect(document.body.textContent).toContain('script.consequence.revoke');
    const reason = document.body.querySelector<HTMLInputElement>('[role="dialog"] input')!;
    const { typeInto } = await import('../testing/harness');
    await typeInto(reason, 'leaked path');
    await click(document.body.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!);
    await click(document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!);
    const call = requestRaw.mock.calls.find((c) => String(c[0]).endsWith('/revoke'))!;
    expect(call[0]).toBe('/cronhub/scripts/s1/versions/2/revoke');
    expect(call[1].ifMatch).toBeUndefined();
    expect(call[1].body).toEqual({ reason: 'leaked path' });
  });

  it('selecting an older version and a version to compare asks the diff endpoint with against=', async () => {
    versionBody = (n) => meta(n, { content: `v${n}\n` });
    await render(['cronhub:write']);
    const select = [...document.body.querySelectorAll('select')].find((s) => s.closest('label')?.textContent?.includes('script.diffAgainst'))!;
    const { typeInto } = await import('../testing/harness');
    await typeInto(select, '1');
    await settle();
    const call = requestRaw.mock.calls.find((c) => String(c[0]).endsWith('/diff'))!;
    expect(call[0]).toBe('/cronhub/scripts/s1/versions/2/diff');
    expect(call[1].query.against).toBe(1);
  });

  it('shows not-found without a retry for a script outside the scope', async () => {
    requestRaw.mockImplementation(async () => { throw problem(404, 'not_found'); });
    await render([]);
    expect(text()).toContain('script.backToList');
    expect([...document.body.querySelectorAll('button')].some((b) => b.textContent === 'app.retry')).toBe(false);
  });
});
