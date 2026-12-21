import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Badge, Card, CardContent, CardDescription, CardHeader, CardTitle, DataRegion, PageContainer, PageHeader } from '@hieunyit/webkit-ui';
import { useCronHubApi } from './api';

export default function CronHubStatusPage() {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const status = useQuery({
    queryKey: ['cronhub', 'status'],
    staleTime: 30_000,
    queryFn: () => api.GET('/cronhub/status'),
  });

  return (
    <PageContainer className="space-y-6 px-6 py-6">
      <PageHeader title={t('page.title')} description={t('page.description')} />
      <Card>
        <CardHeader>
          <CardTitle>{t('page.serviceTitle')}</CardTitle>
          <CardDescription>{t('page.serviceDescription')}</CardDescription>
        </CardHeader>
        <CardContent>
          <DataRegion
            isLoading={status.isLoading}
            error={status.error}
            isEmpty={false}
            onRetry={() => void status.refetch()}
          >
            {status.data?.status === 'ok' ? (
              <div className="flex flex-wrap items-center gap-3">
                <Badge variant="success">{t('page.healthy')}</Badge>
                <span className="text-[var(--wk-muted-fg)]">{t('page.readOnly')}</span>
              </div>
            ) : (
              <div className="flex flex-wrap items-center gap-3">
                <Badge variant="warning">{t('page.unavailable')}</Badge>
                <span className="text-[var(--wk-muted-fg)]">{t('page.retryHint')}</span>
              </div>
            )}
          </DataRegion>
        </CardContent>
      </Card>
    </PageContainer>
  );
}
