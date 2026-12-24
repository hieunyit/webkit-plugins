import { useTranslation } from 'react-i18next';
import { FormField, Input, Select } from '@hieunyit/webkit-ui';
import type { ScriptParameter } from '../api/client';
import type { ArgumentDraft, ArgumentIssue } from '../lib/scriptJobs';

/**
 * Typed inputs generated from a parameters contract (ADR 6.3): a select for an enum or a boolean, a whole-number input
 * for an integer, text for a string. An empty input means "not set", so the default (shown as the placeholder or as the
 * first option) applies. Values reach the script as CRONHUB_PARAM_<NAME> environment variables, never as argv.
 */
export function ScriptArguments({ parameters, values, onChange, issues, serverIssues, root, legend, hint }: {
  parameters: readonly ScriptParameter[];
  values: ArgumentDraft;
  onChange: (next: ArgumentDraft) => void;
  /** Client-side problems by parameter name. */
  issues?: Map<string, ArgumentIssue>;
  /** Server field errors (422 /arguments/<name>) by parameter name: the message to show. */
  serverIssues?: Map<string, string>;
  /** The revision runs as root: strings are limited to the safe character set. */
  root?: boolean;
  legend: string;
  hint?: string;
}) {
  const { t } = useTranslation('cronhub');
  const set = (name: string, text: string) => onChange({ ...values, [name]: text });
  if (parameters.length === 0) return <p className="text-sm text-[var(--wk-muted-fg)]">{t('job.script.noParameters')}</p>;
  return (
    <fieldset className="space-y-3 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-3">
      <legend className="px-1 text-sm font-medium">{legend}</legend>
      {hint && <p className="text-sm text-[var(--wk-muted-fg)]">{hint}</p>}
      {parameters.map((p) => {
        const issue = issues?.get(p.name);
        const error = issue ? issueText(t, issue, p) : serverIssues?.get(p.name);
        const defaultText = p.default !== undefined && p.default !== null ? String(p.default) : '';
        const description = [p.description, root && p.type === 'string' ? t('job.script.rootSafeHint') : ''].filter(Boolean).join(' ');
        const value = values[p.name] ?? '';
        return (
          <FormField key={p.name} label={p.name} description={description || undefined} error={error} required={Boolean(p.required) && !defaultText}>
            {p.type === 'enum' || p.type === 'boolean' ? (
              <Select name={`arg_${p.name}`} data-param={p.name} value={value} onChange={(e) => set(p.name, e.target.value)}>
                <option value="">{defaultText ? t('job.script.useDefault', { value: defaultText }) : t('common.notSet')}</option>
                {p.type === 'boolean'
                  ? [<option key="true" value="true">{t('common.yes')}</option>, <option key="false" value="false">{t('common.no')}</option>]
                  : (p.values ?? []).map((v) => <option key={v} value={v}>{v}</option>)}
              </Select>
            ) : (
              <Input
                name={`arg_${p.name}`}
                data-param={p.name}
                autoComplete="off"
                inputMode={p.type === 'integer' ? 'numeric' : undefined}
                maxLength={p.type === 'string' ? (p.max_length ?? 1024) : undefined}
                placeholder={defaultText ? t('job.script.useDefault', { value: defaultText }) : p.type === 'integer' ? t('job.script.integerRange', { min: p.min ?? '', max: p.max ?? '' }) : undefined}
                value={value}
                onChange={(e) => set(p.name, e.target.value)}
              />
            )}
          </FormField>
        );
      })}
    </fieldset>
  );
}

function issueText(t: (k: string, o?: Record<string, unknown>) => string, issue: ArgumentIssue, p: ScriptParameter): string {
  switch (issue) {
    case 'required': return t('job.script.issue.required');
    case 'integer': return t('job.script.issue.integer');
    case 'range': return t('job.script.issue.range', { min: p.min ?? '', max: p.max ?? '' });
    case 'enum': return t('job.script.issue.enum');
    case 'maxLength': return t('job.script.issue.maxLength', { max: p.max_length ?? 1024 });
    case 'rootCharset': return t('job.script.issue.rootCharset');
  }
}
