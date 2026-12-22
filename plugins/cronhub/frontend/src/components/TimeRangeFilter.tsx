import { useTranslation } from 'react-i18next';
import { Input } from '@hieunyit/webkit-ui';
import { browserTimeZone } from '@hieunyit/webkit-core';

export interface TimeRangeFilterProps {
  after: string;
  before: string;
  onAfter: (value: string) => void;
  onBefore: (value: string) => void;
  /** Ids of the inline error alert, linked with aria-describedby when a bound is rejected. */
  errorId?: string;
  afterInvalid?: boolean;
  beforeInvalid?: boolean;
}

/** Created-at window for the executions list: two labelled date-time inputs read in the browser's time zone. */
export function TimeRangeFilter({ after, before, onAfter, onBefore, errorId, afterInvalid, beforeInvalid }: TimeRangeFilterProps) {
  const { t } = useTranslation('cronhub');
  return (
    <div className="flex flex-wrap items-center gap-2" role="group" aria-label={t('filters.timeRange')}>
      <Input
        type="datetime-local"
        aria-label={t('filters.created_at_after')}
        title={t('filters.timeZoneHint', { zone: browserTimeZone() })}
        value={after}
        max={before || undefined}
        aria-invalid={afterInvalid || undefined}
        aria-describedby={afterInvalid ? errorId : undefined}
        onChange={(e) => onAfter(e.target.value)}
        className="h-8 w-auto text-[length:var(--wk-text-xs)]"
      />
      <Input
        type="datetime-local"
        aria-label={t('filters.created_at_before')}
        title={t('filters.timeZoneHint', { zone: browserTimeZone() })}
        value={before}
        min={after || undefined}
        aria-invalid={beforeInvalid || undefined}
        aria-describedby={beforeInvalid ? errorId : undefined}
        onChange={(e) => onBefore(e.target.value)}
        className="h-8 w-auto text-[length:var(--wk-text-xs)]"
      />
    </div>
  );
}
