import { EMPTY_VALUE } from './format';

/** Bounds of a job's memory limit (the API and the database enforce the same numbers). */
export const MEMORY_MIN_BYTES = 64 * 1024 ** 2;
export const MEMORY_MAX_BYTES = 1024 ** 4;

const MIB = 1024 ** 2;
const GIB = 1024 ** 3;
const TIB = 1024 ** 4;
const unitBytes = (u: string | undefined): number => (u === undefined ? 1 : u.toUpperCase() === 'T' ? TIB : u.toUpperCase() === 'G' ? GIB : MIB);

/**
 * Bytes of a typed memory limit: "4G", "512M", "1.5 GiB", "2tb" or a plain number of bytes. Units are powers of 1024, as
 * in runner.json and systemd. null when the text is not a size; the caller checks the bounds.
 */
export function parseMemorySize(text: string): number | null {
  const m = /^(\d+(?:\.\d+)?)\s*(?:([MGT])(?:I?B)?)?$/i.exec(text.trim());
  if (!m) return null;
  if (!m[2] && m[1]!.includes('.')) return null; // a plain byte count is a whole number
  const unit = unitBytes(m[2]);
  const bytes = Math.round(Number(m[1]) * unit);
  return Number.isSafeInteger(bytes) && bytes > 0 ? bytes : null;
}

/** True when the text is empty (no limit) or a size within the bounds. */
export function isValidMemoryInput(text: string): boolean {
  if (text.trim() === '') return true;
  const bytes = parseMemorySize(text);
  return bytes !== null && bytes >= MEMORY_MIN_BYTES && bytes <= MEMORY_MAX_BYTES;
}

/** The form text of a stored limit: "4G" or "512M" when exact, the byte count otherwise; empty for no limit. */
export function memoryInputText(bytes: number | null | undefined): string {
  if (typeof bytes !== 'number') return '';
  if (bytes % TIB === 0) return `${bytes / TIB}T`;
  if (bytes % GIB === 0) return `${bytes / GIB}G`;
  if (bytes % MIB === 0) return `${bytes / MIB}M`;
  return String(bytes);
}

/** Display text of a stored limit: "4 GiB", "512 MiB"; the em dash for null. */
export function formatMemory(bytes: number | null | undefined): string {
  if (typeof bytes !== 'number') return EMPTY_VALUE;
  if (bytes >= TIB && bytes % GIB === 0) return `${trim(bytes / TIB)} TiB`;
  if (bytes >= GIB) return `${trim(bytes / GIB)} GiB`;
  return `${trim(bytes / MIB)} MiB`;
}

const trim = (n: number): string => String(Math.round(n * 100) / 100);
