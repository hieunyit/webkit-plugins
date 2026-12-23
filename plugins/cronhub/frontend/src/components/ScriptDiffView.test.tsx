/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import { ScriptDiffView } from './ScriptDiffView';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111' }),
}));

const problem = (status: number, code: string, retryAfterSeconds?: number) => new ApiError({ status, retryAfterSeconds, problem: { type: 'about:blank', title: 't', status, code } as never });
const diff = (patch: Record<string, unknown> = {}) => ({
  script_id: 's1', from_version: 1, to_version: 2, from_sha256: 'a', to_sha256: 'b', identical: false, additions: 2, deletions: 1,
  diff: ['--- v1', '+++ v2', '@@ -1,2 +1,3 @@', ' #!/bin/sh', '-echo a b', '+echo a b', '+echo c'].join('\n'), ...patch,
});
beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); });

async function render() {
  await mountAt(<ScriptDiffView scriptId="s1" from={1} to={2} />, '/cronhub/scripts/s1');
  await settle();
}

describe('ScriptDiffView', () => {
  it('asks for the diff of the path version against the other one and renders both sides', async () => {
    requestRaw.mockResolvedValue({ data: diff() });
    await render();
    const [path, init] = requestRaw.mock.calls[0]!;
    expect(path).toBe('/cronhub/scripts/s1/versions/2/diff');
    expect(init).toMatchObject({ method: 'GET', query: { scope_id: '11111111-1111-4111-8111-111111111111', against: 1 } });
    const rows = [...document.body.querySelectorAll('tbody[data-hunk] tr')];
    expect(rows).toHaveLength(4); // hunk header, context, changed pair, added line
    expect(rows[2]!.textContent).toContain('echo a');
    expect(rows[2]!.textContent).toContain('echo a b');
    expect(document.body.textContent).toContain('script.diffSummary');
  });

  it('draws NBSP in the removed line visibly, so a reviewer can tell it from a space', async () => {
    requestRaw.mockResolvedValue({ data: diff() });
    await render();
    const markers = document.body.querySelectorAll('[data-space-marker="U+00A0"]');
    expect(markers).toHaveLength(1);
    expect(markers[0]!.textContent).toBe('U+00A0');
    expect(markers[0]!.closest('td')?.className).toContain('wk-danger');
  });

  it('says so when the versions are identical', async () => {
    requestRaw.mockResolvedValue({ data: diff({ identical: true, additions: 0, deletions: 0, diff: '' }) });
    await render();
    expect(document.body.textContent).toContain('script.diffIdentical');
    expect(document.body.querySelector('table')).toBeNull();
  });

  it('429: shows the busy message with the wait time and lets the user try again', async () => {
    requestRaw.mockRejectedValueOnce(problem(429, 'rate_limited', 7)).mockResolvedValue({ data: diff() });
    await render();
    expect(document.body.textContent).toContain('script.diffBusyAfter');
    expect(document.body.textContent).not.toContain('errors.generic');
    expect(document.body.querySelector('table')).toBeNull();
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent === 'script.diffRetry')!);
    await settle();
    expect(requestRaw).toHaveBeenCalledTimes(2);
    expect(document.body.querySelector('table')).not.toBeNull();
  });

  it('429 without Retry-After falls back to the plain busy text; 403 is a normal error', async () => {
    requestRaw.mockRejectedValueOnce(problem(429, 'rate_limited'));
    await render();
    expect(document.body.textContent).toContain('script.diffBusy');
    document.body.replaceChildren();
    requestRaw.mockReset();
    requestRaw.mockRejectedValue(problem(403, 'permission_denied'));
    await render();
    expect(document.body.textContent).toContain('cronhub:errors.forbidden');
  });
});
