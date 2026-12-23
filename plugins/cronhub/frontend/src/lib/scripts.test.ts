/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { draftProblems, emptyDraft, fromParameter, toParameter } from './scriptParams';
import { hiddenCharacterLine, parseUnifiedDiff, scriptFieldProblems, secretProblem, sideBySide, spaceLikeLines, splitVisible } from './scripts';

const problem = (status: number, code: string, extra: Record<string, unknown> = {}) =>
  new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code, ...extra } as never });

describe('splitVisible', () => {
  it('marks NBSP, ideographic space and thin spaces and leaves the ASCII space alone', () => {
    const parts = splitVisible('a b c　d e');
    expect(parts.filter((p) => p.kind === 'space').map((p) => (p.kind === 'space' ? p.code : ''))).toEqual(['U+00A0', 'U+3000', 'U+200A']);
    expect(parts.map((p) => (p.kind === 'text' ? p.text : '|')).join('')).toBe('a b|c|d|e');
  });
  it('returns one text part for plain text and nothing for empty text', () => {
    expect(splitVisible('echo hi')).toEqual([{ kind: 'text', text: 'echo hi' }]);
    expect(splitVisible('')).toEqual([]);
  });
  it('lists the lines that carry a space-like character', () => {
    expect(spaceLikeLines('ok\nx y\nz\n　')).toEqual([2, 4]);
  });
});

describe('unified diff', () => {
  const diff = [
    '--- v1', '+++ v2', '@@ -1,4 +1,5 @@', ' #!/bin/bash', '-echo one', '-echo two', '+echo ONE', '+echo TWO', '+echo three', ' exit 0', '\\ No newline at end of file',
  ].join('\n');
  it('parses hunks with line numbers on both sides and skips the headers and the no-newline marker', () => {
    const [h] = parseUnifiedDiff(diff);
    expect(h!.header).toBe('@@ -1,4 +1,5 @@');
    expect(h!.lines.map((l) => [l.kind, l.oldNo, l.newNo])).toEqual([
      ['context', 1, 1], ['del', 2, null], ['del', 3, null], ['add', null, 2], ['add', null, 3], ['add', null, 4], ['context', 4, 5],
    ]);
  });
  it('pairs removed and added lines side by side and fills the shorter side with blanks', () => {
    const rows = sideBySide(parseUnifiedDiff(diff)[0]!);
    expect(rows).toHaveLength(5);
    expect(rows[1]!.left?.text).toBe('echo one');
    expect(rows[1]!.right?.text).toBe('echo ONE');
    expect(rows[3]!.left).toBeNull();
    expect(rows[3]!.right?.text).toBe('echo three');
    expect(rows[0]!.left).toBe(rows[0]!.right);
  });
  it('handles an empty diff', () => {
    expect(parseUnifiedDiff('')).toEqual([]);
  });
});

describe('script problems', () => {
  it('reads the warning tier with its lines and the blocking tier with its line, kind and pointer', () => {
    expect(secretProblem(problem(422, 'script_contains_secret', { tier: 'warning', lines: [3, 9] }))).toEqual({ tier: 'warning', lines: [3, 9] });
    expect(secretProblem(problem(422, 'script_contains_secret', { tier: 'blocking', line: 7, kind: 'private_key' }))).toEqual({ tier: 'blocking', line: 7, kind: 'private_key', pointer: undefined });
    expect(secretProblem(problem(422, 'script_contains_secret', { tier: 'blocking', pointer: '/parameters/0/default' }))).toMatchObject({ tier: 'blocking', pointer: '/parameters/0/default' });
  });
  it('ignores every other failure', () => {
    expect(secretProblem(problem(422, 'validation_failed'))).toBeNull();
    expect(secretProblem(problem(409, 'script_contains_secret'))).toBeNull();
    expect(secretProblem(new Error('x'))).toBeNull();
  });
  it('pulls the line out of a hidden-character field error', () => {
    expect(hiddenCharacterLine('Line 12 contains an invisible or bidirectional formatting character, which can hide code from a reviewer')).toBe(12);
    expect(hiddenCharacterLine('Content is required')).toBeUndefined();
    const fields = scriptFieldProblems(problem(422, 'validation_failed', { errors: [{ pointer: '/content', code: 'invalid_format', message: 'Line 4 contains a control character, which can hide code from a reviewer' }, { parameter: 'x', code: 'required', message: 'm' }] }));
    expect(fields).toEqual([{ pointer: '/content', code: 'invalid_format', message: expect.any(String), line: 4 }]);
  });
});

describe('parameters contract drafts', () => {
  it('sends only the fields that belong to the type, typed', () => {
    expect(toParameter({ ...emptyDraft(), name: 'count', type: 'integer', min: '1', max: '9', default: '3', required: true, manual: true, pattern: 'ignored', maxLength: '5' }))
      .toEqual({ name: 'count', type: 'integer', required: true, manual: true, default: 3, min: 1, max: 9 });
    expect(toParameter({ ...emptyDraft(), name: 'dry_run', type: 'boolean', default: 'false' })).toEqual({ name: 'dry_run', type: 'boolean', default: false });
    expect(toParameter({ ...emptyDraft(), name: 'mode', type: 'enum', values: 'fast\n slow \n\n', default: 'fast' })).toEqual({ name: 'mode', type: 'enum', default: 'fast', values: ['fast', 'slow'] });
    expect(toParameter({ ...emptyDraft(), name: 'target', type: 'string', maxLength: '64', pattern: '[a-z]+', description: ' where ' })).toEqual({ name: 'target', type: 'string', description: 'where', max_length: 64, pattern: '[a-z]+' });
  });
  it('round-trips an API entry', () => {
    const p = { name: 'mode', type: 'enum' as const, required: true, values: ['a', 'b'], default: 'a' };
    expect(toParameter(fromParameter(p))).toEqual(p);
  });
  it('flags names, duplicates, ranges, enum values and defaults before a round trip', () => {
    const base = emptyDraft();
    const problems = draftProblems([
      { ...base, name: 'Bad-Name' },
      { ...base, name: 'ok' },
      { ...base, name: 'ok' },
      { ...base, name: 'n', type: 'integer', min: '5', max: '1' },
      { ...base, name: 'm', type: 'integer', min: '1', max: '5', default: '9' },
      { ...base, name: 'e', type: 'enum', values: '' },
      { ...base, name: 'f', type: 'enum', values: 'a', default: 'z' },
      { ...base, name: 's', type: 'string', maxLength: '2000' },
      { ...base, name: 'fine', type: 'integer', min: '1', max: '5', default: '2' },
    ]);
    expect([...problems.entries()]).toEqual([[0, 'name'], [2, 'duplicate'], [3, 'range'], [4, 'integerDefault'], [5, 'enumValues'], [6, 'enumDefault'], [7, 'maxLength']]);
  });
});
