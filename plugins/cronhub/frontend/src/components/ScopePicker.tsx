import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Select } from '@hieunyit/webkit-ui';
import { isApiError, useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { scopeIdOf, scopeRef } from '../lib/scope';

/**
 * Workspace picker. It lists the workspaces the caller can read through `GET /cronhub/scopes` (core's group listing
 * needs its own permission, which a workspace-bound role lacks) and stores the selection as the core scope reference.
 */
export function ScopePicker() {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const { scope, setScope } = useAuth();
  const selected = scopeIdOf(scope);
  const scopes = useQuery({ queryKey: [CRONHUB_QUERY_ROOT, 'scopes'], queryFn: () => api.GET('/cronhub/scopes', { query: { page_size: 100 } }) });
  const items = scopes.data?.items ?? [];
  const known = items.some((g) => g.id === selected);
  const none = scopes.isSuccess ? items.length === 0 : isApiError(scopes.error) && scopes.error.status === 403;
  return (
    <div className="grid max-w-sm gap-1">
      <label className="grid gap-1 text-sm font-medium">
        {t('common.scope')}
        <Select value={selected} onChange={(e) => setScope(e.target.value ? scopeRef(e.target.value) : null)} aria-describedby="cronhub-scope-hint">
          <option value="">{t('common.selectScope')}</option>
          {selected && !known && <option value={selected}>{t('common.currentWorkspace')}</option>}
          {items.map((g) => (
            <option key={g.id} value={g.id}>{g.name}</option>
          ))}
        </Select>
      </label>
      <p id="cronhub-scope-hint" role={none ? 'status' : undefined} className="text-xs text-[var(--wk-muted-fg)]">
        {none ? t('common.noScopes') : scopes.data?.has_more ? t('common.scopesTruncated') : ''}
      </p>
    </div>
  );
}
