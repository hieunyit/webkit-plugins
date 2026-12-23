// Pure helpers of script jobs (ADR managed-scripts sections 4.2, 6.3, 6.4 and 8): which targets and accounts a script
// revision may use, the typed argument inputs generated from a parameters contract, the diffs an approver reads, and the
// reading of the 422 pointers of a failed write. The server stays the authority; these checks only save a round trip.
import { isApiError } from '@hieunyit/webkit-core';
import type { Runner, ScriptParameter } from '../api/client';
import type { Translate } from './errors';

export const MANAGED_SCRIPT_CAPABILITY = 'managed_script/1';
export const ROOT_ACCOUNT = 'root';
/** Strings a revision that runs as root may pass (ADR 6.3): no whitespace, quotes, `$`, backtick, `;`, `|`, `&`, `<`, `>`, `*`, `?`. */
export const ROOT_SAFE_STRING = /^[A-Za-z0-9._:/@+-]{1,256}$/;
export const RUN_AS_PATTERN = /^[a-z_][a-z0-9_-]{0,31}$/;

export type ArgumentValue = string | number | boolean;
export type ArgumentValues = Record<string, ArgumentValue>;
/** What the user typed, by parameter name. Always text; an empty text means "not set" (the default applies). */
export type ArgumentDraft = Record<string, string>;

export const isRoot = (runAs: string | null | undefined): boolean => runAs === ROOT_ACCOUNT;

// ---- targets and accounts ----------------------------------------------------------------------------------------

type RunnerOffer = Pick<Runner, 'capabilities' | 'profile'>;

/** Can the machine take a script revision at all (and, when known, one of this interpreter)? */
export function takesScripts(runner: RunnerOffer, interpreter?: string): boolean {
  if (!(runner.capabilities ?? []).includes(MANAGED_SCRIPT_CAPABILITY)) return false;
  return !interpreter || (runner.profile?.interpreters ?? []).includes(interpreter as 'bash');
}

/**
 * Accounts every selected target advertises, `root` last and only when every target has opted in. Nothing selected
 * offers nothing: the choice depends on the targets.
 */
export function offeredAccounts(runners: RunnerOffer[]): string[] {
  const first = runners[0];
  if (!first) return [];
  const sets = runners.map((r) => new Set(r.profile?.accounts ?? []));
  const common = [...(first.profile?.accounts ?? [])].filter((a, i, all) => all.indexOf(a) === i && sets.every((s) => s.has(a))).sort();
  return runners.every((r) => r.profile?.root === true) ? [...common, ROOT_ACCOUNT] : common;
}

// ---- arguments ---------------------------------------------------------------------------------------------------

export const draftFromArguments = (args: Record<string, unknown> | null | undefined): ArgumentDraft =>
  Object.fromEntries(Object.entries(args ?? {}).map(([k, v]) => [k, String(v)]));

/** The typed arguments of a draft: only parameters of the contract that have a value; nothing else is ever sent. */
export function toArguments(params: readonly ScriptParameter[], draft: ArgumentDraft): ArgumentValues {
  const out: ArgumentValues = {};
  for (const p of params) {
    const text = draft[p.name];
    if (text === undefined || text === '') continue;
    if (p.type === 'integer') out[p.name] = Number(text);
    else if (p.type === 'boolean') out[p.name] = text === 'true';
    else out[p.name] = text;
  }
  return out;
}

export type ArgumentIssue = 'required' | 'integer' | 'range' | 'enum' | 'maxLength' | 'rootCharset';

export interface ArgumentCheck {
  /** The revision is submitted for a root account: strings must match ROOT_SAFE_STRING. */
  root: boolean;
  /** Parameters whose value is not required here (a manual parameter of a manual job, or a value the revision fixed). */
  optional?: (p: ScriptParameter) => boolean;
}

/** First problem of each typed argument (by parameter name); a parameter with no problem is absent. */
export function argumentIssues(params: readonly ScriptParameter[], draft: ArgumentDraft, check: ArgumentCheck): Map<string, ArgumentIssue> {
  const out = new Map<string, ArgumentIssue>();
  for (const p of params) {
    const text = draft[p.name] ?? '';
    if (text === '') {
      const hasDefault = p.default !== undefined && p.default !== null;
      if (p.required && !hasDefault && !check.optional?.(p)) out.set(p.name, 'required');
      continue;
    }
    if (p.type === 'integer') {
      if (!/^-?\d+$/.test(text) || !Number.isSafeInteger(Number(text))) out.set(p.name, 'integer');
      else if ((p.min !== undefined && Number(text) < p.min) || (p.max !== undefined && Number(text) > p.max)) out.set(p.name, 'range');
    } else if (p.type === 'enum') {
      if (!(p.values ?? []).includes(text)) out.set(p.name, 'enum');
    } else if (p.type === 'string') {
      if ([...text].length > (p.max_length ?? 1024)) out.set(p.name, 'maxLength');
      else if (check.root && !ROOT_SAFE_STRING.test(text)) out.set(p.name, 'rootCharset');
    }
  }
  return out;
}

/** The parameters an operator may set on a Manual run. */
export const manualParameters = (params: readonly ScriptParameter[] | undefined): ScriptParameter[] => (params ?? []).filter((p) => p.manual === true);

/** Strings of a root revision that cannot be proved safe on the client: manual strings (the server checks pattern and charset). */
export const rootManualStrings = (params: readonly ScriptParameter[] | undefined): string[] =>
  manualParameters(params).filter((p) => p.type === 'string').map((p) => p.name);

// ---- diffs for the approver --------------------------------------------------------------------------------------

const typeLabel = (t: Translate, type: string): string => {
  switch (type) {
    case 'string': return t('script.param.types.string');
    case 'integer': return t('script.param.types.integer');
    case 'boolean': return t('script.param.types.boolean');
    case 'enum': return t('script.param.types.enum');
    default: return type;
  }
};

/** One line that states a parameter's whole contract entry, so two entries can be compared by eye. */
export function parameterSignature(p: ScriptParameter, t: Translate): string {
  const parts: string[] = [typeLabel(t, p.type)];
  if (p.required) parts.push(t('script.param.required'));
  if (p.manual) parts.push(t('script.param.manualShort'));
  if (p.default !== undefined && p.default !== null) parts.push(t('script.review.defaultIs', { value: String(p.default) }));
  if (p.type === 'string') {
    if (p.max_length !== undefined) parts.push(t('script.review.maxLengthIs', { value: p.max_length }));
    if (p.pattern) parts.push(t('script.review.patternIs', { value: p.pattern }));
  }
  if (p.type === 'integer') parts.push(t('script.review.rangeIs', { min: p.min ?? '', max: p.max ?? '' }));
  if (p.type === 'enum') parts.push(t('script.review.valuesAre', { values: (p.values ?? []).join(', ') }));
  return parts.join(' · ');
}

export interface ParameterChange {
  name: string;
  kind: 'added' | 'removed' | 'changed';
  before?: string;
  after?: string;
}

const normalized = (p: ScriptParameter): string => JSON.stringify(Object.entries(p).sort(([a], [b]) => a.localeCompare(b)));

/** Contract differences between two versions, in the order of the new contract then the removed names. */
export function diffParameters(before: readonly ScriptParameter[], after: readonly ScriptParameter[], t: Translate): ParameterChange[] {
  const old = new Map(before.map((p) => [p.name, p]));
  const out: ParameterChange[] = [];
  for (const p of after) {
    const prev = old.get(p.name);
    old.delete(p.name);
    if (!prev) out.push({ name: p.name, kind: 'added', after: parameterSignature(p, t) });
    else if (normalized(prev) !== normalized(p)) out.push({ name: p.name, kind: 'changed', before: parameterSignature(prev, t), after: parameterSignature(p, t) });
  }
  for (const p of old.values()) out.push({ name: p.name, kind: 'removed', before: parameterSignature(p, t) });
  return out;
}

export interface ArgumentChange {
  name: string;
  before?: string;
  after?: string;
}

/** Argument values that differ between two revisions (absent on one side = not set there). */
export function diffArguments(before: ArgumentValues | null | undefined, after: ArgumentValues | null | undefined): ArgumentChange[] {
  const a = before ?? {};
  const b = after ?? {};
  return [...new Set([...Object.keys(b), ...Object.keys(a)])].sort().flatMap((name) => {
    const x = name in a ? String(a[name]) : undefined;
    const y = name in b ? String(b[name]) : undefined;
    return x === y ? [] : [{ name, before: x, after: y }];
  });
}

/** `name=value, name=value` in name order, for a one-line summary. */
export const summarizeArguments = (args: Record<string, unknown> | null | undefined): string =>
  Object.entries(args ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([k, v]) => `${k}=${String(v)}`).join(', ');

// ---- 422 problems of a revision or a Manual run ------------------------------------------------------------------

export interface ScriptWriteProblems {
  /** /arguments/<name>: message code by parameter name. */
  arguments: Map<string, string>;
  /** /parameters/<i>: the contract entry that a root revision cannot take. */
  parameters: number[];
  /** /target_ids/<i> (the machine lacks managed_script/1 or the interpreter). */
  targets: number[];
  scriptVersion: boolean;
  runAs: { code: string } | null;
}

/** Splits the field errors of a failed write by the pointers the managed-scripts API uses. */
export function scriptWriteProblems(error: unknown): ScriptWriteProblems {
  const out: ScriptWriteProblems = { arguments: new Map(), parameters: [], targets: [], scriptVersion: false, runAs: null };
  if (!isApiError(error) || error.status !== 422) return out;
  for (const e of error.problem.errors ?? []) {
    const pointer = typeof e.pointer === 'string' ? e.pointer : '';
    const arg = /^\/arguments\/([^/]+)$/.exec(pointer);
    const param = /^\/parameters\/(\d+)(?:\/.*)?$/.exec(pointer);
    const target = /^\/target_ids\/(\d+)$/.exec(pointer);
    if (arg?.[1]) out.arguments.set(decodeURIComponent(arg[1]), e.code);
    else if (param?.[1]) out.parameters.push(Number(param[1]));
    else if (target?.[1]) out.targets.push(Number(target[1]));
    else if (pointer === '/script_version_id') out.scriptVersion = true;
    else if (pointer === '/run_as') out.runAs = { code: e.code };
  }
  return out;
}
