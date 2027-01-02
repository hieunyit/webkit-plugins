/// <reference types="vitest/globals" />
import { click, flush, mount } from '../testing/harness';
import { useRunnerNames } from './useRunnerNames';

const RUNNER = '3f2c1d4e-8a7b-4c6d-9e0f-1a2b3c4d5e6f';
const requestRaw = vi.fn();
const api = { requestRaw, GET: async (path: string, init: object) => (await requestRaw(path, { method: 'GET', ...init })).data };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
}));

function Names({ ids, enabled }: { ids: string[]; enabled?: boolean }) {
  const { name } = useRunnerNames(enabled);
  return <p>{ids.map(name).join('|')}</p>;
}

beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); requestRaw.mockResolvedValue({ data: { items: [{ id: RUNNER, name: 'db-1' }] } }); });

describe('useRunnerNames', () => {
  it('reads a runner by its name and an unlisted one as unknown, never by id', async () => {
    const view = await mount(<Names ids={[RUNNER, 'other-id']} />);
    await flush();
    expect(view.container.textContent).toBe('db-1|common.unknownRunner');
    expect(requestRaw.mock.calls[0]![0]).toBe('/cronhub/runners');
    view.unmount();
  });

  it('load waits for the list, so a text built once never freezes "loading"', async () => {
    let resolved: (id: string) => string = () => '';
    function Loader() {
      const { load } = useRunnerNames(false);
      return <button type="button" onClick={() => void load().then((r) => { resolved = r; })}>go</button>;
    }
    const view = await mount(<Loader />);
    expect(requestRaw).not.toHaveBeenCalled();
    await click(view.container.querySelector('button')!);
    expect(resolved(RUNNER)).toBe('db-1');
    expect(resolved('other-id')).toBe('common.unknownRunner');
    view.unmount();
  });

  it('falls back to the short id when the list cannot be read', async () => {
    requestRaw.mockRejectedValue(new Error('down'));
    let resolved: (id: string) => string = () => '';
    function Loader() {
      const { load } = useRunnerNames(false);
      return <button type="button" onClick={() => void load().then((r) => { resolved = r; })}>go</button>;
    }
    const view = await mount(<Loader />);
    await click(view.container.querySelector('button')!);
    expect(resolved(RUNNER)).toBe('3f2c1d4e…');
    view.unmount();
  });

  it('reads nothing while disabled', async () => {
    const view = await mount(<Names ids={[RUNNER]} enabled={false} />);
    await flush();
    expect(view.container.textContent).toBe('3f2c1d4e…'); // no list: the short id, not a name
    expect(requestRaw).not.toHaveBeenCalled();
    view.unmount();
  });
});
