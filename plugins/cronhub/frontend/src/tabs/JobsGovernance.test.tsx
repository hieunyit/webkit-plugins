/// <reference types="vitest/globals" />
// Governance UI of 0.6.0: the approval_kind filter and badge, the self-approval notice of the approve dialog, the
// publish dialog copy (drain, pause cleared, Local handover) and the run maximum shown to the approver.
import type { Job } from '../api/client';
import { catalogJobFields } from '../testing/fixtures';
import { click } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import JobsTab from './JobsTab';

const requestRaw = vi.fn();
const state = { granted: new Set<string>() };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: false }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/nav')>()), useCronHubNavigate: () => vi.fn() }));

const base: Job = {
  id: 'j', scope_id: 's', env: 'dev', slug: 'job-a', version: 1, active_revision_id: null, paused_at: null, latest_revision_id: 'rev-1', latest_state: 'approved',
  catalog_id: 'c', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'central', target_ids: ['x'], schedule: '0 * * * *', timezone: 'UTC', offline_ttl_seconds: null, max_run_seconds: 21600, ...catalogJobFields,
};
let jobs: Job[];
let revisionAuthor: string;
let inFlight: number;
let activeMaxRun: number;
let rootTargets: { root_target_ids?: string[]; root_unreported_target_ids?: string[] };
beforeEach(() => {
  rootTargets = {};
  document.body.replaceChildren();
  requestRaw.mockReset();
  state.granted = new Set();
  jobs = [base];
  revisionAuthor = 'me';
  inFlight = 0;
  activeMaxRun = 7200;
  requestRaw.mockImplementation(async (path: string) => {
    if (path === '/cronhub/jobs') return { data: { items: jobs } };
    if (path === '/cronhub/runs') return { data: { items: [], total_size: inFlight } };
    if (path === '/cronhub/runners') return { data: { items: [{ id: 'x', name: 'db-1' }, { id: 'y', name: 'old-1' }] } };
    if (path.includes('/revisions/')) return { data: { id: path.split('/').pop(), max_run_seconds: path.endsWith('active-rev') ? activeMaxRun : 21600, job_id: 'j', revision_number: 2, state: 'submitted', active: false, catalog_id: 'c', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'central', target_mode: 'pinned', target_ids: ['x'], schedule: null, timezone: null, offline_ttl_seconds: null, created_by: revisionAuthor, created_at: '2026-12-01T00:00:00Z', ...rootTargets } };
    return { data: {} };
  });
});

const dialogText = () => document.body.querySelector('[role="dialog"]')?.textContent ?? '';
const rowButton = (label: string) => [...document.body.querySelectorAll<HTMLButtonElement>('table button')].find((b) => b.textContent === label)!;
async function render(granted: string[], url = '/cronhub/jobs') {
  state.granted = new Set(granted);
  await mountAt(<JobsTab />, url);
  await settle();
}

describe('approval kind', () => {
  it('sends the approval_kind filter and keeps it in the URL', async () => {
    await render([], '/cronhub/jobs?approval_kind=self');
    expect(requestRaw.mock.calls.find((c) => c[0] === '/cronhub/jobs')![1].query.approval_kind).toBe('self');
  });

  it('badges a job whose latest revision was self-approved, and only that one', async () => {
    jobs = [{ ...base, id: 'a', slug: 'self-job', latest_approval_kind: 'self' }, { ...base, id: 'b', slug: 'other-job', latest_approval_kind: 'independent' }];
    await render([]);
    const rows = [...document.body.querySelectorAll('table tbody tr')];
    expect(rows.find((r) => r.textContent?.includes('self-job'))!.textContent).toContain('job.selfApproved');
    expect(rows.find((r) => r.textContent?.includes('other-job'))!.textContent).not.toContain('job.selfApproved');
  });
});

describe('approve dialog', () => {
  it('tells the author they are approving their own revision, and shows the run maximum', async () => {
    jobs = [{ ...base, latest_state: 'submitted' }];
    await render(['cronhub:approve']);
    await click(rowButton('actions.approve'));
    await settle();
    expect(document.body.querySelector('[data-testid="self-approval-notice"]')?.textContent).toContain('job.selfApprovalNotice');
    expect(dialogText()).toContain('job.maxRunLine');
  });

  it('does not show the notice when someone else wrote the revision', async () => {
    revisionAuthor = 'someone-else';
    jobs = [{ ...base, latest_state: 'submitted' }];
    await render(['cronhub:approve']);
    await click(rowButton('actions.approve'));
    await settle();
    expect(document.body.querySelector('[data-testid="self-approval-notice"]')).toBeNull();
    expect(dialogText()).toContain('job.maxRunLine');
  });
});

describe('root catalog targets (ADR 4.3)', () => {
  it('badges the targets that run the catalog entry as root and warns about runners too old to say', async () => {
    rootTargets = { root_target_ids: ['x'], root_unreported_target_ids: ['y'] };
    jobs = [{ ...base, latest_state: 'approved' }];
    await render(['cronhub:publish']);
    await click(rowButton('actions.publish'));
    await settle();
    const root = document.body.querySelector('[data-testid="catalog-root-targets"]');
    expect(root?.querySelector('[data-testid="root-badge"]')).not.toBeNull();
    expect(root?.textContent).toContain('job.catalogRoot.targets');
    expect(document.body.querySelector('[data-testid="catalog-root-unreported"]')?.textContent).toContain('job.catalogRoot.unreported');
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/runners')).toBe(true);
  });

  it('shows nothing when no target marks the entry and none is too old', async () => {
    rootTargets = { root_target_ids: [], root_unreported_target_ids: [] };
    jobs = [{ ...base, latest_state: 'submitted' }];
    await render(['cronhub:approve']);
    await click(rowButton('actions.approve'));
    await settle();
    expect(dialogText()).toContain('job.maxRunLine');
    expect(document.body.querySelector('[data-testid="catalog-root-targets"]')).toBeNull();
    expect(document.body.querySelector('[data-testid="catalog-root-unreported"]')).toBeNull();
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/runners')).toBe(false);
  });
});

describe('publish dialog copy', () => {
  it('explains drain; a Local job adds the handover time (twice the run maximum), a paused job says publishing clears the pause', async () => {
    jobs = [{ ...base, mode: 'local', paused_at: '2026-12-01T00:00:00Z', active_revision_id: 'active-rev', max_run_seconds: 21600 }];
    await render(['cronhub:publish']);
    await click(rowButton('actions.publish'));
    await settle();
    expect(dialogText()).toContain('job.consequence.publishDrain');
    expect(dialogText()).toContain('job.consequence.publishClearsPause');
    expect(dialogText()).toContain('job.consequence.publishLocal');
    // The numbers come from the ACTIVE revision (2 h), not from the revision being published (6 h).
    expect(requestRaw.mock.calls.some((c) => String(c[0]).endsWith('/revisions/active-rev'))).toBe(true);
  });

  it('a job never published has no previous runs, so no drain sentence', async () => {
    await render(['cronhub:publish']);
    await click(rowButton('actions.publish'));
    await settle();
    expect(dialogText()).not.toContain('job.consequence.publishDrain');
  });

  it('a running Central job that is not paused gets neither the pause nor the Local sentence', async () => {
    jobs = [{ ...base, active_revision_id: 'active-rev' }];
    await render(['cronhub:publish']);
    await click(rowButton('actions.publish'));
    await settle();
    expect(dialogText()).toContain('job.consequence.publishDrain');
    expect(dialogText()).not.toContain('job.consequence.publishClearsPause');
    expect(dialogText()).not.toContain('job.consequence.publishLocal');
    expect(dialogText()).not.toContain('job.inFlight');
  });

  it('counts runs still in flight and links to them', async () => {
    inFlight = 2;
    await render(['cronhub:publish']);
    await click(rowButton('actions.publish'));
    await settle();
    expect(dialogText()).toContain('job.inFlight');
    expect(dialogText()).toContain('job.inFlightOpen');
    const run = requestRaw.mock.calls.find((c) => c[0] === '/cronhub/runs')![1].query;
    // claimed attempts have not started and follow the new revision, so only running and cancelling ones count
    const statuses = requestRaw.mock.calls.filter((c) => c[0] === '/cronhub/runs').map((c) => c[1].query.status).sort();
    expect(statuses).toEqual(['cancel_requested', 'running']);
    expect(run.job_id).toBe('j');
  });
});

describe('approve dialog in a workspace that requires another approver', () => {
  const submit = () => document.body.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!;
  async function open(selfApproval: string) {
    const inner = requestRaw.getMockImplementation()!;
    requestRaw.mockImplementation(async (path: string, init: unknown) =>
      path === '/cronhub/settings' ? { data: { version: 1, self_approval: selfApproval } } : inner(path, init));
    jobs = [{ ...base, latest_state: 'submitted' }];
    await render(['cronhub:approve']);
    await click(rowButton('actions.approve'));
    await settle();
  }
  const required = () => document.body.querySelector('[data-testid="independent-approver-required"]');

  it('tells the author and offers no submit', async () => {
    await open('forbidden');
    expect(required()?.textContent).toContain('job.independentRequired');
    expect(submit().disabled).toBe(true);
    expect(document.body.querySelector('[data-testid="self-approval-notice"]')).toBeNull();
  });

  it('lets someone else approve', async () => {
    revisionAuthor = 'someone-else';
    await open('forbidden');
    expect(required()).toBeNull();
    expect(submit().disabled).toBe(false);
  });

  it('under forbidden_privileged, an author may still approve a revision that runs nothing as root', async () => {
    rootTargets = { root_target_ids: [], root_unreported_target_ids: [] };
    await open('forbidden_privileged');
    expect(required()).toBeNull();
    expect(submit().disabled).toBe(false);
  });

  it.each(['root_target_ids', 'root_unreported_target_ids'])('under forbidden_privileged, %s needs another approver', async (field) => {
    rootTargets = { root_target_ids: [], root_unreported_target_ids: [], [field]: ['x'] };
    await open('forbidden_privileged');
    expect(required()).not.toBeNull();
    expect(submit().disabled).toBe(true);
  });
});
