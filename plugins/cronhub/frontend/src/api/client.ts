// Typed client for the CronHub OpenAPI contract (plugins/cronhub/api/cronhub.openapi.yaml -> api/schema.d.ts).
// Paths, query, bodies and responses are checked at compile time; the shell's client adds CSRF and 429 retry.
import { useMemo } from 'react';
import { createTypedClient, useAuth, type TypedClient } from '@hieunyit/webkit-core';
import type { components, paths } from '../../api/schema';

export type CronHubApi = TypedClient<paths>;

type Schemas = components['schemas'];
export type Job = Schemas['Job'];
export type JobRevision = Schemas['JobRevision'];
export type JobDetail = Schemas['JobDetail'];
export type Run = Schemas['Run'];
export type ExecutionDetail = Schemas['ExecutionDetail'];
export type Runner = Schemas['Runner'];
export type CatalogItem = Schemas['CatalogItem'];
export type Dashboard = Schemas['Dashboard'];
export type Incident = Schemas['Incident'];
export type Overview = Schemas['Overview'];
export type Settings = Schemas['Settings'];
export type AttemptLogs = Schemas['AttemptLogs'];
export type Mutation = Schemas['Mutation'];
export type Script = Schemas['Script'];
export type ScriptDetail = Schemas['ScriptDetail'];
export type ScriptVersion = Schemas['ScriptVersion'];
export type ScriptVersionMeta = Schemas['ScriptVersionMeta'];
export type ScriptParameter = Schemas['ScriptParameter'];
export type ScriptDiff = Schemas['ScriptDiff'];

/** Root of every CronHub query key; mutations invalidate this prefix. */
export const CRONHUB_QUERY_ROOT = 'cronhub';

export function useCronHubApi(): CronHubApi {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}
