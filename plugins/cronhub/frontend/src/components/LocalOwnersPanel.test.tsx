/// <reference types="vitest/globals" />
import type { Job } from '../api/client';
import { flush, mount } from '../testing/harness';
import { LocalOwnersPanel } from './LocalOwnersPanel';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111' }),
}));

const job = {
  id: 'j1', scope_id: 's', env: 'dev', slug: 'edge', version: 1, active_revision_id: 'r', paused_at: null, latest_revision_id: 'r', latest_state: 'published',
  catalog_id: 'c', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'local', target_ids: ['a', 'b'], schedule: '* * * * *', timezone: 'UTC', offline_ttl_seconds: 600,
} as Job;

describe('LocalOwnersPanel', () => {
  it('shows where each machine stands in the handover', async () => {
    requestRaw.mockResolvedValue({
      data: {
        job_id: 'j1', mode: 'local', offline_ttl_seconds: 600, now: '2026-01-01T00:00:00Z',
        items: [
          { runner_id: 'a', runner_name: 'edge-a', revision_id: 'r', state: 'active', effective_from: '2026-01-01T00:00:00Z', valid_until: '2026-01-01T00:10:00Z', confirmed_at: '2026-01-01T00:00:30Z', pause_acked_at: null },
          { runner_id: 'b', runner_name: 'edge-b', revision_id: null, state: 'pending_handover', effective_from: null, valid_until: null, confirmed_at: null, pause_acked_at: null },
        ],
      },
    });
    await mount(<LocalOwnersPanel job={job} />);
    await flush();
    const rows = Array.from(document.body.querySelectorAll('tr[data-owner-state]'));
    expect(rows.map((r) => r.getAttribute('data-owner-state'))).toEqual(['active', 'pending_handover']);
    expect(rows[0]!.textContent).toContain('edge-a');
    expect(rows[1]!.textContent).toContain('owners.states.pending_handover');
    expect(requestRaw.mock.calls[0]![0]).toBe('/cronhub/jobs/j1/owners');
  });
});
