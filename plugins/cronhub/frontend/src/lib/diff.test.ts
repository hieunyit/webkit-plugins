/// <reference types="vitest/globals" />
import type { JobRevision } from '../api/client';
import { catalogRevisionFields } from '../testing/fixtures';
import { diffRevisions } from './diff';

const rev = (over: Partial<JobRevision>): JobRevision => ({
  id: 'r', job_id: 'j', revision_number: 1, state: 'published', active: false, rollback_of_id: null,
  catalog_id: 'backup', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'manual', target_mode: 'pinned',
  target_ids: ['a'], schedule: null, timezone: null, offline_ttl_seconds: null, max_run_seconds: 3600, created_by: 'u', created_at: '2026-01-01T00:00:00Z',
  submitted_at: null, decided_at: null, published_at: null, ...catalogRevisionFields, ...over,
});

describe('diffRevisions', () => {
  it('lists only changed fields', () => {
    const changes = diffRevisions(rev({}), rev({ catalog_version: '2', target_ids: ['a', 'b'], schedule: '0 * * * *', mode: 'central', timezone: 'Asia/Tokyo' }));
    expect(changes.map((c) => c.field)).toEqual(['catalog_version', 'mode', 'target_ids', 'schedule', 'timezone']);
    expect(changes.find((c) => c.field === 'target_ids')).toMatchObject({ from: 'a', to: 'a, b' });
  });
  it('shows a changed maximum run time to the approver', () => {
    expect(diffRevisions(rev({}), rev({ max_run_seconds: 10800 }))).toEqual([{ field: 'max_run_seconds', from: '3600', to: '10800' }]);
  });
  it('shows a changed memory limit as a size, and a removed one as not set', () => {
    expect(diffRevisions(rev({}), rev({ memory_max: 4 * 1024 ** 3 }))).toEqual([{ field: 'memory_max', from: '', to: '4 GiB' }]);
    expect(diffRevisions(rev({ memory_max: 512 * 1024 ** 2 }), rev({ memory_max: null }))).toEqual([{ field: 'memory_max', from: '512 MiB', to: '' }]);
    expect(diffRevisions(rev({ memory_max: 1024 ** 3 }), rev({ memory_max: 2 * 1024 ** 3 }))).toEqual([{ field: 'memory_max', from: '1 GiB', to: '2 GiB' }]);
  });
  it('treats a revision from a server before memory_max as having no limit', () => {
    const old = rev({});
    delete (old as Partial<JobRevision>).memory_max;
    expect(diffRevisions(old, rev({}))).toEqual([]);
  });
  it('is empty for identical revisions', () => {
    expect(diffRevisions(rev({}), rev({ id: 'other' }))).toEqual([]);
  });
});

describe('script revisions', () => {
  it('shows the task kind, version, digest, account and argument values that change', () => {
    const catalogRev = rev({});
    const scriptRev = rev({ catalog_id: null, catalog_version: null, task_kind: 'script', script_version_id: 'v2', script_digest: 'ab12', run_as: 'root', arguments: { b: 2, a: 'x' } });
    const fields = diffRevisions(catalogRev, scriptRev).map((c) => c.field);
    expect(fields).toEqual(['catalog_id', 'catalog_version', 'task_kind', 'script_version_id', 'script_digest', 'run_as', 'arguments']);
    expect(diffRevisions(catalogRev, scriptRev).find((c) => c.field === 'arguments')).toMatchObject({ from: '', to: 'a=x, b=2' });
  });
});
