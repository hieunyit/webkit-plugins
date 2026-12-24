import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Alert } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type JobRevision } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { interpreterLabel } from '../lib/scripts';
import { diffArguments, diffParameters, isRoot } from '../lib/scriptJobs';
import { useScopeId } from '../lib/scope';
import { Digest } from './Digest';
import { RootBadge } from './badges';
import { ScriptDiffView } from './ScriptDiffView';
import { ScriptSource } from './ScriptSource';

/**
 * What an approver reads before approving a script revision (ADR 6.4): the pinned version, interpreter, digest and
 * account (root in red), the code against the version the job runs today, and the differences in the parameters
 * contract and in the argument values. The source and the diff are only requested for cronhub:write/approve holders (the
 * API refuses the others); everything else is metadata. Publish shows the summary only.
 */
export function ScriptReview({ jobId, revision, activeRevisionId, approving }: { jobId: string; revision: JobRevision; activeRevisionId?: string | null; approving?: boolean }) {
  const { t } = useTranslation('cronhub');
  const script = revision.script;
  if (!script) return <p>{t('job.script.reviewUnavailable')}</p>;
  const root = isRoot(revision.run_as);
  return (
    <section aria-label={t('job.script.reviewTitle')} className="space-y-2 border-t border-[var(--wk-border)] pt-2" data-testid="script-review">
      <p className="font-medium">{t('job.script.versionLine', { slug: script.slug, number: script.version_number })}{script.name !== script.slug ? ` · ${script.name}` : ''}</p>
      <p>{t('job.script.reviewInterpreter', { interpreter: interpreterLabel(t, script.interpreter) })} · <Digest value={revision.script_digest} full /></p>
      <p className="flex flex-wrap items-center gap-2">
        {t('job.script.reviewRunAs')}: {root ? <RootBadge /> : <strong>{revision.run_as}</strong>}
      </p>
      {root && <Alert variant="danger">{t('job.script.rootApproveWarning')}</Alert>}
      {(script.revoked || script.archived) && <Alert variant="warning">{script.revoked ? t('job.script.reviewRevoked') : t('job.script.reviewArchived')}</Alert>}
      {approving && <Comparison jobId={jobId} revision={revision} activeRevisionId={activeRevisionId} />}
    </section>
  );
}

function Comparison({ jobId, revision, activeRevisionId }: { jobId: string; revision: JobRevision; activeRevisionId?: string | null }) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const { can } = useCronHubPermissions(scopeId);
  const mayReadSource = can.write || can.approve;
  const script = revision.script;
  const active = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revision', scopeId, jobId, activeRevisionId ?? ''],
    enabled: !!scopeId && !!activeRevisionId,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: jobId, revision: activeRevisionId ?? '' }, query: { scope_id: scopeId } }),
  });
  if (!script) return null;
  if (activeRevisionId && active.isLoading) return <p role="status">{t('common.loading')}</p>;
  if (activeRevisionId && !active.data) return <p role="alert">{t('errors.generic')}</p>;
  const before = active.data;
  const beforeScript = before?.task_kind === 'script' ? before.script : null;
  const sameScript = beforeScript?.script_id === script.script_id;
  const contract = diffParameters(sameScript && beforeScript ? beforeScript.parameters : [], script.parameters, t);
  const args = diffArguments(beforeScript ? before?.arguments : null, revision.arguments);
  return (
    <div className="space-y-3">
      <h4 className="font-medium">{t('job.script.reviewCode')}</h4>
      {!before && <p>{t('job.script.reviewNoActive')}</p>}
      {before && !beforeScript && <p>{t('job.script.reviewWasCatalog')}</p>}
      {beforeScript && !sameScript && <p>{t('job.script.reviewOtherScript', { slug: beforeScript.slug })}</p>}
      {sameScript && beforeScript && beforeScript.version_number === script.version_number && <p>{t('job.script.reviewSameVersion', { number: script.version_number })}</p>}
      {sameScript && beforeScript && beforeScript.version_number !== script.version_number && (
        mayReadSource
          ? <ScriptDiffView scriptId={script.script_id} from={beforeScript.version_number} to={script.version_number} />
          : <p>{t('script.noSourceForYou')}</p>
      )}
      {!sameScript && (mayReadSource ? <NewSource scriptId={script.script_id} number={script.version_number} slug={script.slug} /> : <p>{t('script.noSourceForYou')}</p>)}
      {beforeScript && beforeScript.interpreter !== script.interpreter && (
        <p>{t('job.script.reviewInterpreterChanged', { from: interpreterLabel(t, beforeScript.interpreter), to: interpreterLabel(t, script.interpreter) })}</p>
      )}
      {before && before.run_as !== revision.run_as && <p>{t('job.script.reviewRunAsChanged', { from: before.run_as, to: revision.run_as })}</p>}
      <section aria-label={t('job.script.reviewContract')} className="space-y-1">
        <h4 className="font-medium">{t('job.script.reviewContract')}</h4>
        {contract.length === 0 ? <p>{t('job.script.reviewContractSame')}</p> : (
          <ul className="list-disc space-y-1 pl-5">
            {contract.map((c) => (
              <li key={c.name}>
                {c.kind === 'added' && t('job.script.paramAdded', { name: c.name, after: c.after })}
                {c.kind === 'removed' && t('job.script.paramRemoved', { name: c.name, before: c.before })}
                {c.kind === 'changed' && t('job.script.paramChanged', { name: c.name, before: c.before, after: c.after })}
              </li>
            ))}
          </ul>
        )}
      </section>
      <section aria-label={t('job.script.reviewArguments')} className="space-y-1">
        <h4 className="font-medium">{t('job.script.reviewArguments')}</h4>
        {args.length === 0 ? <p>{t(Object.keys(revision.arguments ?? {}).length === 0 ? 'job.script.reviewNoArguments' : 'job.script.reviewArgumentsSame')}</p> : (
          <ul className="list-disc space-y-1 pl-5">
            {args.map((c) => <li key={c.name}>{t('job.diffChange', { field: c.name, from: c.before ?? t('common.notSet'), to: c.after ?? t('common.notSet') })}</li>)}
          </ul>
        )}
      </section>
    </div>
  );
}

/** The source of a script version the job has not run before; it is the first time this approver sees it. */
function NewSource({ scriptId, number, slug }: { scriptId: string; number: number; slug: string }) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const q = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'script-version', scopeId, scriptId, number],
    enabled: !!scopeId,
    retry: false,
    // Source: never keep it around longer than the view.
    gcTime: 0,
    queryFn: () => api.GET('/cronhub/scripts/{id}/versions/{version}', { path: { id: scriptId, version: number }, query: { scope_id: scopeId } }),
  });
  if (q.isLoading) return <p role="status">{t('common.loading')}</p>;
  if (q.error || !q.data) return <p role="alert">{t('errors.generic')}</p>;
  if (q.data.content === undefined) return <p>{t('script.noSourceForYou')}</p>;
  return <ScriptSource content={q.data.content} label={t('script.sourceOf', { name: t('job.script.versionLine', { slug, number }) })} />;
}
