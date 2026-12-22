import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useAuth } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { useCronHubMutation } from '../api/useCronHubMutation';

/**
 * Runs one CronHub write at a time with an audit reason, a status line and (for runner enrollment) a one-time
 * token that never leaves component state: it is cleared on scope change and unmount.
 */
export function useActionRunner() {
  const { t } = useTranslation('cronhub');
  const { scope } = useAuth();
  const [reason, setReason] = useState('');
  const [output, setOutput] = useState('');
  const [token, setToken] = useState('');
  const mutation = useCronHubMutation<CronHubAction, { enrollment_token?: string } | null | undefined>({
    mutationFn: (api, ctx, action) => performAction(api, ctx, action),
    onSuccess: (data) => {
      setToken(data?.enrollment_token ?? '');
      setReason('');
      setOutput(t('common.saved'));
    },
  });
  const { reset } = mutation;
  useEffect(() => {
    setToken('');
    reset();
  }, [scope, reset]);
  useEffect(() => () => setToken(''), []);
  useEffect(() => {
    if (mutation.errorMessage) setOutput(mutation.errorMessage);
  }, [mutation.errorMessage]);

  const run = (action: CronHubAction) => {
    if (!reason.trim()) {
      setOutput(t('common.reasonRequired'));
      return;
    }
    setOutput('');
    setToken('');
    mutation.mutate(action);
  };
  return { reason, setReason, output, token, clearToken: () => setToken(''), run, isPending: mutation.isPending };
}
