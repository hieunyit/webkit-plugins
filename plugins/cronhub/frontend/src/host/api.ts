import { useMemo } from 'react';
import { createTypedClient, useAuth, type TypedClient } from '@hieunyit/webkit-core';
import type { paths } from '../../api/schema';

export function useCronHubApi(): TypedClient<paths> {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}
