// Pure helpers for the managed-scripts UI: interpreters, the visible rendering of whitespace-like characters, the
// unified diff parser behind the side-by-side view and the reading of the script-specific 422 problems.
import { isApiError } from '@hieunyit/webkit-core';

export const INTERPRETERS = ['bash', 'sh', 'python3'] as const;
export type Interpreter = (typeof INTERPRETERS)[number];

/** Display name of an interpreter (an unknown one falls back to its raw text). */
export function interpreterLabel(t: (k: string) => string, i: string): string {
  switch (i) {
    case 'bash': return t('script.interpreters.bash');
    case 'sh': return t('script.interpreters.sh');
    case 'python3': return t('script.interpreters.python3');
    default: return i;
  }
}

export const PARAMETER_TYPES = ['string', 'integer', 'boolean', 'enum'] as const;
export type ParameterType = (typeof PARAMETER_TYPES)[number];

/** Largest source the API accepts (256 KiB); the editor warns before the server refuses. */
export const MAX_SCRIPT_BYTES = 262144;
export const MAX_PARAMETERS = 32;

export const byteLength = (text: string): number => new TextEncoder().encode(text).length;

/**
 * Space separators other than the ASCII space (Zs: NBSP, U+2000-200A, U+202F, U+205F, U+3000, ...). The API accepts them
 * (ADR section 6.1) because they are legitimate, so a reviewer must be able to see them: they are rendered as a
 * labelled marker instead of a blank.
 */
const SPACE_LIKE = /[   -   　]/;
const SPACE_LIKE_G = new RegExp(SPACE_LIKE.source, 'g');

/**
 * Characters the API refuses as hidden (controls except TAB, format characters, separators, private use and the
 * blank-looking ones). They never reach a stored version, but the editor shows the line the server complained about,
 * so a reviewer-to-be can find them.
 */
const HIDDEN_G = /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}\p{Co}\u034F\u115F\u1160\u17B4\u17B5\u180B-\u180F\u2800\u3164\uFE00-\uFE0F\uFFA0\u{E0100}-\u{E01EF}]/gu;
const SPACE_OR_HIDDEN_G = new RegExp(`${SPACE_LIKE.source}|${HIDDEN_G.source}`, 'gu');

export type TextPart = { kind: 'text'; text: string } | { kind: 'space'; code: string; char: string; hidden: boolean };

/** `U+00A0` for a character. */
export const codePointLabel = (char: string): string => `U+${(char.codePointAt(0) ?? 0).toString(16).toUpperCase().padStart(4, '0')}`;

/** Splits text into plain runs and space-like characters that must be drawn visibly. */
export function splitVisible(text: string, includeHidden = false): TextPart[] {
  const parts: TextPart[] = [];
  let last = 0;
  for (const m of text.matchAll(includeHidden ? SPACE_OR_HIDDEN_G : SPACE_LIKE_G)) {
    if (m[0] === '\t') continue;
    const at = m.index ?? 0;
    if (at > last) parts.push({ kind: 'text', text: text.slice(last, at) });
    parts.push({ kind: 'space', code: codePointLabel(m[0]), char: m[0], hidden: !SPACE_LIKE.test(m[0]) });
    last = at + m[0].length;
  }
  if (last < text.length) parts.push({ kind: 'text', text: text.slice(last) });
  return parts;
}

export const hasSpaceLike = (text: string): boolean => SPACE_LIKE.test(text);

/** 1-based numbers of the lines that contain a space-like character. */
export function spaceLikeLines(content: string): number[] {
  const out: number[] = [];
  content.split('\n').forEach((l, i) => {
    if (SPACE_LIKE.test(l)) out.push(i + 1);
  });
  return out;
}

// ---- unified diff ----------------------------------------------------------------------------------------------

export interface DiffLine {
  kind: 'context' | 'add' | 'del';
  text: string;
  oldNo: number | null;
  newNo: number | null;
}
export interface DiffHunk {
  header: string;
  lines: DiffLine[];
}
export interface SideRow {
  left: DiffLine | null;
  right: DiffLine | null;
}

/** Parses the unified diff of GET .../diff (`--- / +++` headers, `@@ -a,b +c,d @@` hunks, `\ No newline` markers). */
export function parseUnifiedDiff(diff: string): DiffHunk[] {
  const hunks: DiffHunk[] = [];
  let current: DiffHunk | null = null;
  let oldNo = 0;
  let newNo = 0;
  for (const raw of diff.split('\n')) {
    const head = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(raw);
    if (head) {
      current = { header: raw, lines: [] };
      hunks.push(current);
      oldNo = Number(head[1]);
      newNo = Number(head[2]);
      continue;
    }
    if (!current || raw.startsWith('\\')) continue;
    const mark = raw[0];
    const text = raw.slice(1);
    if (mark === '+') current.lines.push({ kind: 'add', text, oldNo: null, newNo: newNo++ });
    else if (mark === '-') current.lines.push({ kind: 'del', text, oldNo: oldNo++, newNo: null });
    else if (mark === ' ') current.lines.push({ kind: 'context', text, oldNo: oldNo++, newNo: newNo++ });
  }
  return hunks;
}

/** Pairs the removed and added lines of a change block side by side; context lines appear on both sides. */
export function sideBySide(hunk: DiffHunk): SideRow[] {
  const rows: SideRow[] = [];
  let dels: DiffLine[] = [];
  let adds: DiffLine[] = [];
  const flush = () => {
    const n = Math.max(dels.length, adds.length);
    for (let i = 0; i < n; i += 1) rows.push({ left: dels[i] ?? null, right: adds[i] ?? null });
    dels = [];
    adds = [];
  };
  for (const line of hunk.lines) {
    if (line.kind === 'del') dels.push(line);
    else if (line.kind === 'add') adds.push(line);
    else {
      flush();
      rows.push({ left: line, right: line });
    }
  }
  flush();
  return rows;
}

// ---- 422 problems ------------------------------------------------------------------------------------------------

export interface SecretWarning {
  tier: 'warning';
  lines: number[];
}
export interface SecretBlock {
  tier: 'blocking';
  line?: number;
  kind?: string;
  pointer?: string;
}

/** The secret-guard problem of a failed write, or null for any other failure. Never carries the matched text. */
export function secretProblem(error: unknown): SecretWarning | SecretBlock | null {
  if (!isApiError(error) || error.status !== 422 || error.code !== 'script_contains_secret') return null;
  const p = error.problem;
  if (p.tier === 'warning') return { tier: 'warning', lines: Array.isArray(p.lines) ? p.lines.filter((n): n is number => typeof n === 'number') : [] };
  return {
    tier: 'blocking',
    line: typeof p.line === 'number' ? p.line : undefined,
    kind: typeof p.kind === 'string' ? p.kind : undefined,
    pointer: typeof p.pointer === 'string' ? p.pointer : undefined,
  };
}

/** The 1-based line a hidden-character field error names ("Line 12 contains ..."), or undefined. */
export function hiddenCharacterLine(message: string): number | undefined {
  const m = /^Line (\d+) contains /.exec(message);
  return m ? Number(m[1]) : undefined;
}

export interface ScriptFieldProblem {
  pointer: string;
  code: string;
  message: string;
  /** Set for a hidden or invisible character: the line to show. */
  line?: number;
}

/** Field errors of a 422 validation_failed, with the hidden-character line pulled out of the server message. */
export function scriptFieldProblems(error: unknown): ScriptFieldProblem[] {
  if (!isApiError(error) || error.status !== 422) return [];
  return (error.problem.errors ?? [])
    .filter((e) => typeof e.pointer === 'string' && e.pointer !== '')
    .map((e) => ({ pointer: e.pointer as string, code: e.code, message: e.message, line: hiddenCharacterLine(e.message) }));
}

/** Text of the given 1-based lines, for showing where a problem sits (capped). */
export function excerpt(content: string, lines: number[], max = 5): { line: number; text: string }[] {
  const all = content.split('\n');
  return lines.slice(0, max).filter((n) => n >= 1 && n <= all.length).map((n) => ({ line: n, text: all[n - 1] ?? '' }));
}
