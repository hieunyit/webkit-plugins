import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Card, CardContent, CardHeader, CardTitle, DataRegion, Input, Select } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job, type JobRevision } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { useActionRunner } from '../hooks/useActionRunner';
import { diffRevisions } from '../lib/diff';
import { useCronHubLabels } from '../lib/labels';
import { RowsTable } from './RowsTable';

export function RevisionHistory({ job }: { job: Job }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const runner = useActionRunner();
  const [compareId, setCompareId] = useState('');
  const revisions = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revisions', scopeId, job.id],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions', { path: { id: job.id }, query: { scope_id: scopeId } }),
  });
  const items: JobRevision[] = revisions.data?.items ?? [];
  const left = items.find((r) => r.id === compareId);
  const right = items.find((r) => r.active);
  const changes = left && right ? diffRevisions(left, right) : null;
  return (
    <Card>
      <CardHeader><CardTitle>{t('job.revisionHistory', { slug: job.slug })}</CardTitle></CardHeader>
      <CardContent className="space-y-3">
        {can.publish && <Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={runner.reason} onChange={(e) => runner.setReason(e.target.value)} />}
        <DataRegion isLoading={revisions.isLoading} error={revisions.error} isEmpty={!items.length} onRetry={() => void revisions.refetch()} emptyTitle={t('job.noRevisions')}>
          <RowsTable
            items={items}
            columns={['revision_number', 'state', 'active', 'created_at']}
            rowKey={(r) => r.id}
            actions={() => (can.publish ? ['rollback'] : [])}
            onAction={(row) => runner.run({ kind: 'rollbackRevision', id: job.id, version: job.version, revisionId: row.id, reason: runner.reason })}
          />
          <Select aria-label={t('job.compareRevision')} value={compareId} onChange={(e) => setCompareId(e.target.value)}>
            <option value="">{t('job.compareRevision')}</option>
            {items.map((r) => <option key={r.id} value={r.id}>{t('job.revisionOption', { number: r.revision_number, state: L.revisionState(r.state) })}</option>)}
          </Select>
          {changes && (
            <ul className="space-y-1 text-sm">
              {changes.length ? changes.map((c) => <li key={c.field}>{t('job.diffChange', { field: L.jobField(c.field), from: c.from, to: c.to })}</li>) : <li>{t('job.noRevisionDiff')}</li>}
            </ul>
          )}
        </DataRegion>
        {runner.output && <p role="status" className="text-sm">{runner.output}</p>}
      </CardContent>
    </Card>
  );
}
