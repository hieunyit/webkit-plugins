import { baseURL } from './env';

export class ApiError extends Error {
  constructor(readonly status: number, readonly body: unknown, message: string) {
    super(message);
  }
}

/**
 * Minimal Webkit API session (cookie jar + CSRF token) for fixtures and out-of-band assertions. Requests go to the
 * TLS listener; Node verifies it against the throwaway CA (NODE_EXTRA_CA_CERTS, set by scripts/e2e.sh).
 */
export class ApiSession {
  constructor(public cookie = '', public csrf = '') {}

  async request(method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<{ status: number; json: any; headers: Headers }> {
    const res = await fetch(`${baseURL()}/api/v1${path}`, {
      method,
      headers: {
        ...(body === undefined ? {} : { 'content-type': 'application/json' }),
        origin: baseURL(),
        ...(this.cookie ? { cookie: this.cookie } : {}),
        ...(this.csrf ? { 'csrf-token': this.csrf } : {}),
        ...headers,
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await res.text();
    const set = res.headers.getSetCookie().map((c) => c.split(';')[0]!).join('; ');
    if (set) this.cookie = set;
    let json: any = null;
    try { json = text ? JSON.parse(text) : null; } catch { json = text; }
    if (json && typeof json === 'object' && typeof json.csrf_token === 'string') this.csrf = json.csrf_token;
    return { status: res.status, json, headers: res.headers };
  }

  async ok(method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<any> {
    const res = await this.request(method, path, body, { ...(method === 'POST' && !path.startsWith('/auth') ? { 'idempotency-key': crypto.randomUUID() } : {}), ...headers });
    if (res.status >= 300) throw new ApiError(res.status, res.json, `${method} ${path} -> ${res.status} ${JSON.stringify(res.json)}`);
    return res.json;
  }
}
