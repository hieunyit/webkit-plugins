/// <reference types="vitest/globals" />
import { mountAt, settle } from '../testing/router';
import ExecutionDetailPage from './ExecutionDetailPage';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: () => ({ allowed: false, isLoading: false }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/nav')>()),
  useRouteParam: () => 'exec-1', useBackToList: () => vi.fn(), useCronHubNavigate: () => vi.fn(),
}));

const execution = (over: Record<string, unknown>) => ({
  id: 'exec-1', scope_id: 's', env: 'prod', job_id: 'job-1', slug: 'nightly', revision_id: 'rev-1', revision_number: 4, trigger_kind: 'manual', scheduled_for_utc: null, parent_id: null, created_at: '2026-12-22T00:00:00Z',
  task_kind: 'catalog', script: null, arguments: null, effective_args_digest: null, targets: [], ...over,
});
beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); });

describe('ExecutionDetailPage, script execution', () => {
  it('shows the script, version, digest, interpreter, account, Manual values and the effective digest, never the source', async () => {
    requestRaw.mockResolvedValue({ data: execution({
      task_kind: 'script',
      script: { script_id: 's1', slug: 'cleanup', name: 'Cleanup', script_version_id: 'v2', version_number: 2, sha256: 'a'.repeat(64), interpreter: 'python3', run_as: 'root' },
      arguments: { mode: 'fast', count: 3 }, effective_args_digest: 'c'.repeat(64),
    }) });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    const section = document.body.querySelector('[data-testid="execution-script"]')!;
    expect(section.textContent).toContain('Cleanup');
    expect(section.textContent).toContain('run.script.versionNumber');
    expect(section.textContent).toContain('a'.repeat(64));
    expect(section.textContent).toContain('c'.repeat(64));
    expect(section.textContent).toContain('script.interpreters.python3');
    expect(section.querySelector('[data-testid="root-badge"]')).not.toBeNull();
    const rows = [...section.querySelectorAll('tbody tr')].map((r) => r.textContent);
    expect(rows).toEqual(['count3', 'modefast']);
    expect(requestRaw.mock.calls.every((c) => !String(c[0]).includes('/scripts/'))).toBe(true);
  });

  it('a script account other than root has no root badge, and a run without Manual values says so', async () => {
    requestRaw.mockResolvedValue({ data: execution({
      task_kind: 'script',
      script: { script_id: 's1', slug: 'cleanup', name: 'Cleanup', script_version_id: 'v2', version_number: 2, sha256: 'a'.repeat(64), interpreter: 'bash', run_as: 'backup' },
      effective_args_digest: 'c'.repeat(64),
    }) });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    const section = document.body.querySelector('[data-testid="execution-script"]')!;
    expect(section.querySelector('[data-testid="root-badge"]')).toBeNull();
    expect(section.textContent).toContain('backup');
    expect(section.textContent).toContain('run.script.noManualValues');
  });

  it('a catalog execution has no script section', async () => {
    requestRaw.mockResolvedValue({ data: execution({}) });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(document.body.querySelector('[data-testid="execution-script"]')).toBeNull();
  });
});
