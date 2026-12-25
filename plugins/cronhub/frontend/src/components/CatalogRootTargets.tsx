import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Alert } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { MAX_PAGE_SIZE, collectAll } from '../lib/pages';
import { useScopeId } from '../lib/scope';
import { RootBadge } from './badges';

/**
 * The targets whose last heartbeat said they run a catalog entry as root (ADR 4.3), with the root badge, and the
 * targets whose runner is too old to say. Both are what the machines report about themselves, not a server check.
 * A disabled or revoked runner is still listed (its catalog may come back with it) and says so next to its name.
 */
export function CatalogRootTargets({ root, unreported }: { root: readonly string[]; unreported: readonly string[] }) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const runners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', 'all', scopeId],
    enabled: !!scopeId && root.length + unreported.length > 0,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/runners', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  if (root.length + unreported.length === 0) return null;
  const name = (id: string) => {
    const r = runners.data?.find((x) => x.id === id);
    if (!r) return id;
    if (r.revoked_at) return t('job.catalogRoot.revoked', { name: r.name });
    if (r.disabled_at) return t('job.catalogRoot.disabled', { name: r.name });
    return r.name;
  };
  const names = (ids: readonly string[]) => ids.map(name).join(', ');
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
