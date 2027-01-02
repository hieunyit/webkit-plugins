import { useTranslation } from 'react-i18next';
import { CopyableValue } from '@hieunyit/webkit-ui';

/** The copy button for a record id: the id stays out of sight, the operator can still take it (support, API calls). */
export function CopyId({ value }: { value: string }) {
  const { t } = useTranslation('cronhub');
  return <CopyableValue value={value} iconOnly label={t('common.copyId')} />;
}
