/** A SHA-256 digest: the first 12 hex characters in the table, the full value as title and (when `full`) in the text. */
export function Digest({ value, full = false }: { value: string | null | undefined; full?: boolean }) {
  if (!value) return null;
  return <code className="break-all font-mono text-xs" title={value}>{full ? value : value.slice(0, 12)}</code>;
}
