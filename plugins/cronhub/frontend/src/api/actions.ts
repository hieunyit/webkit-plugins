// One typed function per CronHub write endpoint. Callers supply the scope and an Idempotency-Key (see
// useCronHubMutation: the key is reused when the same submission is retried). Record versions go through
// versionIfMatch. Nothing here casts the client: a wrong path, body or parameter fails to compile.
import { versionIfMatch } from '@hieunyit/webkit-ui';
import type { CronHubApi } from './client';
import type { components } from '../../api/schema';

type Schemas = components['schemas'];

export interface ActionContext {
  scopeId: string;
  idempotencyKey: string;
}

interface Versioned {
  id: string;
  version: number | null | undefined;
  /** Explicit If-Match (e.g. the one a 412 dialog reloaded); defaults to the `version` as a strong ETag (`"v<n>"`). */
  ifMatch?: string;
}

const write = (c: ActionContext, version?: number | null, ifMatch?: string) => ({
  query: { scope_id: c.scopeId },
  idempotencyKey: c.idempotencyKey,
  ifMatch: ifMatch ?? versionIfMatch(version),
});

export const cronhubActions = {
  createJob: (api: CronHubApi, c: ActionContext, body: Schemas['CreateJob']) =>
    api.POST('/cronhub/jobs', { ...write(c), body }),
  reviseJob: (api: CronHubApi, c: ActionContext, a: Versioned & { body: Schemas['CreateRevision'] }) =>
    api.POST('/cronhub/jobs/{id}/revisions', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: a.body }),
  rollbackRevision: (api: CronHubApi, c: ActionContext, a: Versioned & { revisionId: string; reason: string }) =>
    api.POST('/cronhub/jobs/{id}/revisions/{revision}/rollback', {
      ...write(c, a.version, a.ifMatch),
      path: { id: a.id, revision: a.revisionId },
      body: { reason: a.reason },
    }),
  approveRevision: (api: CronHubApi, c: ActionContext, a: Versioned & { revisionId: string; reason: string }) =>
    api.POST('/cronhub/jobs/{id}/revisions/{revision}/approve', {
      ...write(c, a.version, a.ifMatch),
      path: { id: a.id, revision: a.revisionId },
      body: { reason: a.reason },
    }),
  publishRevision: (api: CronHubApi, c: ActionContext, a: Versioned & { revisionId: string; reason: string }) =>
    api.POST('/cronhub/jobs/{id}/revisions/{revision}/publish', {
      ...write(c, a.version, a.ifMatch),
      path: { id: a.id, revision: a.revisionId },
      body: { reason: a.reason },
    }),
  // `arguments` are the Manual values of a script job (only parameters marked manual); a catalog job refuses them.
  runJob: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string; arguments?: Schemas['RunRequest']['arguments'] }) =>
    api.POST('/cronhub/jobs/{id}/runs', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason, arguments: a.arguments } }),
  pauseJob: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string }) =>
    api.POST('/cronhub/jobs/{id}/pause', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason } }),
  resumeJob: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string }) =>
    api.POST('/cronhub/jobs/{id}/resume', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason } }),
  cancelAttempt: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string }) =>
    api.POST('/cronhub/attempts/{id}/cancel', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason } }),
  // The outcome is the operator's authorized decision for an attempt whose status is unknown (cronhub-acceptance.md:13).
  reconcileAttempt: (api: CronHubApi, c: ActionContext, a: Versioned & { outcome: Schemas['ReconcileRequest']['outcome']; reason: string }) =>
    api.POST('/cronhub/attempts/{id}/reconcile', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { outcome: a.outcome, reason: a.reason } }),
  // Acknowledge needs an open incident, resolve any unresolved one; the incident's own version is the If-Match.
  acknowledgeIncident: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string }) =>
    api.POST('/cronhub/incidents/{id}/acknowledge', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason } }),
  resolveIncident: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string }) =>
    api.POST('/cronhub/incidents/{id}/resolve', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason } }),
  registerRunner: (api: CronHubApi, c: ActionContext, body: Schemas['CreateRunner']) =>
    api.POST('/cronhub/runners', { ...write(c), body }),
  disableRunner: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string }) =>
    api.POST('/cronhub/runners/{id}/disable', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason } }),
  revokeRunner: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string }) =>
    api.POST('/cronhub/runners/{id}/revoke', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason } }),
  reenrollRunner: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string }) =>
    api.POST('/cronhub/runners/{id}/reenroll', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason } }),
  // Scripts (cronhub:write; revoke is cronhub:manage). A new version and an archive carry the script's row version.
  createScript: (api: CronHubApi, c: ActionContext, body: Schemas['ScriptCreate']) =>
    api.POST('/cronhub/scripts', { ...write(c), body }),
  addScriptVersion: (api: CronHubApi, c: ActionContext, a: Versioned & { body: Schemas['ScriptVersionCreate'] }) =>
    api.POST('/cronhub/scripts/{id}/versions', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: a.body }),
  archiveScript: (api: CronHubApi, c: ActionContext, a: Versioned & { reason: string }) =>
    api.POST('/cronhub/scripts/{id}/archive', { ...write(c, a.version, a.ifMatch), path: { id: a.id }, body: { reason: a.reason } }),
  // Revoking a version changes no script row, so it takes no If-Match.
  revokeScriptVersion: (api: CronHubApi, c: ActionContext, a: { id: string; versionNumber: number; reason: string }) =>
    api.POST('/cronhub/scripts/{id}/versions/{version}/revoke', {
      query: { scope_id: c.scopeId },
      idempotencyKey: c.idempotencyKey,
      path: { id: a.id, version: a.versionNumber },
      body: { reason: a.reason },
    }),
  // PATCH /cronhub/settings is a merge-patch: the shell client sends application/merge-patch+json for PATCH.
  updateSettings: (api: CronHubApi, c: ActionContext, a: { version: number; body: Schemas['UpdateSettings'] }) =>
    api.PATCH('/cronhub/settings', { ...write(c, a.version), body: a.body }),
};

type Params<K extends keyof typeof cronhubActions> = Parameters<(typeof cronhubActions)[K]>[2];
type Tagged<K extends keyof typeof cronhubActions> = { kind: K } & Params<K>;

/**
 * A serialisable description of one write. Because it is plain data, useCronHubMutation can fingerprint it and
 * reuse the Idempotency-Key when the very same submission is retried.
 */
export type CronHubAction =
  | { kind: 'createJob'; body: Params<'createJob'> }
  | Tagged<'reviseJob'>
  | Tagged<'rollbackRevision'>
  | Tagged<'approveRevision'>
  | Tagged<'publishRevision'>
  | Tagged<'runJob'>
  | Tagged<'pauseJob'>
  | Tagged<'resumeJob'>
  | Tagged<'cancelAttempt'>
  | Tagged<'reconcileAttempt'>
  | Tagged<'acknowledgeIncident'>
  | Tagged<'resolveIncident'>
  | { kind: 'createScript'; body: Params<'createScript'> }
  | Tagged<'addScriptVersion'>
  | Tagged<'archiveScript'>
  | Tagged<'revokeScriptVersion'>
  | { kind: 'registerRunner'; body: Params<'registerRunner'> }
  | Tagged<'disableRunner'>
  | Tagged<'revokeRunner'>
  | Tagged<'reenrollRunner'>
  | Tagged<'updateSettings'>;

export function performAction(api: CronHubApi, c: ActionContext, action: CronHubAction) {
  switch (action.kind) {
    case 'createJob': return cronhubActions.createJob(api, c, action.body);
    case 'reviseJob': return cronhubActions.reviseJob(api, c, action);
    case 'rollbackRevision': return cronhubActions.rollbackRevision(api, c, action);
    case 'approveRevision': return cronhubActions.approveRevision(api, c, action);
    case 'publishRevision': return cronhubActions.publishRevision(api, c, action);
    case 'runJob': return cronhubActions.runJob(api, c, action);
    case 'pauseJob': return cronhubActions.pauseJob(api, c, action);
    case 'resumeJob': return cronhubActions.resumeJob(api, c, action);
    case 'cancelAttempt': return cronhubActions.cancelAttempt(api, c, action);
    case 'reconcileAttempt': return cronhubActions.reconcileAttempt(api, c, action);
    case 'acknowledgeIncident': return cronhubActions.acknowledgeIncident(api, c, action);
    case 'resolveIncident': return cronhubActions.resolveIncident(api, c, action);
    case 'createScript': return cronhubActions.createScript(api, c, action.body);
    case 'addScriptVersion': return cronhubActions.addScriptVersion(api, c, action);
    case 'archiveScript': return cronhubActions.archiveScript(api, c, action);
    case 'revokeScriptVersion': return cronhubActions.revokeScriptVersion(api, c, action);
    case 'registerRunner': return cronhubActions.registerRunner(api, c, action.body);
    case 'disableRunner': return cronhubActions.disableRunner(api, c, action);
    case 'revokeRunner': return cronhubActions.revokeRunner(api, c, action);
    case 'reenrollRunner': return cronhubActions.reenrollRunner(api, c, action);
    case 'updateSettings': return cronhubActions.updateSettings(api, c, action);
  }
}
