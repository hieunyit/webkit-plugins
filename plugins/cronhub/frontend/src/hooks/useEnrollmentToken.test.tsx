/// <reference types="vitest/globals" />
import { QueryClientProvider } from '@tanstack/react-query';
import { act, mount } from '../testing/harness';
import { EnrollmentTokenDialog } from '../components/EnrollmentTokenDialog';
import { useEnrollmentToken } from './useEnrollmentToken';

let scope = 's1';
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ scope }),
}));

let api: ReturnType<typeof useEnrollmentToken>;
function Probe() {
  api = useEnrollmentToken();
  return <EnrollmentTokenDialog token={api.token} replayed={api.replayed} onClose={api.clear} />;
}
const text = () => document.body.textContent ?? '';
const tokenInput = () => document.body.querySelector<HTMLInputElement>('input[readonly]');

beforeEach(() => { document.body.replaceChildren(); scope = 's1'; });

describe('enrollment token hygiene', () => {
  it('shows the token once in a dialog and removes it from the DOM on close', async () => {
    const m = await mount(<Probe />);
    expect(tokenInput()).toBeNull();
    await act(async () => api.show('tok-secret-123'));
    expect(tokenInput()?.value).toBe('tok-secret-123');
    await act(async () => api.clear());
    expect(tokenInput()).toBeNull();
    expect(text()).not.toContain('tok-secret-123');
    m.unmount();
  });

  it('copies through the clipboard, with a copy button', async () => {
    const writeText = vi.fn(async () => undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    await mount(<Probe />);
    await act(async () => api.show('tok-1'));
    const copy = [...document.body.querySelectorAll('button')].find((b) => b.textContent === 'runner.copyToken')!;
    await act(async () => copy.click());
    expect(writeText).toHaveBeenCalledWith('tok-1');
  });

  it('never puts the token in the URL', async () => {
    await mount(<Probe />);
    await act(async () => api.show('tok-secret-456'));
    expect(location.href).not.toContain('tok-secret-456');
    expect(location.search + location.hash).toBe('');
  });

  it('is cleared when the workspace changes', async () => {
    const m = await mount(<Probe />);
    await act(async () => api.show('tok-789'));
    expect(tokenInput()).not.toBeNull();
    scope = 's2';
    await act(async () => { m.root.render(<QueryClientProvider client={m.client}><Probe /></QueryClientProvider>); });
    expect(api.token).toBe('');
    expect(tokenInput()).toBeNull();
  });

  it('says the token was already shown once instead of opening an empty dialog', async () => {
    await mount(<Probe />);
    await act(async () => api.show(''));
    expect(tokenInput()).toBeNull();
    expect(text()).toContain('runner.tokenReplayed');
    await act(async () => api.clear());
    expect(text()).not.toContain('runner.tokenReplayed');
  });
});
