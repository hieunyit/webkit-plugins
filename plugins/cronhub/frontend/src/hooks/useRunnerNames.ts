import { useCallback } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Runner } from '../api/client';
import { MAX_PAGE_SIZE, collectAll } from '../lib/pages';
import { useScopeId } from '../lib/scope';

export interface RunnerNames {
  /** Name of a runner by id. While the list loads it says so; a runner the list lacks reads "Unknown runner": a raw id is never shown as a name. */
  name: (id: string) => string;
  /** Waits for the list (the cached read when there is one) and returns a resolver that no longer says "loading": for text that is built once, such as a confirmation dialog. */
  load: () => Promise<(id: string) => string>;
}

/** Runner names from the workspace's runner list (the same cached read the job form and the root-target notice use). */
export function useRunnerNames(enabled = true): RunnerNames {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const client = useQueryClient();
  const scopeId = useScopeId();
  const queryKey = [CRONHUB_QUERY_ROOT, 'runners', 'all', scopeId];
  const queryFn = () => collectAll((page_token) => api.GET('/cronhub/runners', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } }));
  const runners = useQuery({ queryKey, enabled: !!scopeId && enabled, queryFn });
  // No list because the read failed: the short id (what CopyableValue shows) still says which runner it is. A runner a loaded list lacks is unknown.
  const resolver = useCallback((list: Runner[] | undefined, loading: boolean) => (id: string) => {
    if (list) return list.find((r) => r.id === id)?.name ?? t('common.unknownRunner');
    return loading ? t('common.loading') : `${id.slice(0, 8)}…`;
  }, [t]);
  const load = async () => {
    const list = await client.ensureQueryData({ queryKey, queryFn }).catch(() => undefined);
    return resolver(list, false);
  };
  return { name: resolver(runners.data, runners.isLoading), load };
}
