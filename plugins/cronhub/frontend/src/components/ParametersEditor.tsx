import { useTranslation } from 'react-i18next';
import { Button, Checkbox, FormField, Input, Select, Textarea } from '@hieunyit/webkit-ui';
import { canAddParameter, emptyDraft, type DraftProblem, type ParameterDraft } from '../lib/scriptParams';
import { PARAMETER_TYPES } from '../lib/scripts';

/**
 * Editor of the parameters contract: one fieldset per parameter. Values reach the script as CRONHUB_PARAM_<NAME>
 * variables; `manual` lets an operator override the value for a Manual run.
 */
export function ParametersEditor({ drafts, onChange, problems, serverProblems }: {
  drafts: ParameterDraft[];
  onChange: (next: ParameterDraft[]) => void;
  problems: Map<number, DraftProblem>;
  /** Messages of server-side field errors under /parameters/<index>/..., by index. */
  serverProblems: Map<number, string>;
}) {
  const { t } = useTranslation('cronhub');
  const set = (i: number, patch: Partial<ParameterDraft>) => onChange(drafts.map((d, j) => (j === i ? { ...d, ...patch } : d)));
  const problemText = (i: number): string | undefined => {
    const p = problems.get(i);
    if (p) {
      switch (p) {
        case 'name': return t('script.param.problem.name');
        case 'duplicate': return t('script.param.problem.duplicate');
        case 'range': return t('script.param.problem.range');
        case 'enumValues': return t('script.param.problem.enumValues');
        case 'enumDefault': return t('script.param.problem.enumDefault');
        case 'integerDefault': return t('script.param.problem.integerDefault');
        case 'maxLength': return t('script.param.problem.maxLength');
        default: return undefined;
      }
    }
    return serverProblems.get(i);
  };
  return (
    <section aria-label={t('script.param.title')} className="space-y-3">
      <div>
        <h3 className="font-medium">{t('script.param.title')}</h3>
        <p className="text-sm text-[var(--wk-muted-fg)]">{t('script.param.hint')}</p>
      </div>
      {drafts.length === 0 && <p className="text-sm">{t('script.param.none')}</p>}
      {drafts.map((d, i) => {
        const label = d.name || String(i + 1);
        const error = problemText(i);
        return (
          <fieldset key={d.uid} className="space-y-2 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-3">
            <legend className="px-1 text-sm font-medium">{t('script.param.entry', { name: label })}</legend>
            <div className="grid gap-2 sm:grid-cols-2">
              <FormField label={t('script.param.name')} required>
                <Input autoComplete="off" aria-label={t('script.param.nameOf', { index: i + 1 })} value={d.name} onChange={(e) => set(i, { name: e.target.value })} />
              </FormField>
              <FormField label={t('script.param.type')}>
                <Select aria-label={t('script.param.typeOf', { name: label })} value={d.type} onChange={(e) => set(i, { type: e.target.value as ParameterDraft['type'] })}>
                  {PARAMETER_TYPES.map((x) => <option key={x} value={x}>{typeLabel(t, x)}</option>)}
                </Select>
              </FormField>
            </div>
            {d.type === 'string' && (
              <div className="grid gap-2 sm:grid-cols-2">
                <FormField label={t('script.param.maxLength')}>
                  <Input inputMode="numeric" autoComplete="off" aria-label={t('script.param.maxLengthOf', { name: label })} value={d.maxLength} onChange={(e) => set(i, { maxLength: e.target.value })} />
                </FormField>
                <FormField label={t('script.param.pattern')} description={t('script.param.patternHint')}>
                  <Input autoComplete="off" aria-label={t('script.param.patternOf', { name: label })} value={d.pattern} onChange={(e) => set(i, { pattern: e.target.value })} />
                </FormField>
              </div>
            )}
            {d.type === 'integer' && (
              <div className="grid gap-2 sm:grid-cols-2">
                <FormField label={t('script.param.min')} required>
                  <Input inputMode="numeric" autoComplete="off" aria-label={t('script.param.minOf', { name: label })} value={d.min} onChange={(e) => set(i, { min: e.target.value })} />
                </FormField>
                <FormField label={t('script.param.max')} required>
                  <Input inputMode="numeric" autoComplete="off" aria-label={t('script.param.maxOf', { name: label })} value={d.max} onChange={(e) => set(i, { max: e.target.value })} />
                </FormField>
              </div>
            )}
            {d.type === 'enum' && (
              <FormField label={t('script.param.values')} description={t('script.param.valuesHint')} required>
                <Textarea aria-label={t('script.param.valuesOf', { name: label })} value={d.values} onChange={(e) => set(i, { values: e.target.value })} />
              </FormField>
            )}
            <FormField label={t('script.param.default')} description={t('script.param.defaultHint')}>
              {d.type === 'boolean' ? (
                <Select aria-label={t('script.param.defaultOf', { name: label })} value={d.default} onChange={(e) => set(i, { default: e.target.value })}>
                  <option value="">{t('common.notSet')}</option>
                  <option value="true">{t('common.yes')}</option>
                  <option value="false">{t('common.no')}</option>
                </Select>
              ) : (
                <Input autoComplete="off" aria-label={t('script.param.defaultOf', { name: label })} value={d.default} onChange={(e) => set(i, { default: e.target.value })} />
              )}
            </FormField>
            <FormField label={t('script.param.description')}>
              <Input autoComplete="off" aria-label={t('script.param.descriptionOf', { name: label })} value={d.description} onChange={(e) => set(i, { description: e.target.value })} />
            </FormField>
            <div className="flex flex-wrap gap-4 text-sm">
              <label className="flex items-center gap-2">
                <Checkbox checked={d.required} onChange={(e) => set(i, { required: e.target.checked })} aria-label={t('script.param.requiredOf', { name: label })} />
                {t('script.param.required')}
              </label>
              <label className="flex items-center gap-2">
                <Checkbox checked={d.manual} onChange={(e) => set(i, { manual: e.target.checked })} aria-label={t('script.param.manualOf', { name: label })} />
                {t('script.param.manual')}
              </label>
            </div>
            {error && <p role="alert" className="text-sm text-[var(--wk-danger)]">{error}</p>}
            <Button type="button" size="sm" variant="outline" aria-label={t('script.param.removeOf', { name: label })} onClick={() => onChange(drafts.filter((_, j) => j !== i))}>
              {t('script.param.remove')}
            </Button>
          </fieldset>
        );
      })}
      <Button type="button" size="sm" variant="outline" disabled={!canAddParameter(drafts)} onClick={() => onChange([...drafts, emptyDraft()])}>
        {t('script.param.add')}
      </Button>
    </section>
  );
}

function typeLabel(t: (k: string) => string, type: string): string {
  switch (type) {
    case 'string': return t('script.param.types.string');
    case 'integer': return t('script.param.types.integer');
    case 'boolean': return t('script.param.types.boolean');
    case 'enum': return t('script.param.types.enum');
    default: return type;
  }
}
