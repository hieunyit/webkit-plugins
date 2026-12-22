import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useUrlState } from '@hieunyit/webkit-app';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, Input, ListPage, Select } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Runner } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { useActionRunner } from '../hooks/useActionRunner';
import { useCronHubLabels } from '../lib/labels';
import { RowActions, type RowAction } from '../components/RowActions';
import type { CellContext, Columns } from '../lib/columns';

// TODO(backend pagination): the runners endpoint has no cursor yet; filtering and paging are client-side.
const URL_SPEC = {
  q: { default: '' },
  env: { default: '', oneOf: ['', 'dev', 'staging', 'prod'] },
  enabled: { default: '', oneOf: ['', 'yes', 'no'] },
} as const;

export default function RunnersTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const { api: coreApi, scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const runner = useActionRunner();
  const [name, setName] = useState('');
  const [env, setEnv] = useState('dev');
  const [sa, setSa] = useState('');
  const runners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runners', { query: { scope_id: scopeId } }),
  });
  const serviceAccounts = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'service-accounts', scopeId],
    enabled: !!scopeId && can.manage,
    queryFn: () => coreApi.GET('/service-accounts', { query: { page_size: 200 } }),
  });
  const rowActions = (row: Runner): RowAction[] =>
    can.manage
      ? (['disable', 'revoke', 'reenroll'] as const).map((id) => ({ id, label: L.action(id), danger: id === 'revoke', ariaLabel: t('common.actionOn', { action: L.action(id), name: row.name }) }))
      : [];
  const act = (row: Runner, action: string) => {
    const base = { id: row.id, version: row.version, reason: runner.reason };
    if (action === 'disable') runner.run({ kind: 'disableRunner', ...base });
    else if (action === 'revoke') runner.run({ kind: 'revokeRunner', ...base });
    else runner.run({ kind: 'reenrollRunner', ...base });
  };
  const handlers = useRef({ rowActions, act });
  handlers.current = { rowActions, act };
  const [url, setUrl] = useUrlState(URL_SPEC);
  const items = useMemo(
    () => (runners.data?.items ?? []).filter((r) => (!url.env || r.env === url.env) && (!url.enabled || r.enabled === (url.enabled === 'yes'))),
    [runners.data, url.env, url.enabled],
  );
  const columns = useMemo<Columns<Runner>>(() => [
    { id: 'name', accessorKey: 'name', header: L.column('name') },
    { id: 'env', accessorKey: 'env', header: L.column('env'), cell: ({ getValue }: CellContext<Runner>) => L.env(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'enabled', accessorKey: 'enabled', header: L.column('enabled'), cell: ({ getValue }: CellContext<Runner>) => <Badge dot variant={getValue() ? 'success' : 'default'}>{L.yesNo(Boolean(getValue()))}</Badge> },
    { id: 'last_seen_at', accessorKey: 'last_seen_at', header: L.column('last_seen_at'), cell: ({ getValue }: CellContext<Runner>) => L.dateTime(getValue() as string | null), meta: { hideOnMobile: true } },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<Runner>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.act(row.original, a)} /> },
  ], [L, t]);
  return (
    <>
    {(can.manage || runner.token || runner.output) && <Card>
      <CardHeader><CardTitle>{t('runner.registerTitle')}</CardTitle></CardHeader>
      <CardContent className="space-y-4">
        {can.manage && (
          <>
            <div className="grid gap-2 sm:grid-cols-4">
              <Input aria-label={t('runner.name')} placeholder={t('runner.name')} value={name} onChange={(e) => setName(e.target.value)} />
              <Select aria-label={t('runner.serviceAccount')} value={sa} onChange={(e) => setSa(e.target.value)}>
                <option value="">{t('runner.serviceAccount')}</option>
                {(serviceAccounts.data?.items ?? []).map((item: { id: string; name: string }) => <option key={item.id} value={item.id}>{item.name}</option>)}
              </Select>
              <Select aria-label={t('columns.env')} value={env} onChange={(e) => setEnv(e.target.value)}>
                <option value="dev">{L.env('dev')}</option>
                <option value="staging">{L.env('staging')}</option>
                <option value="prod">{L.env('prod')}</option>
              </Select>
              <Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={runner.reason} onChange={(e) => runner.setReason(e.target.value)} />
            </div>
            <Button disabled={runner.isPending || !name || !sa} onClick={() => runner.run({ kind: 'registerRunner', body: { name, env, service_account_id: sa, reason: runner.reason } })}>
              {t('runner.register')}
            </Button>
          </>
        )}
        {runner.token && (
          <Card className="border-[var(--wk-warning)]">
            <CardContent className="space-y-2 py-4">
              <strong>{t('runner.oneTimeToken')}</strong>
              <Input readOnly value={runner.token} />
              <p className="text-sm">{t('runner.tokenWarning')}</p>
            </CardContent>
          </Card>
        )}
        {runner.output && <p role="status" className="text-sm">{runner.output}</p>}
      </CardContent>
    </Card>}
    <ListPage<Runner>
      title={L.tab('runners')}
      headingLevel={2}
      clientSide
      searchValue={url.q}
      onSearchChange={(v) => setUrl({ q: v }, { replace: true })}
      filters={[
        { key: 'env', label: L.column('env'), value: url.env, onChange: (v) => setUrl({ env: v }), options: (['dev', 'staging', 'prod'] as const).map((v) => ({ value: v, label: L.env(v) })) },
        { key: 'enabled', label: L.column('enabled'), value: url.enabled, onChange: (v) => setUrl({ enabled: v }), options: [{ value: 'yes', label: L.yesNo(true) }, { value: 'no', label: L.yesNo(false) }] },
      ]}
      onClearAllFilters={() => setUrl({ q: '', env: '', enabled: '' })}
      tableProps={{
        tableId: 'cronhub.runners',
        data: items,
        columns,
        isLoading: runners.isLoading,
        error: runners.error,
        onRetry: () => void runners.refetch(),
        getRowLabel: (row: Runner) => row.name,
        emptyTitle: t('runner.emptyTitle'),
        emptyDescription: can.manage ? t('runner.emptyHint') : undefined,
      }}
    />
    </>
  );
}
