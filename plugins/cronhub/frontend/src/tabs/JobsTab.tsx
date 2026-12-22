import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { Button, Card, CardContent, CardHeader, CardTitle, Input, ListPage, Select } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { useActionRunner } from '../hooks/useActionRunner';
import { taskPolicyKey, uniqueTaskPolicies } from '../lib/catalog';
import { defaultTimeZone } from '../lib/format';
import { useCronHubLabels } from '../lib/labels';
import { MAX_PAGE_SIZE, collectAll } from '../lib/pages';
import { jobPath, useCronHubNavigate } from '../lib/nav';
import { RevisionStateBadge } from '../components/badges';
import { RowActions, type RowAction } from '../components/RowActions';
import type { CellContext, Columns } from '../lib/columns';

// Page cursor and size live in the URL so a list position can be shared and survives back/forward.
// The API filters nothing server-side yet (only page_size/page_token/include_total), so the list has no search or
// filters: client-side filtering of one page would silently hide matching rows on other pages.
const URL_SPEC = { page_token: PAGE_TOKEN_FIELD, page_size: PAGE_SIZE_FIELD } as const;

export default function JobsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const runner = useActionRunner();
  const [slug, setSlug] = useState('');
  const [env, setEnv] = useState('dev');
  const [choice, setChoice] = useState('');
  const [mode, setMode] = useState('manual');
  const [targets, setTargets] = useState<string[]>([]);
  const [schedule, setSchedule] = useState('');
  const [timezone, setTimezone] = useState(() => defaultTimeZone());
  const [editing, setEditing] = useState<Job | null>(null);

  const [url, setUrl] = useUrlState(URL_SPEC);
  const jobs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'jobs', scopeId, url.page_size, url.page_token],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs', { query: { scope_id: scopeId, page_size: Number(url.page_size), page_token: url.page_token || undefined, include_total: true } }),
  });
  const paging = useUrlPagination(url.page_token, setUrl, jobs.data?.next_page_token);
  // Pickers need the whole set, not the visible page.
  const runners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', 'all', scopeId],
    enabled: !!scopeId,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/runners', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  const catalog = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'catalog', scopeId],
    enabled: !!scopeId,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/catalog', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  const choices = uniqueTaskPolicies(catalog.data ?? []);
  const picked = choices.find((x) => taskPolicyKey(x) === choice);
  const runnerItems = runners.data ?? [];

  const edit = (row: Job) => {
    setEditing(row);
    setSlug(row.slug);
    setChoice(taskPolicyKey({ task_id: row.catalog_id, task_version: row.catalog_version, policy_id: row.policy_id, policy_version: row.policy_version }));
    setMode(row.mode);
    setTargets(row.target_ids);
    setSchedule(row.schedule ?? '');
    setTimezone(row.timezone || defaultTimeZone());
  };
  const submit = () => {
    if (!picked) return;
    const central = mode === 'central';
    const body = {
      catalog_id: picked.task_id, catalog_version: picked.task_version, policy_id: picked.policy_id, policy_version: picked.policy_version,
      mode, target_ids: targets,
      // The time zone applies to central schedules only; other modes never send one.
      schedule: central ? schedule || undefined : undefined,
      timezone: central ? timezone : undefined,
      reason: runner.reason,
    };
    if (editing) runner.run({ kind: 'reviseJob', id: editing.id, version: editing.version, body });
    else runner.run({ kind: 'createJob', body: { ...body, slug, env } });
  };
  const rowActions = (row: Job): RowAction[] => {
    const ids = [
      ...(can.write ? ['revise'] : []),
      ...(can.approve && row.latest_state === 'submitted' ? ['approve'] : []),
      ...(can.publish && row.latest_state === 'approved' ? ['publish'] : []),
      ...(can.run && row.latest_state === 'published' && row.mode === 'manual' ? ['run'] : []),
      ...(can.manage && row.mode === 'central' ? ['pause'] : []),
    ];
    return ids.map((id) => ({ id, label: L.action(id), ariaLabel: t('common.actionOn', { action: L.action(id), name: row.slug }) }));
  };
  const onAction = (row: Job, action: string) => {
    const base = { id: row.id, version: row.version, reason: runner.reason };
    if (action === 'revise') edit(row);
    else if (action === 'approve') runner.run({ kind: 'approveRevision', ...base, revisionId: row.latest_revision_id });
    else if (action === 'publish') runner.run({ kind: 'publishRevision', ...base, revisionId: row.latest_revision_id });
    else if (action === 'run') runner.run({ kind: 'runJob', ...base });
    else runner.run({ kind: 'pauseJob', ...base });
  };

  // Column cells read the latest handlers through a ref so the column definitions stay referentially stable.
  const handlers = useRef({ rowActions, onAction });
  handlers.current = { rowActions, onAction };
  const columns = useMemo<Columns<Job>>(() => [
    { id: 'slug', accessorKey: 'slug', header: L.column('slug') },
    { id: 'env', accessorKey: 'env', header: L.column('env'), cell: ({ getValue }: CellContext<Job>) => L.env(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'latest_state', accessorKey: 'latest_state', header: L.column('latest_state'), cell: ({ getValue }: CellContext<Job>) => <RevisionStateBadge state={String(getValue())} /> },
    { id: 'mode', accessorKey: 'mode', header: L.column('mode'), cell: ({ getValue }: CellContext<Job>) => L.mode(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'schedule', accessorFn: (j: Job) => j.schedule ?? '', header: L.column('schedule'), cell: ({ row }: CellContext<Job>) => (row.original.schedule ? (row.original.timezone ? `${row.original.schedule} (${row.original.timezone})` : row.original.schedule) : t('common.notSet')), meta: { hideOnMobile: true } },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<Job>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.onAction(row.original, a)} /> },
  ], [L, t]);

  return (
    <>
    <Card>
      <CardHeader><CardTitle>{t('job.editor')}</CardTitle></CardHeader>
      <CardContent className="space-y-4">
        {(can.write || can.publish) && (
          <>
            {can.write && (
              <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                <Input aria-label={t('job.slug')} placeholder={t('job.slug')} value={slug} onChange={(e) => setSlug(e.target.value)} />
                <Select aria-label={t('job.taskPolicy')} value={choice} onChange={(e) => setChoice(e.target.value)}>
                  <option value="">{t('job.taskPolicy')}</option>
                  {choices.map((x) => (
                    <option key={taskPolicyKey(x)} value={taskPolicyKey(x)}>
                      {t('job.catalogOption', { task: x.task_id, taskVersion: x.task_version, policy: x.policy_id, policyVersion: x.policy_version })}
                    </option>
                  ))}
                </Select>
                <Select aria-label={t('columns.mode')} value={mode} onChange={(e) => setMode(e.target.value)}>
                  <option value="manual">{L.mode('manual')}</option>
                  <option value="central">{L.mode('central')}</option>
                </Select>
                <Select aria-label={t('job.targets')} multiple size={Math.min(5, Math.max(2, runnerItems.length))} value={targets} onChange={(e) => setTargets(Array.from(e.target.selectedOptions, (o) => o.value))}>
                  {runnerItems.filter((x) => x.enabled && !x.revoked_at).map((x) => (
                    <option key={x.id} value={x.id}>{t('job.runnerOption', { name: x.name, env: L.env(x.env) })}</option>
                  ))}
                </Select>
                <Input aria-label={t('job.schedule')} placeholder={t('job.schedule')} value={schedule} onChange={(e) => setSchedule(e.target.value)} />
                {mode === 'central' && <Input aria-label={t('job.timezone')} placeholder={t('job.timezone')} value={timezone} onChange={(e) => setTimezone(e.target.value)} />}
              </div>
            )}
            <Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={runner.reason} onChange={(e) => runner.setReason(e.target.value)} />
            {can.write && (
              <div className="flex gap-2">
                <Button disabled={runner.isPending || (!editing && !slug) || !picked || targets.length === 0 || (mode === 'central' && (!schedule || !timezone))} onClick={submit}>
                  {t(editing ? 'job.createRevision' : 'job.createDraft')}
                </Button>
                {editing && <Button variant="outline" onClick={() => setEditing(null)}>{t('common.cancelEdit')}</Button>}
              </div>
            )}
          </>
        )}
        <p className="text-sm text-[var(--wk-muted-fg)]">{t('job.approvalHint')}</p>
        {runner.output && <p role="status" className="text-sm">{runner.output}</p>}
      </CardContent>
    </Card>
    <ListPage<Job>
      title={L.tab('jobs')}
      headingLevel={2}
      tableProps={{
        tableId: 'cronhub.jobs',
        data: jobs.data?.items ?? [],
        columns,
        isLoading: jobs.isLoading,
        error: jobs.error,
        onRetry: () => void jobs.refetch(),
        onRowClick: (row: Job) => go(jobPath(row.id)),
        getRowLabel: (row: Job) => row.slug,
        totalSize: jobs.data?.total_size,
        ...pagerProps(paging),
        ...pageSizeProps(url.page_size, setUrl),
        emptyTitle: t('job.emptyTitle'),
        emptyDescription: can.write ? t('job.emptyHint') : undefined,
      }}
    />
    </>
  );
}
