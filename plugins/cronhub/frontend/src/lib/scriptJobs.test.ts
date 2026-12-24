/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import type { ScriptParameter } from '../api/client';
import { argumentIssues, diffArguments, diffParameters, offeredAccounts, scriptWriteProblems, summarizeArguments, takesScripts, toArguments } from './scriptJobs';

const t = (k: string, o?: Record<string, unknown>) => (o ? `${k}${JSON.stringify(o)}` : k);
const runner = (accounts: string[], over: Record<string, unknown> = {}) => ({ capabilities: ['managed_script/1'], profile: { accounts, interpreters: ['bash' as const], ...over } });

describe('targets and accounts', () => {
  it('a runner takes scripts only with managed_script/1 and, when known, the interpreter', () => {
    expect(takesScripts(runner([]))).toBe(true);
    expect(takesScripts({ capabilities: [], profile: { interpreters: ['bash'] } })).toBe(false);
    expect(takesScripts(runner([]), 'bash')).toBe(true);
    expect(takesScripts(runner([]), 'python3')).toBe(false);
    expect(takesScripts({ capabilities: ['managed_script/1'], profile: {} }, 'sh')).toBe(false);
  });

  it('offers the accounts every target advertises, and root only when every target opted in', () => {
    expect(offeredAccounts([])).toEqual([]);
    expect(offeredAccounts([runner(['deploy', 'backup'], { root: true })])).toEqual(['backup', 'deploy', 'root']);
    expect(offeredAccounts([runner(['backup', 'deploy'], { root: true }), runner(['backup'])])).toEqual(['backup']);
    expect(offeredAccounts([runner(['backup'], { root: true }), runner(['backup'], { root: true })])).toEqual(['backup', 'root']);
    expect(offeredAccounts([runner(['a']), runner(['b'])])).toEqual([]);
    expect(offeredAccounts([runner([], { root: true })])).toEqual(['root']);
  });
});

const params: ScriptParameter[] = [
  { name: 'count', type: 'integer', min: 1, max: 10, required: true },
  { name: 'mode', type: 'enum', values: ['fast', 'slow'], default: 'fast', manual: true },
  { name: 'dry', type: 'boolean' },
  { name: 'path', type: 'string', max_length: 8 },
];

describe('typed arguments', () => {
  it('converts only the values that are set, to their types', () => {
    expect(toArguments(params, { count: '5', dry: 'false', path: '/tmp', mode: '', ghost: 'x' })).toEqual({ count: 5, dry: false, path: '/tmp' });
  });

  it('reports what a form can know: required without default, integer, range, enum, length, root charset', () => {
    const check = { root: false };
    expect([...argumentIssues(params, {}, check)]).toEqual([['count', 'required']]);
    expect(argumentIssues(params, { count: 'x' }, check).get('count')).toBe('integer');
    expect(argumentIssues(params, { count: '11' }, check).get('count')).toBe('range');
    expect(argumentIssues(params, { count: '3', mode: 'turbo' }, check).get('mode')).toBe('enum');
    expect(argumentIssues(params, { count: '3', path: '123456789' }, check).get('path')).toBe('maxLength');
    expect(argumentIssues(params, { count: '3', path: 'a b' }, check).size).toBe(0);
    expect(argumentIssues(params, { count: '3', path: 'a b' }, { root: true }).get('path')).toBe('rootCharset');
    expect(argumentIssues(params, { count: '3', path: 'a/b-c.d' }, { root: true }).size).toBe(0);
  });

  it('a value the revision fixed, or a manual parameter of a manual job, is not required again', () => {
    expect(argumentIssues(params, {}, { root: false, optional: (p) => p.name === 'count' }).size).toBe(0);
  });

  it('summarizes values in name order', () => {
    expect(summarizeArguments({ b: 2, a: 'x' })).toBe('a=x, b=2');
    expect(summarizeArguments(null)).toBe('');
  });
});

describe('what an approver compares', () => {
  it('lists added, removed and changed parameters of the contract', () => {
    const before: ScriptParameter[] = [{ name: 'a', type: 'string' }, { name: 'b', type: 'integer', min: 0, max: 1 }, { name: 'gone', type: 'boolean' }];
    const after: ScriptParameter[] = [{ name: 'a', type: 'string' }, { name: 'b', type: 'integer', min: 0, max: 5 }, { name: 'new', type: 'enum', values: ['x'], manual: true }];
    const changes = diffParameters(before, after, t);
    expect(changes.map((c) => [c.name, c.kind])).toEqual([['b', 'changed'], ['new', 'added'], ['gone', 'removed']]);
    expect(changes[0]!.before).toContain('script.review.rangeIs{"min":0,"max":1}');
    expect(changes[0]!.after).toContain('script.review.rangeIs{"min":0,"max":5}');
    expect(diffParameters(after, after, t)).toEqual([]);
  });

  it('lists argument values that differ, with absence on either side', () => {
    expect(diffArguments({ a: 1, b: 'x' }, { a: 2, c: true })).toEqual([
      { name: 'a', before: '1', after: '2' }, { name: 'b', before: 'x', after: undefined }, { name: 'c', before: undefined, after: 'true' },
    ]);
    expect(diffArguments(null, {})).toEqual([]);
  });
});

describe('422 pointers', () => {
  const failure = (errors: unknown[], status = 422) => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code: 'validation_failed', errors } as never });
  it('splits arguments, parameters, targets, version and account', () => {
    const p = scriptWriteProblems(failure([
      { pointer: '/arguments/count', code: 'out_of_range', message: 'm' },
      { pointer: '/parameters/2/pattern', code: 'x', message: 'm' },
      { pointer: '/target_ids/1', code: 'x', message: 'm' },
      { pointer: '/script_version_id', code: 'x', message: 'm' },
      { pointer: '/run_as', code: 'run_as_not_offered', message: 'm' },
    ]));
    expect([...p.arguments]).toEqual([['count', 'out_of_range']]);
    expect(p.parameters).toEqual([2]);
    expect(p.targets).toEqual([1]);
    expect(p.scriptVersion).toBe(true);
    expect(p.runAs).toEqual({ code: 'run_as_not_offered' });
  });
  it('ignores other failures', () => {
    expect(scriptWriteProblems(failure([], 409)).arguments.size).toBe(0);
    expect(scriptWriteProblems(new Error('x')).runAs).toBeNull();
  });
});
