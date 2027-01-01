// Builds the one-line runner install command (docs/architecture/runner-oneline-install.md section 5).
//
// The string is pasted into a root shell, so nothing is interpolated unchecked: every value must match a strict
// pattern (the installer's own, or stricter) and any mismatch gives no command at all. Because no accepted value can
// contain a quote, a space or any shell metacharacter, the values are written bare, exactly as in the design doc.

export type Downloader = 'curl' | 'wget';

export interface InstallCommandInput {
  downloader: Downloader;
  /** The https origin runners use: `info.origin`, else the page origin. */
  origin: string;
  /** Lower-case hex SHA-256 of the CA, exactly as `info` returns it. When set, the pinned form is built. */
  caSha256?: string;
  token: string;
  runnerId: string;
  groupId: string;
  env: string;
  /** Only when the dialog was opened from Re-enroll. */
  reenroll: boolean;
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const TOKEN = /^wken_[A-Za-z0-9_-]{43}$/;
const ENV = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/;
const PIN = /^[0-9a-f]{64}$/;
// A bare https origin: DNS name or IPv4 (no IPv6 brackets), optional port, no path, query or user info.
const ORIGIN = /^https:\/\/[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$/;

export const isValidOrigin = (v: string): boolean => ORIGIN.test(v);

/** The origin the command uses: the server's, else the page's when that is https. '' when neither qualifies. */
export function resolveOrigin(infoOrigin: string | undefined, pageOrigin: string | undefined): string {
  if (infoOrigin) return isValidOrigin(infoOrigin) ? infoOrigin : '';
  return pageOrigin && isValidOrigin(pageOrigin) ? pageOrigin : '';
}

/** The command, or null when any value fails its pattern. */
export function buildInstallCommand(i: InstallCommandInput): string | null {
  if (!ORIGIN.test(i.origin) || !TOKEN.test(i.token) || !UUID.test(i.runnerId) || !UUID.test(i.groupId) || !ENV.test(i.env)) return null;
  if (i.caSha256 !== undefined && i.caSha256 !== '' && !PIN.test(i.caSha256)) return null;
  const pin = i.caSha256 || '';
  const base = `${i.origin}/api/v1/cronhub`;
  const args = ['--url', i.origin];
  if (pin) args.push('--ca-sha256', pin);
  args.push('--token', i.token, '--runner', i.runnerId, '--group', i.groupId, '--env', i.env);
  if (i.reenroll) args.push('--reenroll');
  const tail = `| sudo sh -s -- ${args.join(' ')}`;
  if (!pin) {
    return i.downloader === 'curl' ? `curl -fsSL ${base}/install.sh ${tail}` : `wget -qO- ${base}/install.sh ${tail}`;
  }
  // Only ca.pem is fetched without verification. The inline check stops the command before install.sh is fetched when
  // the fingerprint differs, with a silent exit status 1. No `; rm`: it would run after a failed check and hide it.
  const check = `[ "$(sed '/^-----/d' "$t" | base64 -d | sha256sum | cut -c1-64)" = ${pin} ]`;
  return i.downloader === 'curl'
    ? `t=$(mktemp) && curl -fsSLk ${base}/install/ca.pem -o "$t" && ${check} && curl -fsSL --cacert "$t" ${base}/install.sh ${tail}`
    : `t=$(mktemp) && wget -q --no-check-certificate -O "$t" ${base}/install/ca.pem && ${check} && wget -qO- --ca-certificate="$t" ${base}/install.sh ${tail}`;
}
