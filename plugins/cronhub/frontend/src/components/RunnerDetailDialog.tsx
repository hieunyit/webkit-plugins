import { useTranslation } from 'react-i18next';
import { Badge, Button, Dialog } from '@hieunyit/webkit-ui';
import type { Runner } from '../api/client';
import { catalogModel } from '../lib/capabilities';
import { useCronHubLabels } from '../lib/labels';
import { CopyId } from './CopyId';
import { RunnerCatalogEntries } from './RunnerCatalogEntries';

const NIL_UUID = '00000000-0000-0000-0000-000000000000';

/** What a runner reports about itself: its catalog execution model (ADR runner-privilege 3.1) and its capabilities. */
export function RunnerDetailDialog({ runner, onClose }: { runner: Runner | null; onClose: () => void }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const caps = [...new Set(runner?.capabilities ?? [])];
  const model = runner ? catalogModel(runner) : 'in_process';
  // The API returns the person's name; the id is only a copy button. The nil id is the system itself.
  const registeredBy = runner?.enrolled_by_name
    ? <span className="break-all">{runner.enrolled_by_name}</span>
    : runner?.enrolled_by === NIL_UUID
      ? t('common.system')
      : runner?.enrolled_by
        ? <span className="inline-flex items-center gap-1">{t('common.unknownUser')}<CopyId value={runner.enrolled_by} /></span>
        : t('runner.registeredByUnknown');
  return (
    <Dialog open={!!runner} onClose={onClose} title={runner ? t('runner.detailTitle', { name: runner.name }) : ''} footer={<Button variant="secondary" onClick={onClose}>{t('common.close')}</Button>}>
      <div className="space-y-3 text-sm">
        <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1">
          <dt className="font-medium">{t('runner.catalogExecution')}</dt>
          <dd data-testid="runner-catalog-model">{L.catalogModel(model)}</dd>
          <dt className="font-medium">{t('common.identifier')}</dt>
          <dd data-testid="runner-id">{runner && <CopyId value={runner.id} />}</dd>
          <dt className="font-medium">{t('runner.registeredBy')}</dt>
          <dd data-testid="runner-registered-by">{registeredBy}</dd>
        </dl>
        {model === 'launcher_unavailable' && <p className="text-xs text-[var(--wk-muted-fg)]">{t('runner.launcherUnavailableHint')}</p>}
        <section aria-labelledby="runner-capabilities-heading">
          <h3 id="runner-capabilities-heading" className="mb-1 font-medium">{t('runner.capabilities')}</h3>
          {caps.length === 0 ? (
            <p className="text-xs text-[var(--wk-muted-fg)]">{t('runner.noCapabilities')}</p>
          ) : (
            <ul className="flex flex-wrap gap-2" data-testid="runner-capabilities">
              {caps.map((c) => <li key={c}><Badge title={c}>{L.capability(c)}</Badge></li>)}
            </ul>
          )}
        </section>
        {runner && <RunnerCatalogEntries runnerId={runner.id} scopeId={runner.scope_id} />}
      </div>
    </Dialog>
  );
}
