/// <reference types="vitest/globals" />
import type { Script } from '../api/client';
import { click } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import ScriptsTab from './ScriptsTab';

const requestRaw = vi.fn();
const goto = vi.fn();
const state = { granted: new Set<string>(), loading: false };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: state.loading }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/nav')>()), useCronHubNavigate: () => goto }));

const base: Script = { id: 's', scope_id: 'sc', slug: 'a', name: 'A', description: '', version: 1, created_at: '2026-12-01T00:00:00Z', created_by: 'u', latest_version_id: 'v', latest_version_number: 3, latest_sha256: 'ef'.repeat(32), latest_interpreter: 'python3', latest_size_bytes: 1234 };
const items: Script[] = [{ ...base, id: 's1', slug: 'live-one' }, { ...base, id: 's2', slug: 'old-one', archived_at: '2026-12-05T00:00:00Z' }];
const rowButtons = () => [...document.body.querySelectorAll<HTMLButtonElement>('table button')].map((b) => b.textContent);

async function render(granted: string[], url = '/cronhub/scripts') {
  state.granted = new Set(granted);
  requestRaw.mockImplementation(async () => ({ data: { items, total_size: 2 } }));
  const m = await mountAt(<ScriptsTab />, url);
  await settle();
  return m;
}
beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); goto.mockReset(); state.loading = false; });

describe('ScriptsTab', () => {
  it('lists metadata only: slug, interpreter, version, short digest and size; no content is requested', async () => {
    await render([]);
    const t = document.body.textContent ?? '';
    expect(t).toContain('live-one');
    expect(t).toContain('python3');
    expect(t).toContain('v3');
    expect(t).toContain('efefefefefef');
    expect(t).not.toContain('efefefefefefef');
    expect(t).toContain('script.archivedBadge');
    const [path, init] = requestRaw.mock.calls[0]!;
    expect(path).toBe('/cronhub/scripts');
    expect(init.query).toMatchObject({ scope_id: '11111111-1111-4111-8111-111111111111', include_total: true });
  });

  it('read-only users get no create or row actions', async () => {
    await render([]);
    expect(rowButtons()).toEqual([]);
    const create = [...document.body.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === 'script.createAction')!;
    expect(create.disabled || create.getAttribute('aria-disabled') === 'true').toBe(true);
  });

  it('writers get add version and archive on active scripts only', async () => {
    await render(['cronhub:write']);
    const rows = [...document.body.querySelectorAll('table tbody tr')];
    const of = (slug: string) => rows.find((r) => r.textContent?.includes(slug))!.textContent ?? '';
    expect(of('live-one')).toContain('actions.addVersion');
    expect(of('live-one')).toContain('actions.archive');
    expect(of('old-one')).not.toContain('actions.archive');
    expect(of('old-one')).not.toContain('actions.addVersion');
  });

  it('archive asks for a reason and confirmation and sends If-Match with the row version', async () => {
    await render(['cronhub:write']);
    await click([...document.body.querySelectorAll<HTMLButtonElement>('table button')].find((b) => b.textContent === 'actions.archive')!);
    expect(document.body.textContent).toContain('script.consequence.archive');
    const { typeInto } = await import('../testing/harness');
    await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input')!, 'obsolete');
    requestRaw.mockImplementation(async () => ({ data: { id: 's1', version: 2 } }));
    await click(document.body.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!);
    await click(document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!);
    const call = requestRaw.mock.calls.find((c) => String(c[0]).endsWith('/archive'))!;
    expect(call[0]).toBe('/cronhub/scripts/s1/archive');
    expect(call[1]).toMatchObject({ ifMatch: '"v1"', body: { reason: 'obsolete' } });
  });

  it('keeps filters in the URL and sends them as query parameters', async () => {
    await render([], '/cronhub/scripts?interpreter=bash&archived=true&q=ba');
    const q = requestRaw.mock.calls[0]![1].query;
    expect(q).toMatchObject({ interpreter: 'bash', archived: true, q: 'ba' });
  });
});
