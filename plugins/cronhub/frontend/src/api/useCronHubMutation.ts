import { useRef } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { generateIdempotencyKey } from '@hieunyit/webkit-core';
import type { ActionContext } from './actions';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type CronHubApi } from './client';
import { describeCronHubError, errorStatus } from '../lib/errors';
import { useScopeId } from '../lib/scope';

export interface CronHubMutationOptions<V, R> {
  mutationFn: (api: CronHubApi, ctx: ActionContext, vars: V) => Promise<R>;
  /** Called after the cache was invalidated; receives the server result. */
  onSuccess?: (data: R, vars: V) => void | Promise<void>;
}

/**
 * Write mutation for CronHub: injects the scope and an Idempotency-Key, maps failures to per-status messages
 * (403/409/412/415/428 differ), refreshes every CronHub query on success and never caches the result (gcTime 0, so
 * one-time secrets such as enrollment tokens do not linger in the mutation cache).
 *
 * The Idempotency-Key is bound to the submitted payload: retrying the same submission (same variables) after a
 * failure reuses the key so the server can replay the result; changed variables or a success starts a new key.
 */
export function useCronHubMutation<V, R>(options: CronHubMutationOptions<V, R>) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const qc = useQueryClient();
  const pending = useRef<{ fingerprint: string; key: string } | null>(null);
  const scopeId = useScopeId();

  const mutation = useMutation<R, unknown, V>({
    gcTime: 0,
    mutationFn: (vars) => {
      const fingerprint = JSON.stringify([scopeId, vars]);
      if (pending.current?.fingerprint !== fingerprint) pending.current = { fingerprint, key: generateIdempotencyKey() };
      return options.mutationFn(api, { scopeId, idempotencyKey: pending.current.key }, vars);
    },
    onSuccess: async (data, vars) => {
      pending.current = null;
      await qc.invalidateQueries({ queryKey: [CRONHUB_QUERY_ROOT] });
      await options.onSuccess?.(data, vars);
    },
  });

  return {
    ...mutation,
    errorStatus: errorStatus(mutation.error),
    errorMessage: mutation.error ? describeCronHubError(mutation.error, t) : null,
  };
}
