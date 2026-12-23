// RFC 6238 (SHA-1, 30 s, 6 digits). Same helper as Webkit's own real E2E (web/e2e/lib/totp.ts on origin/master).
import { createHmac } from 'node:crypto';

function totp(secretHex: string, at: number): string {
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(at / 1000 / 30)));
  const h = createHmac('sha1', Buffer.from(secretHex, 'hex')).update(counter).digest();
  const o = h[h.length - 1]! & 0xf;
  const n = ((h[o]! & 0x7f) << 24) | (h[o + 1]! << 16) | (h[o + 2]! << 8) | h[o + 3]!;
  return String(n % 1_000_000).padStart(6, '0');
}

/** TOTP from a base32 secret (the form enrollMfa returns); `offsetSteps` selects a neighbouring 30 s step. */
export function totpBase32(secretB32: string, at = Date.now(), offsetSteps = 0): string {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = '';
  for (const ch of secretB32.replace(/=+$/, '').toUpperCase()) bits += alphabet.indexOf(ch).toString(2).padStart(5, '0');
  let hex = '';
  for (let i = 0; i + 8 <= bits.length; i += 8) hex += parseInt(bits.slice(i, i + 8), 2).toString(16).padStart(2, '0');
  return totp(hex, at + offsetSteps * 30_000);
}
