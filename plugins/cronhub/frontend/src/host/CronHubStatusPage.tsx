import { useState, type FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Badge, Button, Card, CardContent, CardDescription, CardHeader, CardTitle, DataRegion, Input, PageContainer, PageHeader } from '@hieunyit/webkit-ui';
import { useCronHubApi } from './api';

export default function CronHubStatusPage() {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const [scopeInput, setScopeInput] = useState('');
  const [runnerInput, setRunnerInput] = useState('');
  const [request, setRequest] = useState<{ scopeID: string; runnerID: string } | null>(null);
  const status = useQuery({
    queryKey: ['cronhub', 'status'],
    staleTime: 30_000,
    queryFn: () => api.GET('/cronhub/status'),
  });
  const observations = useQuery({
    queryKey: ['cronhub', 'observations', request?.scopeID, request?.runnerID],
    enabled: request !== null,
    queryFn: () => {
      if (!request) throw new Error('Observation query requires a scope and runner.');
      return api.GET('/cronhub/observations', {
        query: { scope_id: request.scopeID, runner_id: request.runnerID },
      });
    },
  });

  function loadObservations(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setRequest({ scopeID: scopeInput.trim(), runnerID: runnerInput.trim() });
  }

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
                <Button variant="outline" onClick={() => void status.refetch()}>{t('page.retry')}</Button>
              </div>
            )}
          </DataRegion>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t('observations.title')}</CardTitle>
          <CardDescription>{t('observations.description')}</CardDescription>
        </CardHeader>
        <CardContent>
          <form className="grid gap-4 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end" onSubmit={loadObservations}>
            <label className="grid gap-1.5 text-[length:var(--wk-text-sm)] font-medium" htmlFor="cronhub-scope-id">
              {t('observations.scopeId')}
              <Input id="cronhub-scope-id" autoComplete="off" required value={scopeInput} onChange={event => setScopeInput(event.target.value)} />
            </label>
            <label className="grid gap-1.5 text-[length:var(--wk-text-sm)] font-medium" htmlFor="cronhub-runner-id">
              {t('observations.runnerId')}
              <Input id="cronhub-runner-id" autoComplete="off" required value={runnerInput} onChange={event => setRunnerInput(event.target.value)} />
            </label>
            <Button type="submit" disabled={!scopeInput.trim() || !runnerInput.trim() || observations.isFetching}>
              {t('observations.load')}
            </Button>
          </form>
          {request && (
            <div className="mt-5">
              <DataRegion
                isLoading={observations.isLoading}
                error={observations.error}
                isEmpty={Boolean(observations.data && observations.data.entries.length === 0)}
                emptyTitle={t('observations.empty')}
                onRetry={() => void observations.refetch()}
              >
                {observations.data && observations.data.entries.length > 0 && (
                  <div className="space-y-3">
                    <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
                      {t('observations.version', { version: observations.data.version })}
                    </p>
                    <div className="overflow-x-auto">
                      <table className="w-full border-collapse text-left text-[length:var(--wk-text-sm)]">
                        <thead>
                          <tr className="border-b border-[var(--wk-border)] text-[var(--wk-muted-fg)]">
                            <th className="p-2 font-medium">{t('observations.source')}</th>
                            <th className="p-2 font-medium">{t('observations.ref')}</th>
                            <th className="p-2 font-medium">{t('observations.calendar')}</th>
                            <th className="p-2 font-medium">{t('observations.timezone')}</th>
                          </tr>
                        </thead>
                        <tbody>
                          {observations.data.entries.map((entry, index) => (
                            <tr className="border-b border-[var(--wk-border)] last:border-0" key={`${entry.source}:${entry.ref}:${index}`}>
                              <td className="p-2">{entry.source}</td>
                              <td className="p-2 break-all">{entry.ref}</td>
                              <td className="p-2 font-mono">{entry.calendar}</td>
                              <td className="p-2">{entry.tz}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}
              </DataRegion>
            </div>
          )}
        </CardContent>
      </Card>
    </PageContainer>
  );
}
