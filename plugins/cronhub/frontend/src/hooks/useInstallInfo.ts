import { useQuery } from '@tanstack/react-query';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';

/**
 * What the register dialog may put in the install command (GET /cronhub/install/info). It holds no secret, but it is
 * read with cronhub:manage on the workspace, so it is fetched only while a token is being shown.
 */
export function useInstallInfo(scopeId: string, enabled = true) {
  const api = useCronHubApi();
  return useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'install-info', scopeId],
    enabled: enabled && !!scopeId,
    staleTime: 0,
    retry: false,
    queryFn: () => api.GET('/cronhub/install/info', { query: { scope_id: scopeId } }),
  });
}
