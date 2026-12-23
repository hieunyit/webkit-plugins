import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@hieunyit/webkit-core';
import { useLocalPagination } from '@hieunyit/webkit-app';
import { Alert, Badge, Button, Card, CardContent, CardHeader, CardTitle, DataTable, DetailPage, DetailPageFallback, PageContainer, Select } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type ScriptVersionMeta } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { Digest } from '../components/Digest';
import { RowActions } from '../components/RowActions';
import { ScriptDiffView } from '../components/ScriptDiffView';
import { ScriptEditorDialog, interpreterLabel } from '../components/ScriptEditorDialog';
import { ScriptSource } from '../components/ScriptSource';
import type { CellContext, Columns } from '../lib/columns';
import { isNotFound } from '../lib/errors';
import { useCronHubLabels } from '../lib/labels';
import { TAB_PATHS, useBackToList, useRouteParam } from '../lib/nav';
import { useScopeId } from '../lib/scope';
import { archiveSpec } from '../tabs/ScriptsTab';

const outsideScope = () => new ApiError({ status: 404, problem: { type: 'about:blank', title: 'not_found', status: 404, code: 'not_found' } });

/**
 * /cronhub/scripts/:scriptId. Metadata and the version list are for every reader. The source of a version and the diff
 * are only served to cronhub:write/approve holders: the page asks for the version either way and shows the source only
 * when the response carries it, so a metadata-only answer is a normal state and not an error.
 */
export default function ScriptDetailPage() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const scriptId = useRouteParam('scriptId');
  const back = useBackToList(TAB_PATHS.scripts);
  const { can } = useCronHubPermissions(scopeId);
  const [editor, setEditor] = useState(false);
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  const q = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'script', scopeId, scriptId],
    enabled: !!scopeId && !!scriptId,
    queryFn: () => api.GET('/cronhub/scripts/{id}', { path: { id: scriptId }, query: { scope_id: scopeId } }),
  });
  const script = q.data;
  if (!script) {
    const failure = scopeId ? q.error : outsideScope();
    return <DetailPageFallback onBack={back} backLabel={t('script.backToList')} isLoading={q.isLoading} error={failure} onRetry={isNotFound(failure) ? undefined : () => void q.refetch()} />;
  }
  const archived = Boolean(script.archived_at);
  return (
    <PageContainer className="space-y-4 px-6 py-6">
      <DetailPage
        title={script.slug}
        copyableId={script.id}
        onBack={back}
        backLabel={t('script.backToList')}
        statusBadge={archived ? <Badge variant="warning">{t('script.archivedBadge')}</Badge> : undefined}
        actions={can.write && !archived ? (
          <div className="flex gap-2">
            <Button onClick={() => setEditor(true)}>{L.action('addVersion')}</Button>
            <Button variant="outline" onClick={() => setSpec(archiveSpec(t, L, script))}>{L.action('archive')}</Button>
          </div>
        ) : undefined}
      >
        <dl className="grid gap-3 text-sm sm:grid-cols-2">
          <div><dt className="font-medium">{t('script.name')}</dt><dd>{script.name}</dd></div>
          <div><dt className="font-medium">{t('script.description')}</dt><dd>{script.description || t('common.notSet')}</dd></div>
          <div><dt className="font-medium">{L.column('interpreter')}</dt><dd>{script.latest_interpreter ? interpreterLabel(t, script.latest_interpreter) : t('common.notSet')}</dd></div>
          <div><dt className="font-medium">{L.column('latest_version')}</dt><dd>{script.latest_version_number ? `v${script.latest_version_number}` : t('common.notSet')}</dd></div>
          <div className="sm:col-span-2"><dt className="font-medium">{t('script.sha256')}</dt><dd><Digest value={script.latest_sha256} full /></dd></div>
          <div><dt className="font-medium">{L.column('created_at')}</dt><dd>{L.dateTime(script.created_at)}</dd></div>
          <div><dt className="font-medium">{t('job.version')}</dt><dd>{L.number(script.version)}</dd></div>
          {archived && <div><dt className="font-medium">{t('script.archiveReason')}</dt><dd>{script.archive_reason || t('common.notSet')}</dd></div>}
        </dl>
        {!can.write && !can.approve && <Alert variant="info">{t('script.metadataOnly')}</Alert>}
        <ScriptVersions scriptId={script.id} slug={script.slug} latest={script.latest_version_number ?? 0} />
      </DetailPage>
      <ScriptEditorDialog open={editor} scriptId={script.id} onClose={() => setEditor(false)} />
      <ActionDialog spec={spec} onClose={() => setSpec(null)} />
    </PageContainer>
  );
}

function ScriptVersions({ scriptId, slug, latest }: { scriptId: string; slug: string; latest: number }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const { can } = useCronHubPermissions(scopeId);
  const [pageToken, setPageToken] = useState('');
  const [pick, setPick] = useState<number | null>(null);
  const [compare, setCompare] = useState('');
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  const versions = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'script-versions', scopeId, scriptId, pageToken],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/scripts/{id}/versions', { path: { id: scriptId }, query: { scope_id: scopeId, page_size: 20, page_token: pageToken || undefined, include_total: true } }),
  });
  const paging = useLocalPagination(pageToken, setPageToken, versions.data?.next_page_token);
  const items = useMemo(() => versions.data?.items ?? [], [versions.data]);
  const selectedNumber = pick ?? latest;
  const selectedMeta = items.find((v) => v.version_number === selectedNumber);

  const revoke = (v: ScriptVersionMeta) => setSpec({
    title: t('script.dialog.revoke', { slug, number: v.version_number }),
    target: [t('script.targetVersionLine', { slug, number: v.version_number }), t('script.consequence.revoke')],
    confirmLabel: L.action('revokeVersion'),
    danger: true,
    confirm: true,
    build: (reason) => ({ kind: 'revokeScriptVersion', id: scriptId, versionNumber: v.version_number, reason }),
  });
  const handlers = useRef({ revoke, setPick });
  handlers.current = { revoke, setPick };
  const columns = useMemo<Columns<ScriptVersionMeta>>(() => [
    { id: 'version_number', accessorKey: 'version_number', header: L.column('version_number'), cell: ({ row }: CellContext<ScriptVersionMeta>) => `v${row.original.version_number}` },
    { id: 'digest', accessorKey: 'sha256', header: L.column('digest'), enableSorting: false, cell: ({ row }: CellContext<ScriptVersionMeta>) => <Digest value={row.original.sha256} /> },
    { id: 'interpreter', accessorKey: 'interpreter', header: L.column('interpreter'), cell: ({ row }: CellContext<ScriptVersionMeta>) => interpreterLabel(t, row.original.interpreter), meta: { hideOnMobile: true } },
    { id: 'size', accessorKey: 'size_bytes', header: L.column('size'), cell: ({ row }: CellContext<ScriptVersionMeta>) => t('script.bytes', { count: row.original.size_bytes }), meta: { hideOnMobile: true } },
    { id: 'created_at', accessorKey: 'created_at', header: L.column('created_at'), cell: ({ row }: CellContext<ScriptVersionMeta>) => L.dateTime(row.original.created_at), meta: { hideOnMobile: true } },
    { id: 'state', accessorFn: (v: ScriptVersionMeta) => (v.revoked ? 1 : 0), header: L.column('state'), cell: ({ row }: CellContext<ScriptVersionMeta>) => (row.original.revoked ? <Badge variant="danger">{t('script.revokedBadge')}</Badge> : null) },
    {
      id: 'actions', header: t('common.actions'), enableSorting: false,
      cell: ({ row }: CellContext<ScriptVersionMeta>) => {
        const v = row.original;
        const name = t('script.versionName', { slug, number: v.version_number });
        const actions = [
          { id: 'view', label: L.action('view'), ariaLabel: t('common.actionOn', { action: L.action('view'), name }) },
          ...(can.manage && !v.revoked ? [{ id: 'revokeVersion', label: L.action('revokeVersion'), danger: true, ariaLabel: t('common.actionOn', { action: L.action('revokeVersion'), name }) }] : []),
        ];
        return <RowActions actions={actions} onAction={(a) => (a === 'view' ? handlers.current.setPick(v.version_number) : handlers.current.revoke(v))} />;
      },
    },
  ], [L, t, slug, can.manage]);

  const canSeeSource = can.write || can.approve;
  return (
    <>
      <Card>
        <CardHeader><CardTitle>{t('script.versions', { slug })}</CardTitle></CardHeader>
        <CardContent className="space-y-3">
          <p className="text-sm text-[var(--wk-muted-fg)]">{t('script.versionsImmutable')}</p>
          <DataTable<ScriptVersionMeta>
            tableId="cronhub.script-versions"
            data={items}
            columns={columns}
            isLoading={versions.isLoading}
            error={versions.error}
            onRetry={() => void versions.refetch()}
            emptyTitle={t('script.noVersions')}
            totalSize={versions.data?.total_size}
            {...paging}
            getRowLabel={(v) => t('script.versionName', { slug, number: v.version_number })}
          />
        </CardContent>
      </Card>
      {selectedNumber > 0 && <VersionView scriptId={scriptId} slug={slug} number={selectedNumber} meta={selectedMeta} />}
      {canSeeSource && items.length > 1 && selectedNumber > 0 && (
        <Card>
          <CardHeader><CardTitle>{t('script.diffTitle')}</CardTitle></CardHeader>
          <CardContent className="space-y-3">
            <label className="grid max-w-sm gap-1 text-sm font-medium">
              {t('script.diffAgainst', { number: selectedNumber })}
              <Select value={compare} onChange={(e) => setCompare(e.target.value)}>
                <option value="">{t('script.diffPick')}</option>
                {items.filter((v) => v.version_number !== selectedNumber).map((v) => <option key={v.id} value={String(v.version_number)}>{t('script.versionOption', { number: v.version_number })}</option>)}
              </Select>
            </label>
            {compare && <ScriptDiffView scriptId={scriptId} from={Number(compare)} to={selectedNumber} />}
          </CardContent>
        </Card>
      )}
      <ActionDialog spec={spec} onClose={() => setSpec(null)} />
    </>
  );
}

/** One version: digest and contract always; the source only when the API returned it (write or approve). */
function VersionView({ scriptId, slug, number, meta }: { scriptId: string; slug: string; number: number; meta?: ScriptVersionMeta }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const q = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'script-version', scopeId, scriptId, number],
    enabled: !!scopeId,
    // Source is not kept after the view closes.
    gcTime: 0,
    queryFn: () => api.GET('/cronhub/scripts/{id}/versions/{version}', { path: { id: scriptId, version: number }, query: { scope_id: scopeId } }),
  });
  const v = q.data ?? meta;
  const label = t('script.versionName', { slug, number });
  return (
    <Card>
      <CardHeader><CardTitle>{t('script.versionView', { slug, number })}</CardTitle></CardHeader>
      <CardContent className="space-y-3">
        {q.isLoading && <p role="status">{t('common.loading')}</p>}
        {q.error && <Alert variant="danger"><p>{isNotFound(q.error) ? t('errors.notFound') : t('errors.generic')}</p><Button size="sm" variant="outline" className="mt-2" onClick={() => void q.refetch()}>{t('script.diffRetry')}</Button></Alert>}
        {v && (
          <>
            <dl className="grid gap-3 text-sm sm:grid-cols-2">
              <div><dt className="font-medium">{L.column('interpreter')}</dt><dd>{interpreterLabel(t, v.interpreter)}</dd></div>
              <div><dt className="font-medium">{L.column('size')}</dt><dd>{t('script.bytes', { count: v.size_bytes })}</dd></div>
              <div className="sm:col-span-2"><dt className="font-medium">{t('script.sha256')}</dt><dd><Digest value={v.sha256} full /></dd></div>
              <div className="sm:col-span-2"><dt className="font-medium">{t('script.reasonLabel')}</dt><dd>{v.reason}</dd></div>
            </dl>
            {v.revoked && <Alert variant="danger">{t('script.revokedNotice', { reason: v.revoke_reason ?? '', at: L.dateTime(v.revoked_at) })}</Alert>}
            <ParameterTable parameters={v.parameters} />
          </>
        )}
        {q.data && ('content' in q.data && typeof q.data.content === 'string'
          ? <ScriptSource content={q.data.content} label={t('script.sourceOf', { name: label })} />
          : <Alert variant="info">{t('script.noSourceForYou')}</Alert>)}
      </CardContent>
    </Card>
  );
}

function ParameterTable({ parameters }: { parameters: ScriptVersionMeta['parameters'] }) {
  const { t } = useTranslation('cronhub');
  if (!parameters.length) return <p className="text-sm">{t('script.param.none')}</p>;
  return (
    <table className="w-full text-left text-sm">
      <caption className="pb-2 text-left font-medium">{t('script.param.title')}</caption>
      <thead>
        <tr className="border-b border-[var(--wk-border)]">
          <th scope="col" className="p-2 font-medium">{t('script.param.name')}</th>
          <th scope="col" className="p-2 font-medium">{t('script.param.type')}</th>
          <th scope="col" className="p-2 font-medium">{t('script.param.required')}</th>
          <th scope="col" className="p-2 font-medium">{t('script.param.manual')}</th>
          <th scope="col" className="p-2 font-medium">{t('script.param.default')}</th>
        </tr>
      </thead>
      <tbody>
        {parameters.map((p) => (
          <tr key={p.name} className="border-b border-[var(--wk-border)]">
            <th scope="row" className="p-2 font-mono font-medium">{p.name}</th>
            <td className="p-2">{p.type === 'enum' ? `${p.type} (${(p.values ?? []).join(', ')})` : p.type}</td>
            <td className="p-2">{p.required ? t('common.yes') : t('common.no')}</td>
            <td className="p-2">{p.manual ? t('common.yes') : t('common.no')}</td>
            <td className="p-2">{p.default === undefined || p.default === null ? t('common.notSet') : String(p.default)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
