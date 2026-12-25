import { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Alert, Button, ConfirmDialog, FormDialog, FormErrorSummary, FormField, Input, useToast, useWebkitForm } from '@hieunyit/webkit-ui';
import { isApiError, useAuth } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Mutation } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { reasonFormSchema, type ReasonValues } from '../lib/validation';
import { argumentIssues, isRoot, manualParameters, scriptWriteProblems, toArguments, type ArgumentDraft, type ArgumentValues } from '../lib/scriptJobs';
import { ScriptArguments } from './ScriptArguments';
import { ScriptReview } from './ScriptReview';
import { RootBadge } from './badges';
import { MAX_PAGE_SIZE, collectAll } from '../lib/pages';
import { useCronHubLabels } from '../lib/labels';
import { useScopeId } from '../lib/scope';
import { formatDuration } from '../lib/format';
import { formatMemory } from '../lib/memory';
import { TAB_PATHS, useCronHubNavigate } from '../lib/nav';

/** What the user is about to do, spelled out so the dialog can name its exact target. */
export interface ActionSpec {
  /** Dialog title, e.g. "Publish revision 3". */
  title: string;
  /** Lines naming the target record(s): job, runner, revision, environment... */
  target: string[];
  /** Label of the final button. */
  confirmLabel: string;
  danger: boolean;
  /** Ask for a second confirmation after the reason (irreversible or state-changing actions). */
  confirm: boolean;
  /** Shown instead of the generic permission message when the server answers 403 (not for a missing step-up). */
  forbiddenMessage?: string;
  /** Revision shown in the dialog so approve/publish name the exact target revision. `activeRevisionId` is the job's active revision, which a script approval compares against. */
  revision?: { jobId: string; revisionId: string; activeRevisionId?: string | null };
  /** Manual run: the job's active revision, whose manual parameters become typed inputs of the dialog (script jobs only). */
  manualRun?: { jobId: string; revisionId: string };
  /** The action approves `revision`: the dialog tells its author when they are approving their own revision (ADR 5.3). */
  approving?: boolean;
  /** Publish: count the runs of this job that are still in flight (they keep running, ADR 2.4) and link to them. */
  inFlightJobId?: string;
  /** Publish: what the drain means, from the ACTIVE revision's run maximum (the one whose runs keep going). */
  drain?: { jobId: string; activeRevisionId: string | null; local: boolean };
  build: (reason: string, extra?: { arguments?: ArgumentValues }) => CronHubAction;
}

/**
 * Reason + confirmation flow for every state-changing action that is not a field form. The reason is a field of
 * this dialog (its own state, validated by zod), then ConfirmDialog asks for the final go-ahead.
 */
export function ActionDialog({ spec, onClose, onDone }: { spec: ActionSpec | null; onClose: () => void; onDone?: (result: Mutation | null | undefined, action: CronHubAction) => void }) {
  const { t } = useTranslation('cronhub');
  const { toast } = useToast();
  const [stage, setStage] = useState<'reason' | 'confirm'>('reason');
  const [reason, setReason] = useState('');
  const [errors, setErrors] = useState<string[]>([]);
  const [args, setArgs] = useState<ArgumentDraft>({});
  const [showIssues, setShowIssues] = useState(false);
  const schema = useMemo(() => reasonFormSchema((k) => t(k)), [t]);
  const form = useWebkitForm<ReasonValues>(schema, { defaultValues: { reason: '' } });
  const mutation = useCronHubMutation<CronHubAction, Mutation | null | undefined>({
    mutationFn: (api, ctx, action) => performAction(api, ctx, action),
  });
  const { reset: resetMutation } = mutation;
  const api = useCronHubApi();
  const scopeId = useScopeId();
  // A script job's Manual run: the typed inputs come from the manual parameters of the published version.
  const target = spec?.manualRun;
  const active = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revision', scopeId, target?.jobId ?? '', target?.revisionId ?? ''],
    enabled: !!scopeId && !!target,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: target?.jobId ?? '', revision: target?.revisionId ?? '' }, query: { scope_id: scopeId } }),
  });
  const scriptRevision = active.data?.task_kind === 'script' ? active.data : null;
  const manual = manualParameters(scriptRevision?.script?.parameters);
  const issues = argumentIssues(manual, args, { root: isRoot(scriptRevision?.run_as), optional: (p) => scriptRevision?.arguments?.[p.name] !== undefined });

  useEffect(() => {
    if (!spec) return;
    setStage('reason');
    setReason('');
    setErrors([]);
    setArgs({});
    setShowIssues(false);
    form.reset({ reason: '' });
    resetMutation();
  }, [spec, form, resetMutation]);

  const run = async (finalReason: string) => {
    if (!spec) return;
    setErrors([]);
    try {
      const action = spec.build(finalReason, spec.manualRun && scriptRevision ? { arguments: toArguments(manual, args) } : undefined);
      const result = await mutation.mutateAsync(action);
      toast({ title: t('common.saved'), tone: 'success' });
      onDone?.(result, action);
      // Drop the response (it may carry a one-time token) from the mutation state right away.
      resetMutation();
      onClose();
    } catch {
      // The message comes from mutation.errorMessage (translated per status/code) and is shown below.
    }
  };
  const submitReason = form.handleSubmit(async (values) => {
    if (spec?.manualRun && issues.size > 0) {
      setShowIssues(true);
      return;
    }
    setReason(values.reason);
    if (spec?.confirm) setStage('confirm');
    else await run(values.reason);
  });

  const deniedByOwner = spec?.forbiddenMessage && isApiError(mutation.error) && mutation.error.status === 403 && mutation.error.code !== 'reauthentication_required';
  const failure = deniedByOwner ? (spec?.forbiddenMessage ?? null) : mutation.errorMessage;
  const serverArguments = new Map([...scriptWriteProblems(mutation.error).arguments.keys()].map((k) => [k, t('job.script.issue.server')]));
  if (!spec) return null;
  return (
    <>
      <FormDialog
        open={stage === 'reason'}
        onClose={onClose}
        title={spec.title}
        isSubmitting={form.formState.isSubmitting || mutation.isPending}
        isDirty={form.formState.isDirty}
        submitLabel={spec.confirm ? t('common.continue') : spec.confirmLabel}
        onSubmit={submitReason}
        size={spec.approving || spec.manualRun ? 'lg' : undefined}
      >
        <FormErrorSummary errors={[...errors, ...(failure && stage === 'reason' ? [failure] : [])]} />
        <TargetSummary lines={spec.target} revision={spec.revision} approving={spec.approving} inFlightJobId={spec.inFlightJobId} drain={spec.drain} />
        {spec.manualRun && scriptRevision && (
          manual.length === 0
            ? <p className="text-sm text-[var(--wk-muted-fg)]">{t('job.script.noManualParameters')}</p>
            : (
              <ScriptArguments
                legend={t('job.script.manualArguments')}
                hint={t('job.script.manualArgumentsHint')}
                parameters={manual}
                values={args}
                onChange={setArgs}
                issues={showIssues ? issues : undefined}
                serverIssues={serverArguments}
                root={isRoot(scriptRevision.run_as)}
              />
            )
        )}
        <FormField label={t('common.reason')} description={t('common.reasonHint')} error={form.formState.errors.reason?.message} required>
          <Input autoComplete="off" {...form.register('reason')} />
        </FormField>
      </FormDialog>
      <ConfirmDialog
        open={stage === 'confirm'}
        onClose={() => setStage('reason')}
        onConfirm={() => run(reason)}
        title={spec.title}
        description={[...spec.target, `${t('common.reason')}: ${reason}`].join('\n')}
        confirmLabel={spec.confirmLabel}
        danger={spec.danger}
        loading={mutation.isPending}
        error={failure}
      />
    </>
  );
}

function TargetSummary({ lines, revision, approving, inFlightJobId, drain }: { lines: string[]; revision?: { jobId: string; revisionId: string; activeRevisionId?: string | null }; approving?: boolean; inFlightJobId?: string; drain?: { jobId: string; activeRevisionId: string | null; local: boolean } }) {
  const { t } = useTranslation('cronhub');
  return (
    <section aria-label={t('common.target')} className="space-y-1 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-3 text-sm">
      {lines.map((line) => <p key={line}>{line}</p>)}
      {revision && <RevisionSummary jobId={revision.jobId} revisionId={revision.revisionId} activeRevisionId={revision.activeRevisionId} approving={approving} />}
      {drain?.activeRevisionId && <DrainNotes jobId={drain.jobId} revisionId={drain.activeRevisionId} local={drain.local} />}
      {inFlightJobId && <InFlightRuns jobId={inFlightJobId} />}
    </section>
  );
}

/** Reads the exact revision an approve/publish will act on (it is immutable) and states what it contains. */
function RevisionSummary({ jobId, revisionId, activeRevisionId, approving }: { jobId: string; revisionId: string; activeRevisionId?: string | null; approving?: boolean }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const userId = useAuth().user?.id;
  const q = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revision', scopeId, jobId, revisionId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: jobId, revision: revisionId }, query: { scope_id: scopeId } }),
  });
  if (q.isLoading) return <p>{t('common.loading')}</p>;
  if (q.error || !q.data) return <p role="alert">{t('errors.generic')}</p>;
  const r = q.data;
  return (
    <>
      <p className="font-medium">{t('job.revisionOption', { number: r.revision_number, state: L.revisionState(r.state) })}</p>
      {r.task_kind === 'script'
        ? <ScriptReview jobId={jobId} revision={r} activeRevisionId={activeRevisionId} approving={approving} />
        : <>
          <p>{t('job.catalogOption', { task: r.catalog_id, taskVersion: r.catalog_version, policy: r.policy_id, policyVersion: r.policy_version })}</p>
          <CatalogRootTargets root={r.root_target_ids ?? []} unreported={r.root_unreported_target_ids ?? []} />
        </>}
      <p>{L.mode(r.mode)}{r.schedule ? ` · ${r.schedule}${r.timezone ? ` (${r.timezone})` : ''}` : ''}</p>
      <p>{t('job.targetCount', { count: r.target_ids.length })}</p>
      <p>{t('job.maxRunLine', { duration: formatDuration(r.max_run_seconds, t) })}</p>
      {r.task_kind === 'script' && <p data-testid="memory-line">{t('job.memoryLine', { size: typeof r.memory_max === 'number' ? formatMemory(r.memory_max) : t('job.memoryDefault') })}</p>}
      <p>{t('job.policyLine', { policy: r.concurrency_policy === 'parallel' ? t('job.policyParallelCount', { count: r.max_parallel }) : t(`job.policyName.${r.concurrency_policy}`) })}</p>
      {approving && userId && r.created_by === userId && (
        <Alert variant="warning" data-testid="self-approval-notice">{t('job.selfApprovalNotice')}</Alert>
      )}
    </>
  );
}

/**
 * The targets whose last heartbeat said they run this catalog entry as root (ADR 4.3), with the root badge, and the
 * targets whose runner is too old to say. Both are what the machines report about themselves, not a server check.
 */
function CatalogRootTargets({ root, unreported }: { root: readonly string[]; unreported: readonly string[] }) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const runners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', 'all', scopeId],
    enabled: !!scopeId && root.length + unreported.length > 0,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/runners', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  if (root.length + unreported.length === 0) return null;
  const names = (ids: readonly string[]) => ids.map((id) => runners.data?.find((x) => x.id === id)?.name ?? id).join(', ');
  return (
    <>
      {root.length > 0 && (
        <Alert variant="danger" data-testid="catalog-root-targets">
          <RootBadge /> {t('job.catalogRoot.targets', { count: root.length, names: names(root) })}
        </Alert>
      )}
      {unreported.length > 0 && (
        <Alert variant="warning" data-testid="catalog-root-unreported">{t('job.catalogRoot.unreported', { count: unreported.length, names: names(unreported) })}</Alert>
      )}
    </>
  );
}

/** Runs of the job that were already claimed or started: publishing does not stop them (drain, ADR 2.4). */
function InFlightRuns({ jobId }: { jobId: string }) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const go = useCronHubNavigate();
  const q = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'in-flight', scopeId, jobId],
    enabled: !!scopeId,
    // Only attempts that already started (claimed ones have not and follow the new revision).
    queryFn: async () => {
      const [running, cancelling] = await Promise.all((['running', 'cancel_requested'] as const).map((status) =>
        api.GET('/cronhub/runs', { query: { scope_id: scopeId, job_id: jobId, status, page_size: 1, include_total: true } })));
      return (running?.total_size ?? 0) + (cancelling?.total_size ?? 0);
    },
  });
  const count = q.data ?? 0;
  if (!count) return null;
  return (
    <p>
      {t('job.inFlight', { count })}{' '}
      <Button type="button" size="sm" variant="outline" onClick={() => go(TAB_PATHS.executions, { search: { job_id: jobId } })}>{t('job.inFlightOpen')}</Button>
    </p>
  );
}

/** Drain and handover times from the active revision: its runs are the ones that keep going after a publish. */
function DrainNotes({ jobId, revisionId, local }: { jobId: string; revisionId: string; local: boolean }) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const q = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revision', scopeId, jobId, revisionId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: jobId, revision: revisionId }, query: { scope_id: scopeId } }),
  });
  if (!q.data) return null;
  const seconds = q.data.max_run_seconds;
  return (
    <>
      <p>{t('job.consequence.publishDrain', { duration: formatDuration(seconds, t) })}</p>
      {local && <p>{t('job.consequence.publishLocal', { hours: Math.ceil((2 * seconds) / 3600) })}</p>}
    </>
  );
}
