// Draft model of the parameters contract editor (ADR section 6.3): every input is text while the user types, and
// toParameter turns a draft into the typed API entry. Server-side rules stay authoritative; these checks only catch
// what a form can say before a round trip.
import type { ScriptParameter } from '../api/client';
import { MAX_PARAMETERS, PARAMETER_TYPES, type ParameterType } from './scripts';

export interface ParameterDraft {
  /** Stable React key; never sent. */
  uid: number;
  name: string;
  type: ParameterType;
  required: boolean;
  manual: boolean;
  default: string;
  description: string;
  maxLength: string;
  pattern: string;
  min: string;
  max: string;
  /** enum values, one per line */
  values: string;
}

let nextUid = 1;
export const emptyDraft = (): ParameterDraft => ({
  uid: nextUid++, name: '', type: 'string', required: false, manual: false, default: '', description: '', maxLength: '', pattern: '', min: '', max: '', values: '',
});

export function fromParameter(p: ScriptParameter): ParameterDraft {
  const d = emptyDraft();
  return {
    ...d,
    name: p.name,
    type: (PARAMETER_TYPES as readonly string[]).includes(p.type) ? p.type : 'string',
    required: Boolean(p.required),
    manual: Boolean(p.manual),
    default: p.default === undefined || p.default === null ? '' : String(p.default),
    description: p.description ?? '',
    maxLength: p.max_length !== undefined ? String(p.max_length) : '',
    pattern: p.pattern ?? '',
    min: p.min !== undefined ? String(p.min) : '',
    max: p.max !== undefined ? String(p.max) : '',
    values: (p.values ?? []).join('\n'),
  };
}

const lines = (text: string): string[] => text.split('\n').map((l) => l.trim()).filter(Boolean);

/** The API entry of a draft. Fields that do not belong to the type are not sent (the server refuses them). */
export function toParameter(d: ParameterDraft): ScriptParameter {
  const out: ScriptParameter = { name: d.name.trim(), type: d.type };
  if (d.required) out.required = true;
  if (d.manual) out.manual = true;
  if (d.description.trim()) out.description = d.description.trim();
  if (d.default !== '') {
    if (d.type === 'integer') out.default = Number(d.default);
    else if (d.type === 'boolean') out.default = d.default === 'true';
    else out.default = d.default;
  }
  if (d.type === 'string') {
    if (d.maxLength.trim()) out.max_length = Number(d.maxLength);
    if (d.pattern !== '') out.pattern = d.pattern;
  }
  if (d.type === 'integer') {
    out.min = Number(d.min);
    out.max = Number(d.max);
  }
  if (d.type === 'enum') out.values = lines(d.values);
  return out;
}

export type DraftProblem = 'name' | 'duplicate' | 'range' | 'enumValues' | 'enumDefault' | 'integerDefault' | 'maxLength';

/** First client-side problem of each draft (index to problem); the entry is clean when absent. */
export function draftProblems(drafts: ParameterDraft[]): Map<number, DraftProblem> {
  const out = new Map<number, DraftProblem>();
  const seen = new Set<string>();
  drafts.forEach((d, i) => {
    const name = d.name.trim();
    if (!/^[a-z][a-z0-9_]{0,31}$/.test(name)) return void out.set(i, 'name');
    if (seen.has(name)) return void out.set(i, 'duplicate');
    seen.add(name);
    if (d.type === 'integer') {
      const lo = Number(d.min);
      const hi = Number(d.max);
      if (d.min.trim() === '' || d.max.trim() === '' || !Number.isInteger(lo) || !Number.isInteger(hi) || lo > hi) return void out.set(i, 'range');
      if (d.default !== '' && (!Number.isInteger(Number(d.default)) || Number(d.default) < lo || Number(d.default) > hi)) return void out.set(i, 'integerDefault');
    }
    if (d.type === 'enum') {
      const values = lines(d.values);
      if (values.length < 1 || values.length > 64) return void out.set(i, 'enumValues');
      if (d.default !== '' && !values.includes(d.default)) return void out.set(i, 'enumDefault');
    }
    if (d.type === 'string' && d.maxLength.trim() !== '') {
      const n = Number(d.maxLength);
      if (!Number.isInteger(n) || n < 1 || n > 1024) return void out.set(i, 'maxLength');
    }
  });
  return out;
}

export const canAddParameter = (drafts: ParameterDraft[]): boolean => drafts.length < MAX_PARAMETERS;
