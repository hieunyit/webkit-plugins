/// <reference types="vitest/globals" />
import { mountAt, settle } from '../testing/router';
import RunnersTab from './RunnersTab';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'scope-1', user: { id: 'me' } }),
  usePermission: () => ({ allowed: false, isLoading: false }),
}));

const lastQuery = () => requestRaw.mock.calls.at(-1)![1].query as Record<string, unknown>;
beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); requestRaw.mockResolvedValue({ data: { items: [] } }); });

describe('RunnersTab filters', () => {
  it('sends enabled/revoked as booleans together with env, q and the page token', async () => {
    await mountAt(<RunnersTab />, '/cronhub/runners?enabled=true&revoked=false&env=staging&q=run&page_token=tok');
    await settle();
    expect(lastQuery()).toMatchObject({ enabled: true, revoked: false, env: 'staging', q: 'run', page_token: 'tok' });
  });

  it('sends nothing for an unset boolean filter', async () => {
    await mountAt(<RunnersTab />, '/cronhub/runners');
    await settle();
    expect(lastQuery().enabled).toBeUndefined();
    expect(lastQuery().revoked).toBeUndefined();
  });
});
