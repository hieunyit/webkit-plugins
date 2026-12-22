import { useTranslation } from 'react-i18next';
import { Alert } from '@hieunyit/webkit-ui';
import type { FilterProblem } from '../lib/filters';

/**
 * Server-side validation (422 errors[].parameter) of the list filters, shown next to the filter bar. `labels` maps a
 * query parameter to the visible name of its filter; an unknown parameter is shown under its own name.
 */
export function FilterProblems({ id, problems, labels }: { id: string; problems: FilterProblem[]; labels: Record<string, string> }) {
  const { t } = useTranslation('cronhub');
  if (problems.length === 0) return null;
  return (
    <Alert variant="danger" id={id}>
      <p className="font-medium">{t('filters.invalidTitle')}</p>
      <ul className="list-disc pl-5">
        {problems.map((p) => (
          <li key={`${p.parameter}:${p.message}`}>{t('filters.problem', { filter: labels[p.parameter] ?? p.parameter, message: p.message })}</li>
        ))}
      </ul>
    </Alert>
  );
}
