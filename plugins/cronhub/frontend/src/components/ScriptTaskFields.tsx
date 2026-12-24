import { useTranslation } from 'react-i18next';
import { Alert, FormField, Select, type useWebkitForm } from '@hieunyit/webkit-ui';
import type { Script, ScriptParameter, ScriptVersionMeta } from '../api/client';
import type { ArgumentDraft, ArgumentIssue } from '../lib/scriptJobs';
import { isRoot, rootManualStrings } from '../lib/scriptJobs';
import type { JobFormValues } from '../lib/validation';
import { interpreterLabel } from '../lib/scripts';
import { Digest } from './Digest';
import { RootBadge } from './badges';
import { ScriptArguments } from './ScriptArguments';

/**
 * The script half of the revision editor (ADR section 8): which script and version to pin, which account it runs as
 * (only accounts every selected target advertises), and the typed arguments of the version's parameters contract.
 * Catalog fields are not rendered for a script.
 */
export function ScriptTaskFields({ form, scripts, scriptsLoading, orphan, versions, versionsLoading, accounts, hasTargets, parameters, argumentIssues, serverArgumentIssues, serverRunAs, serverVersion, mode }: {
  form: ReturnType<typeof useWebkitForm<JobFormValues>>;
  scripts: Script[];
  scriptsLoading: boolean;
  /** The pinned script of the job being revised when it is not offered any more (archived). Shown disabled. */
  orphan?: { id: string; label: string } | null;
  versions: ScriptVersionMeta[];
  versionsLoading: boolean;
  accounts: string[];
  hasTargets: boolean;
  parameters: ScriptParameter[];
  argumentIssues: Map<string, ArgumentIssue>;
  serverArgumentIssues: Map<string, string>;
  serverRunAs?: string;
  serverVersion?: string;
  mode: string;
}) {
  const { t } = useTranslation('cronhub');
  const errors = form.formState.errors;
  const v = form.watch();
  const scriptReg = form.register('script_id');
  const picked = versions.find((x) => x.id === v.script_version_id);
  const root = isRoot(v.run_as);
  const manualStrings = rootManualStrings(parameters);
  return (
    <div className="space-y-4">
      <FormField label={t('job.script.script')} error={errors.script_id?.message} required>
        <Select
          {...scriptReg}
          onChange={(e) => {
            void scriptReg.onChange(e);
            // The old version belongs to the old script; the next version list picks the default again.
            form.setValue('script_version_id', '');
            form.setValue('arguments', {});
          }}
        >
          <option value="">{scriptsLoading ? t('common.loading') : t('job.script.pickScript')}</option>
          {scripts.map((s) => <option key={s.id} value={s.id}>{t('job.script.scriptOption', { name: s.name, slug: s.slug })}</option>)}
          {orphan && !scripts.some((s) => s.id === orphan.id) && <option value={orphan.id} disabled>{t('job.script.archivedOption', { name: orphan.label })}</option>}
        </Select>
      </FormField>
      {v.script_id && (
        <FormField label={t('job.script.version')} error={errors.script_version_id?.message ?? (serverVersion || undefined)} required>
          <Select {...form.register('script_version_id')}>
            <option value="">{versionsLoading ? t('common.loading') : t('job.script.pickVersion')}</option>
            {versions.map((x) => (
              <option key={x.id} value={x.id} disabled={x.revoked}>
                {x.revoked ? t('job.script.versionRevoked', { number: x.version_number }) : t('job.script.versionOption', { number: x.version_number, digest: x.sha256.slice(0, 12) })}
              </option>
            ))}
          </Select>
        </FormField>
      )}
      {picked && (
        <p className="text-sm text-[var(--wk-muted-fg)]" data-testid="script-version-info">
          {t('job.script.versionInfo', { interpreter: interpreterLabel(t, picked.interpreter) })} <Digest value={picked.sha256} full />
        </p>
      )}
      <FormField label={t('job.script.runAs')} description={hasTargets ? undefined : t('job.script.runAsPickTargets')} error={errors.run_as?.message ?? serverRunAs} required>
        <Select {...form.register('run_as')} disabled={accounts.length === 0}>
          <option value="">{accounts.length === 0 && hasTargets ? t('job.script.runAsNone') : t('job.script.pickRunAs')}</option>
          {accounts.map((a) => <option key={a} value={a}>{isRoot(a) ? t('job.script.runAsRootOption') : a}</option>)}
        </Select>
      </FormField>
      {hasTargets && accounts.length === 0 && <p role="note" className="text-sm text-[var(--wk-muted-fg)]">{t('job.script.runAsNoneHint')}</p>}
      {root && (
        <Alert variant="danger" data-testid="root-warning">
          <p className="flex flex-wrap items-center gap-2"><RootBadge /> <span>{t('job.script.rootWarning')}</span></p>
          {manualStrings.length > 0 && <p className="mt-1">{t('job.script.rootManualStrings', { names: manualStrings.join(', ') })}</p>}
        </Alert>
      )}
      {picked && (
        <>
          <ScriptArguments
            legend={t('job.script.arguments')}
            hint={mode === 'manual' ? t('job.script.argumentsHintManual') : t('job.script.argumentsHint')}
            parameters={parameters}
            values={(v.arguments ?? {}) as ArgumentDraft}
            onChange={(next) => form.setValue('arguments', next, { shouldDirty: true })}
            issues={argumentIssues}
            serverIssues={serverArgumentIssues}
            root={root}
          />
          <p role="note" className="text-sm text-[var(--wk-muted-fg)]" data-testid="quoting-reminder">{t('job.script.quotingReminder')}</p>
        </>
      )}
    </div>
  );
}
