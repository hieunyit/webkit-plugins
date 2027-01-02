import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useUrlState } from '@hieunyit/webkit-app';
import { ApiError } from '@hieunyit/webkit-core';
import { Alert, DataRegion, DataTable, DetailPage, DetailPageFallback, PageContainer } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { RootBadge, RunStatusBadge } from '../components/badges';
import { CopyId } from '../components/CopyId';
import { Digest } from '../components/Digest';
import { ExecutionTimeline } from '../components/ExecutionTimeline';
import { LogDownloadButton } from '../components/LogDownloadButton';
import { ReconcileDialog, type ReconcileTarget } from '../components/ReconcileDialog';
import { RowActions, type RowAction } from '../components/RowActions';
import type { CellContext, Columns } from '../lib/columns';
import { isNotFound } from '../lib/errors';
import { useCronHubLabels } from '../lib/labels';
import { canCancelAttempt, canReconcileAttempt } from '../lib/rules';
import { TAB_PATHS, jobPath, scriptPath, useBackToList, useCronHubNavigate, useRouteParam } from '../lib/nav';
import { interpreterLabel } from '../lib/scripts';
import { isRoot } from '../lib/scriptJobs';
import { toAttemptRows, type AttemptRow } from '../lib/rows';
import { useScopeId } from '../lib/scope';

const outsideScope = () => new ApiError({ status: 404, problem: { type: 'about:blank', title: 'not_found', status: 404, code: 'not_found' } });
// The attempt whose log is open is kept in the URL (an id, never log content).
const URL_SPEC = { attempt: { default: '' } } as const;

/**
 * /cronhub/executions/:executionId reads GET /cronhub/executions/{id}: the execution with its targets and attempts.
 * Cancel and reconcile act on one attempt and send that attempt's own `version` as If-Match. A missing or out-of-scope execution
 * is a 404 (no retry); other failures keep a retry.
 */
export default function ExecutionDetailPage() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const executionId = useRouteParam('executionId');
  const { can } = useCronHubPermissions(scopeId);
  const back = useBackToList(TAB_PATHS.executions);
  const go = useCronHubNavigate();
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  const [reconciling, setReconciling] = useState<ReconcileTarget | null>(null);
  const execution = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'execution', scopeId, executionId],
    enabled: !!scopeId && !!executionId,
    queryFn: () => api.GET('/cronhub/executions/{id}', { path: { id: executionId }, query: { scope_id: scopeId } }),
  });
  const detail = execution.data;
  // The revision this execution ran reads by its number; the id is only a copy button.
  const revision = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revision', scopeId, detail?.job_id ?? '', detail?.revision_id ?? ''],
    enabled: !!scopeId && !!detail,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: detail?.job_id ?? '', revision: detail?.revision_id ?? '' }, query: { scope_id: scopeId } }),
  });
  const attempts = useMemo(() => (detail ? toAttemptRows(detail) : []), [detail]);
  const selected = attempts.find((a) => a.id === url.attempt) ?? attempts.at(-1);
  // Log content is only requested with cronhub:logs, for the selected attempt, and never placed in the URL.
  const logs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'logs', scopeId, selected?.id ?? ''],
    enabled: !!scopeId && can.logs && !!selected,
    queryFn: () => api.GET('/cronhub/attempts/{id}/logs', { path: { id: selected?.id ?? '' }, query: { scope_id: scopeId } }),
  });

  const rowActions = (row: AttemptRow): RowAction[] => [
    ...(can.logs ? [{ id: 'logs', label: L.action('logs'), ariaLabel: t('common.actionOn', { action: L.action('logs'), name: row.runner_name }) }] : []),
    ...(can.cancel && canCancelAttempt(row.status)
      ? [{ id: 'cancel', label: L.action('cancel'), danger: true, ariaLabel: t('common.actionOn', { action: L.action('cancel'), name: row.runner_name }) }]
      : []),
    ...(can.manage && canReconcileAttempt(row.status)
      ? [{ id: 'reconcile', label: L.action('reconcile'), ariaLabel: t('common.actionOn', { action: L.action('reconcile'), name: row.runner_name }) }]
      : []),
  ];
  const onAction = (row: AttemptRow, action: string) => {
    if (action === 'logs') {
      setUrl({ attempt: row.id }, { replace: true });
      return;
    }
    if (action === 'reconcile') {
      setReconciling({ executionId, attemptId: row.id, version: row.version, slug: detail?.slug ?? '', runnerName: row.runner_name, attemptNo: row.attempt_no, status: row.status, startedAt: row.started_at });
      return;
    }
    setSpec({
      title: t('run.cancelTitle', { name: detail?.slug ?? '' }),
      target: [t('run.cancelTarget', { name: detail?.slug ?? '', runner: row.runner_name, status: L.status(row.status) }), t('run.cancelScope')],
      confirmLabel: L.action('cancel'),
      danger: true,
      confirm: true,
      // The attempt's own version, as returned by this execution, is the If-Match of the cancel.
      build: (reason) => ({ kind: 'cancelAttempt', id: row.id, version: row.version, reason }),
    });
  };
  const handlers = useRef({ rowActions, onAction });
  handlers.current = { rowActions, onAction };
  const columns = useMemo<Columns<AttemptRow>>(() => [
    { id: 'runner_name', accessorKey: 'runner_name', header: L.column('runner_name') },
    { id: 'attempt_no', accessorKey: 'attempt_no', header: L.column('attempt_no') },
    { id: 'status', accessorKey: 'status', header: L.column('status'), cell: ({ getValue }: CellContext<AttemptRow>) => <RunStatusBadge status={String(getValue())} /> },
    { id: 'reason', accessorKey: 'reason', header: L.column('reason'), cell: ({ getValue }: CellContext<AttemptRow>) => { const v = getValue() as string | null; return v ? L.reason(v) : ''; } },
    { id: 'started_at', accessorKey: 'started_at', header: t('run.startedAt'), cell: ({ getValue }: CellContext<AttemptRow>) => L.dateTime(getValue() as string | null), meta: { hideOnMobile: true } },
    { id: 'finished_at', accessorKey: 'finished_at', header: t('run.finishedAt'), cell: ({ getValue }: CellContext<AttemptRow>) => L.dateTime(getValue() as string | null), meta: { hideOnMobile: true } },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<AttemptRow>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.onAction(row.original, a)} /> },
  ], [L, t]);

  if (!detail) {
    const failure = scopeId ? execution.error : outsideScope();
    return <DetailPageFallback onBack={back} backLabel={t('run.backToList')} isLoading={execution.isLoading} error={failure} onRetry={isNotFound(failure) ? undefined : () => void execution.refetch()} />;
  }
  return (
    <PageContainer className="space-y-4 px-6 py-6">
      <DetailPage title={detail.slug} copyableId={detail.id} onBack={back} backLabel={t('run.backToList')}>
        <dl className="grid gap-2 text-sm sm:grid-cols-2">
          <div><dt className="font-medium">{L.column('env')}</dt><dd>{L.env(detail.env)}</dd></div>
          <div><dt className="font-medium">{L.column('trigger_kind')}</dt><dd>{L.trigger(detail.trigger_kind)}</dd></div>
          <div><dt className="font-medium">{L.column('created_at')}</dt><dd>{L.dateTime(detail.created_at)}</dd></div>
          {detail.scheduled_for_utc && <div><dt className="font-medium">{t('run.scheduledFor')}</dt><dd>{L.dateTime(detail.scheduled_for_utc)}</dd></div>}
          <div><dt className="font-medium">{t('run.revision')}</dt><dd className="inline-flex items-center gap-1">{revision.data ? t('run.revisionNumber', { number: revision.data.revision_number }) : null}<CopyId value={detail.revision_id} /></dd></div>
          <div><dt className="font-medium">{t('run.job')}</dt><dd><button type="button" className="underline" onClick={() => go(jobPath(detail.job_id))}>{detail.slug}</button></dd></div>
        </dl>
        {detail.task_kind === 'script' && detail.script && (
          <section aria-labelledby="cronhub-run-script" className="space-y-2" data-testid="execution-script">
            <h2 id="cronhub-run-script" className="text-base font-semibold">{t('run.script.title')}</h2>
            <dl className="grid gap-2 text-sm sm:grid-cols-2">
              <div><dt className="font-medium">{t('run.script.name')}</dt><dd><button type="button" className="underline" onClick={() => go(scriptPath(detail.script?.script_id ?? ''))}>{detail.script.name}</button> <span className="text-[var(--wk-muted-fg)]">({detail.script.slug})</span></dd></div>
              <div><dt className="font-medium">{t('run.script.version')}</dt><dd>{t('run.script.versionNumber', { number: detail.script.version_number })}</dd></div>
              <div><dt className="font-medium">{t('script.interpreter')}</dt><dd>{interpreterLabel(t, detail.script.interpreter)}</dd></div>
              <div><dt className="font-medium">{t('run.script.runAs')}</dt><dd>{isRoot(detail.script.run_as) ? <RootBadge /> : detail.script.run_as}</dd></div>
              <div className="sm:col-span-2"><dt className="font-medium">{t('script.sha256')}</dt><dd><Digest value={detail.script.sha256} full /></dd></div>
              <div className="sm:col-span-2"><dt className="font-medium">{t('run.script.effectiveDigest')}</dt><dd>{detail.effective_args_digest ? <Digest value={detail.effective_args_digest} full /> : t('common.notSet')}</dd></div>
            </dl>
            <h3 className="text-sm font-medium">{t('run.script.manualValues')}</h3>
            {Object.keys(detail.arguments ?? {}).length === 0 ? <p className="text-sm">{t('run.script.noManualValues')}</p> : (
              <table className="w-full text-left text-sm">
                <caption className="sr-only">{t('run.script.manualValues')}</caption>
                <thead><tr className="border-b border-[var(--wk-border)]"><th scope="col" className="p-2 font-medium">{t('run.script.argName')}</th><th scope="col" className="p-2 font-medium">{t('run.script.argValue')}</th></tr></thead>
                <tbody>
                  {Object.entries(detail.arguments ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([name, value]) => (
                    <tr key={name} className="border-b border-[var(--wk-border)]"><th scope="row" className="p-2 font-mono font-normal">{name}</th><td className="p-2 font-mono">{String(value)}</td></tr>
                  ))}
                </tbody>
              </table>
            )}
            <p className="text-sm text-[var(--wk-muted-fg)]">{t('run.script.metadataOnly')}</p>
          </section>
        )}
        {attempts.some((a) => canReconcileAttempt(a.status)) && (
          <Alert variant="warning" role="status">
            {t('run.unknownBanner')}{can.manage ? '' : ` ${t('run.unknownBannerNoAccess')}`}
          </Alert>
        )}
        <section aria-labelledby="cronhub-run-attempts" className="space-y-2">
          <h2 id="cronhub-run-attempts" className="text-base font-semibold">{t('run.attempts')}</h2>
          <DataTable<AttemptRow>
            tableId="cronhub.execution.attempts"
            data={attempts}
            columns={columns}
            isLoading={false}
            error={null}
            emptyTitle={t('run.noAttempts')}
            getRowLabel={(r) => t('run.attemptLabel', { runner: r.runner_name, number: r.attempt_no })}
          />
        </section>
        <ExecutionTimeline detail={detail} />
        {can.logs && (
          <section aria-labelledby="cronhub-run-log" className="space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 id="cronhub-run-log" className="text-base font-semibold">{selected ? t('run.logsOf', { runner: selected.runner_name, number: selected.attempt_no }) : t('run.logs')}</h2>
              {can.download && selected && <LogDownloadButton attemptId={selected.id} unavailable={!logs.data?.output} />}
            </div>
            <DataRegion isLoading={logs.isLoading} error={logs.error} isEmpty={!logs.data?.output} onRetry={() => void logs.refetch()} emptyTitle={t('run.logsEmpty')}>
              {logs.data?.truncated && <p className="pb-2 text-sm">{t('run.logsTruncated')}</p>}
              {typeof logs.data?.exit_code === 'number' && <p className="pb-2 text-sm">{t('run.exitCode')}: {logs.data.exit_code}</p>}
              {logs.data?.output && <pre className="max-h-96 overflow-auto whitespace-pre-wrap rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4 text-xs">{logs.data.output}</pre>}
            </DataRegion>
          </section>
        )}
      </DetailPage>
      <ActionDialog spec={spec} onClose={() => setSpec(null)} />
      <ReconcileDialog target={reconciling} onClose={() => setReconciling(null)} />
    </PageContainer>
  );
}
