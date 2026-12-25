import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Alert, Badge, Button, useToast } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type CatalogItem } from '../api/client';
import { driftingTaskVersions, entryKey } from '../lib/catalog';
import { MAX_PAGE_SIZE, collectAll } from '../lib/pages';
import { Digest } from './Digest';

/**
 * The catalog entries a runner advertises, each with the executable digest the runner reported (catalog_digest/1,
 * ADR managed-scripts 4.3; owner decision D3). Read-only and advisory, like the root mark: the runner reports it about
 * itself, the server does not verify it. An entry the runner did not digest shows no digest. A task version that two
 * or more runners report with different digests is marked once per row from a single pass over the scope's catalog.
 * Everything is rendered as text.
 */
export function RunnerCatalogEntries({ runnerId, scopeId }: { runnerId: string; scopeId: string }) {
  const { t } = useTranslation('cronhub');
  const { toast } = useToast();
  const api = useCronHubApi();
  const catalog = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'catalog', scopeId],
    enabled: !!scopeId,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/catalog', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  const drifting = useMemo(() => driftingTaskVersions(catalog.data ?? []), [catalog.data]);
  const rows: CatalogItem[] = useMemo(() => (catalog.data ?? []).filter((x) => x.runner_id === runnerId), [catalog.data, runnerId]);
  const copy = async (digest: string) => {
    try {
      await navigator.clipboard.writeText(digest);
      toast({ title: t('catalog.digestCopied'), tone: 'success' });
    } catch {
      toast({ title: t('catalog.digestCopyFailed'), tone: 'danger' });
    }
  };
  return (
    <section aria-labelledby="runner-catalog-heading">
      <h3 id="runner-catalog-heading" className="mb-1 font-medium">{t('catalog.entries')}</h3>
      {catalog.isError ? (
        <Alert variant="danger" role="alert">{t('catalog.loadFailed')}</Alert>
      ) : rows.length === 0 ? (
        !catalog.isLoading && <p className="text-xs text-[var(--wk-muted-fg)]">{t('catalog.noEntries')}</p>
      ) : (
        <ul className="space-y-1" data-testid="runner-catalog-entries">
          {rows.map((x) => (
            <li key={`${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}`} className="flex flex-wrap items-center gap-2" data-testid="runner-catalog-entry">
              <span>{t('job.catalogOption', { task: x.task_id, taskVersion: x.task_version, policy: x.policy_id, policyVersion: x.policy_version })}</span>
              {x.sha256 && (
                <>
                  <span className="text-xs text-[var(--wk-muted-fg)]">{t('catalog.digestLabel')}</span>
                  <Digest value={x.sha256} />
                  <Button size="sm" variant="outline" aria-label={t('catalog.copyDigestOf', { task: x.task_id, taskVersion: x.task_version })} onClick={() => void copy(x.sha256!)}>{t('catalog.copyDigest')}</Button>
                </>
              )}
              {drifting.has(entryKey(x)) && <Badge variant="warning" data-testid="catalog-drift" title={t('catalog.driftHint')}>{t('catalog.drift')}</Badge>}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
