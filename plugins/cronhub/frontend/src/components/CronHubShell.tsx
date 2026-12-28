import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Card, CardContent, DataRegion, HubPage, PageContainer } from '@hieunyit/webkit-ui';
import { useAuth, usePermissions } from '@hieunyit/webkit-core';
import { useCronHubPermissions } from '../api/usePermissions';
import { useCronHubLabels } from '../lib/labels';
import { TAB_IDS, TAB_PATHS, useCronHubNavigate, type TabId } from '../lib/nav';
import { scopeIdOf, scopeRef } from '../lib/scope';
import { ScopePicker } from './ScopePicker';

/**
 * Hub chrome shared by the five tabs: title, tab bar bound to the route, scope picker and the access gate.
 *
 * Routes and the menu entry are open to every signed-in user because a role bound only to a workspace gives no
 * system-wide `cronhub:read` to test before a workspace is chosen. The gate lives here instead: with a workspace
 * selected the page waits for that workspace's permissions, then shows the tab, a 403 state (no `cronhub:read` there)
 * or a retryable error (permissions could not be loaded). The API enforces access either way.
 */
export function CronHubShell({ tab, children }: { tab: TabId; children: ReactNode }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const { scope } = useAuth();
  const { refreshPermissions, isError: permissionsFailed } = usePermissions();
  const scopeId = scopeIdOf(scope);
  const access = useCronHubPermissions(scopeId);
  const go = useCronHubNavigate();
  return (
    <PageContainer className="space-y-4 px-6 py-6">
      <HubPage
        title={t('page.title')}
        description={t('page.description')}
        tabs={TAB_IDS.map((id) => ({ id, label: L.tab(id), content: null }))}
        activeTab={tab}
        onTabChange={(id) => go(TAB_PATHS[id as TabId])}
      />
      <ScopePicker />
      {scopeId ? (
        <DataRegion
          isLoading={access.isLoading && !access.can.read}
          error={permissionsFailed && !access.can.read ? new Error(t('common.accessUnavailable')) : undefined}
          isForbidden={!access.isLoading && !permissionsFailed && !access.can.read}
          requiredPermission="cronhub:read"
          scope={scopeRef(scopeId)}
          isEmpty={false}
          onRetry={() => void refreshPermissions(scope)}
        >
          {children}
        </DataRegion>
      ) : (
        <Card>
          <CardContent className="py-8 text-sm text-[var(--wk-muted-fg)]">{t('common.selectScope')}</CardContent>
        </Card>
      )}
    </PageContainer>
  );
}
