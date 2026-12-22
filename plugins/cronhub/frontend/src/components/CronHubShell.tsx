import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Card, CardContent, HubPage, PageContainer } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { useCronHubLabels } from '../lib/labels';
import { TAB_IDS, TAB_PATHS, useCronHubNavigate, type TabId } from '../lib/nav';
import { ScopePicker } from './ScopePicker';

/** Hub chrome shared by the five tabs: title, tab bar bound to the route, scope picker and the no-scope prompt. */
export function CronHubShell({ tab, children }: { tab: TabId; children: ReactNode }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const { scope } = useAuth();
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
      {scope ? (
        children
      ) : (
        <Card>
          <CardContent className="py-8 text-sm text-[var(--wk-muted-fg)]">{t('common.selectScope')}</CardContent>
        </Card>
      )}
    </PageContainer>
  );
}
