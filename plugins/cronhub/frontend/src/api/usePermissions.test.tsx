/// <reference types="vitest/globals" />
import { mount } from '../testing/harness';
import { useCronHubPermissions, type CronHubPermissions } from './usePermissions';

const state = { loading: false, granted: new Set<string>() };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  usePermission: (permission: string) => ({ allowed: state.granted.has(permission), isLoading: state.loading }),
}));

let seen: CronHubPermissions;
function Probe({ scope }: { scope: string }) {
  seen = useCronHubPermissions(scope);
  return null;
}

describe('useCronHubPermissions', () => {
  it('reports loading instead of denial while permissions load', async () => {
    state.loading = true;
    state.granted = new Set(['cronhub:write']);
    await mount(<Probe scope="s1" />);
    expect(seen.isLoading).toBe(true);
    expect(seen.can.write).toBe(false);
  });

  it('maps each action to its own permission', async () => {
    state.loading = false;
    state.granted = new Set(['cronhub:approve', 'cronhub:cancel']);
    await mount(<Probe scope="s1" />);
    expect(seen.isLoading).toBe(false);
    expect(seen.can).toMatchObject({ approve: true, cancel: true, manage: false, write: false, publish: false, run: false, logs: false });
  });

  it('allows nothing without a scope', async () => {
    state.granted = new Set(['cronhub:manage']);
    await mount(<Probe scope="" />);
    expect(seen.can.manage).toBe(false);
  });
});
