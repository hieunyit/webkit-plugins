/// <reference types="vitest/globals" />
import type { JobRevision } from '../api/client';
import { catalogRevisionFields } from '../testing/fixtures';
import { mount } from '../testing/harness';
import { RevisionDiff } from './RevisionDiff';

const rev = (over: Partial<JobRevision>): JobRevision => ({
  id: 'r', job_id: 'j', revision_number: 1, state: 'published', active: false, rollback_of_id: null,
  catalog_id: 'backup', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'manual', target_mode: 'pinned',
  target_ids: ['a'], schedule: null, timezone: null, offline_ttl_seconds: null, max_run_seconds: 3600, created_by: 'u', created_at: '2026-01-01T00:00:00Z',
  submitted_at: null, decided_at: null, published_at: null, ...catalogRevisionFields, ...over,
});

describe('RevisionDiff, memory limit', () => {
  it('lists the memory limit row with both sizes, and "not set" for the machine default', async () => {
    const view = await mount(<RevisionDiff selected={rev({ revision_number: 2, memory_max: 2 * 1024 ** 3 })} active={rev({})} />);
    const rows = [...view.container.querySelectorAll('tbody tr')];
    expect(rows).toHaveLength(1);
    expect(rows[0]!.textContent).toContain('jobFields.memory_max');
    expect(rows[0]!.textContent).toContain('2 GiB');
    expect(rows[0]!.textContent).toContain('common.notSet');
    view.unmount();
  });
});
