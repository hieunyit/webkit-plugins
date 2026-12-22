// Typed client for the CronHub OpenAPI contract (plugins/cronhub/api/cronhub.openapi.yaml -> api/schema.d.ts).
// Paths, query, bodies and responses are checked at compile time; the shell's client adds CSRF and 429 retry.
import { useMemo } from 'react';
import { createTypedClient, useAuth, type TypedClient } from '@hieunyit/webkit-core';
import type { components, paths } from '../../api/schema';

export type CronHubApi = TypedClient<paths>;

type Schemas = components['schemas'];
export type Job = Schemas['Job'];
export type JobRevision = Schemas['JobRevision'];
export type Run = Schemas['Run'];
export type Runner = Schemas['Runner'];
export type CatalogItem = Schemas['CatalogItem'];
export type Dashboard = Schemas['Dashboard'];
export type Settings = Schemas['Settings'];
export type AttemptLogs = Schemas['AttemptLogs'];
export type Mutation = Schemas['Mutation'];

/** Root of every CronHub query key; mutations invalidate this prefix. */
export const CRONHUB_QUERY_ROOT = 'cronhub';

export function useCronHubApi(): CronHubApi {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}

/**
 * If-Match value for a CronHub aggregate version. The CronHub contract (see `If-Match` in the OpenAPI spec and
 * governance.ParseIfMatch) is a strong ETag holding the plain decimal version, e.g. `"3"`. This differs from the
 * core-wide `versionIfMatch` helper of webkit-ui (`"v3"`), which the CronHub backend rejects, so CronHub routes
 * must use this helper until the backend adopts the core format.
 */
export function cronhubIfMatch(version: number | null | undefined): string | undefined {
  return typeof version === 'number' ? `"${version}"` : undefined;
}
