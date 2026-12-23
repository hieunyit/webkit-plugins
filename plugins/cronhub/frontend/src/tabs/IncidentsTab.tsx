import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { ListPage, type ListFilter } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Incident } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { FilterProblems } from '../components/FilterProblems';
import { IncidentDetailDialog } from '../components/IncidentDetailDialog';
import { IncidentStatusBadge, SeverityBadge } from '../components/badges';
import { RowActions, type RowAction } from '../components/RowActions';
import type { CellContext, Columns } from '../lib/columns';
import { INCIDENT_KINDS, INCIDENT_SEVERITIES, INCIDENT_STATUSES, filterProblems, searchParam } from '../lib/filters';
import { useCronHubLabels } from '../lib/labels';
import { canAcknowledgeIncident, canResolveIncident } from '../lib/rules';
import { useScopeId } from '../lib/scope';

// Filters, search, page cursor and size live in the URL (the Home page links here with status/kind). The default view
// is the open incidents: that is what someone arriving from a notification or the Home counters wants to see.
const URL_SPEC = {
  q: { default: '' },
  status: { default: 'open', oneOf: ['', ...INCIDENT_STATUSES] },
  severity: { default: '', oneOf: ['', ...INCIDENT_SEVERITIES] },
  kind: { default: '', oneOf: ['', ...INCIDENT_KINDS] },
  page_token: PAGE_TOKEN_FIELD,
  page_size: PAGE_SIZE_FIELD,
} as const;

/**
 * Incidents of the workspace (plan line 82, cronhub-ui.md CH12): operational conditions the plugin derives from failed,
 * unknown and missed runs, silent runners and Local schedules past their offline limit. A person can acknowledge an
 * open incident or resolve an unresolved one; everything else follows the condition itself.
 */
export default function IncidentsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const { can } = useCronHubPermissions(scopeId);
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  const [opened, setOpened] = useState<Incident | null>(null);
  const filterKey = [url.q, url.status, url.severity, url.kind].join('|');
  const incidents = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'incidents', scopeId, filterKey, url.page_size, url.page_token],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/incidents', {
      query: {
        scope_id: scopeId,
        page_size: Number(url.page_size),
        page_token: url.page_token || undefined,
        include_total: true,
        q: searchParam(url.q),
        status: url.status ? (url.status as (typeof INCIDENT_STATUSES)[number]) : undefined,
        severity: url.severity ? (url.severity as (typeof INCIDENT_SEVERITIES)[number]) : undefined,
        kind: url.kind ? (url.kind as (typeof INCIDENT_KINDS)[number]) : undefined,
      },
    }),
  });
  const problems = filterProblems(incidents.error);
  const filters: ListFilter[] = [
    { key: 'status', label: L.filter('status'), value: url.status, options: INCIDENT_STATUSES.map((v) => ({ value: v, label: L.incidentStatus(v) })), onChange: (v) => setUrl({ status: v }) },
    { key: 'severity', label: L.filter('severity'), value: url.severity, options: INCIDENT_SEVERITIES.map((v) => ({ value: v, label: L.severity(v) })), onChange: (v) => setUrl({ severity: v }) },
    { key: 'kind', label: L.filter('kind'), value: url.kind, options: INCIDENT_KINDS.map((v) => ({ value: v, label: L.incidentKind(v) })), onChange: (v) => setUrl({ kind: v }) },
  ];
  const filterLabels = Object.fromEntries(['q', 'status', 'severity', 'kind'].map((k) => [k, L.filter(k)]));
  const paging = useUrlPagination(url.page_token, setUrl, incidents.data?.next_page_token);

  const ask = (row: Incident, action: 'acknowledge' | 'resolve') => {
    const kind = action === 'acknowledge' ? 'acknowledgeIncident' : 'resolveIncident';
    setSpec({
      title: t(action === 'acknowledge' ? 'incident.dialog.acknowledge' : 'incident.dialog.resolve', { name: row.subject_label }),
      target: [t('incident.targetLine', { kind: L.incidentKind(row.kind), name: row.subject_label }), t(action === 'acknowledge' ? 'incident.consequence.acknowledge' : 'incident.consequence.resolve')],
      confirmLabel: L.action(action),
      danger: false,
      confirm: true,
      build: (reason) => ({ kind, id: row.id, version: row.version, reason }),
    });
  };
  const rowActions = (row: Incident): RowAction[] => {
    const out: RowAction[] = [];
    if (!can.manage) return out;
    if (canAcknowledgeIncident(row.status)) out.push({ id: 'acknowledge', label: L.action('acknowledge'), ariaLabel: t('common.actionOn', { action: L.action('acknowledge'), name: row.subject_label }) });
    if (canResolveIncident(row.status)) out.push({ id: 'resolve', label: L.action('resolve'), ariaLabel: t('common.actionOn', { action: L.action('resolve'), name: row.subject_label }) });
    return out;
  };
  const handlers = useRef({ rowActions, ask });
  handlers.current = { rowActions, ask };
  const columns = useMemo<Columns<Incident>>(() => [
    { id: 'severity', accessorKey: 'severity', header: L.column('severity'), cell: ({ getValue }: CellContext<Incident>) => <SeverityBadge severity={String(getValue())} /> },
    { id: 'subject', accessorKey: 'subject_label', header: L.column('subject') },
    { id: 'kind', accessorKey: 'kind', header: L.column('kind'), cell: ({ getValue }: CellContext<Incident>) => L.incidentKind(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'status', accessorKey: 'status', header: L.column('status'), cell: ({ getValue }: CellContext<Incident>) => <IncidentStatusBadge status={String(getValue())} /> },
    { id: 'occurrences', accessorKey: 'occurrences', header: L.column('occurrences'), cell: ({ getValue }: CellContext<Incident>) => L.number(Number(getValue())), meta: { hideOnMobile: true } },
    { id: 'last_seen', accessorKey: 'last_seen_at', header: L.column('last_seen'), cell: ({ getValue }: CellContext<Incident>) => L.dateTime(String(getValue())) },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<Incident>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.ask(row.original, a as 'acknowledge' | 'resolve')} /> },
  ], [L, t]);

  return (
    <>
      <FilterProblems id="cronhub-incidents-filter-problems" problems={problems} labels={filterLabels} />
      <ListPage<Incident>
        title={L.tab('incidents')}
        headingLevel={2}
        searchValue={url.q}
        onSearchChange={(q) => setUrl({ q }, { replace: true })}
        searchDebounceMs={300}
        searchPlaceholder={t('filters.searchIncidents')}
        filters={filters}
        onClearAllFilters={() => setUrl({ q: '', status: '', severity: '', kind: '' })}
        tableProps={{
          tableId: 'cronhub.incidents',
          data: incidents.data?.items ?? [],
          columns,
          isLoading: incidents.isLoading,
          error: problems.length > 0 ? null : incidents.error,
          filtered: Boolean(searchParam(url.q) || url.status || url.severity || url.kind),
          onRetry: () => void incidents.refetch(),
          onRowClick: (row: Incident) => setOpened(row),
          getRowLabel: (row: Incident) => row.subject_label,
          totalSize: incidents.data?.total_size,
          ...pagerProps(paging),
          ...pageSizeProps(url.page_size, setUrl),
          emptyTitle: t('incident.emptyTitle'),
          emptyDescription: t('incident.emptyHint'),
        }}
      />
      <IncidentDetailDialog incident={opened} onClose={() => setOpened(null)} onAction={(row, action) => { setOpened(null); ask(row, action); }} canManage={can.manage} />
      <ActionDialog spec={spec} onClose={() => setSpec(null)} />
    </>
  );
}
