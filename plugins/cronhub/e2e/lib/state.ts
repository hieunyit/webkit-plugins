import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname } from 'node:path';

export const STATE_DIR = new URL('../.state/', import.meta.url).pathname;
const FIXTURES = `${STATE_DIR}fixtures.json`;

export type Who = 'admin' | 'reviewer' | 'limited';

export interface Person {
  who: Who;
  email: string;
  name: string;
  userId: string;
  password: string;
  totpSecret: string;
  /** One-use MFA recovery codes returned by confirmMfa; used for logins and step-up so TOTP steps never collide. */
  recoveryCodes: string[];
}

export interface Fixtures {
  people: Record<Who, Person>;
  group: { id: string; name: string };
  serviceAccounts: { admin: { id: string; name: string }; reviewer: { id: string; name: string } };
  /** Browser-independent API session of the admin, created during setup (elevated). */
  adminSession: { cookie: string; csrf: string };
}

export function writeFixtures(f: Fixtures): void {
  mkdirSync(dirname(FIXTURES), { recursive: true });
  writeFileSync(FIXTURES, JSON.stringify(f, null, 2));
}

export function readFixtures(): Fixtures {
  return JSON.parse(readFileSync(FIXTURES, 'utf8')) as Fixtures;
}

/** Takes the next unused recovery code of a person (single worker, so a plain read-modify-write is enough). */
export function takeRecoveryCode(who: Who): string {
  const f = readFixtures();
  const code = f.people[who].recoveryCodes.shift();
  if (!code) throw new Error(`no recovery codes left for ${who}`);
  writeFixtures(f);
  return code;
}

/** Puts back a recovery code that was taken but never sent. */
export function returnRecoveryCode(who: Who, code: string): void {
  const f = readFixtures();
  f.people[who].recoveryCodes.unshift(code);
  writeFixtures(f);
}

export const storagePath = (who: Who): string => `${STATE_DIR}${who}.storage.json`;

const RUNTIME = `${STATE_DIR}runtime.json`;
export interface Runtime {
  runnerId?: string;
  runnerName?: string;
  jobs?: Record<string, { id: string; slug: string }>;
}
export function readRuntime(): Runtime {
  try {
    return JSON.parse(readFileSync(RUNTIME, 'utf8')) as Runtime;
  } catch {
    return {};
  }
}
export function patchRuntime(patch: Partial<Runtime>): Runtime {
  const next = { ...readRuntime(), ...patch };
  mkdirSync(dirname(RUNTIME), { recursive: true });
  writeFileSync(RUNTIME, JSON.stringify(next, null, 2));
  return next;
}
