import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Select } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT } from '../api/client';

export function ScopePicker() {
  const { t } = useTranslation('cronhub');
  const { api, scope, setScope } = useAuth();
  const groups = useQuery({ queryKey: [CRONHUB_QUERY_ROOT, 'groups'], queryFn: () => api.GET('/groups') });
  return (
    <label className="grid max-w-sm gap-1 text-sm font-medium">
      {t('common.scope')}
      <Select value={scope ?? ''} onChange={(e) => setScope(e.target.value || null)}>
        <option value="">{t('common.selectScope')}</option>
        {(groups.data?.items ?? []).map((g: { id: string; name: string }) => (
          <option key={g.id} value={g.id}>{g.name}</option>
        ))}
      </Select>
    </label>
  );
}
