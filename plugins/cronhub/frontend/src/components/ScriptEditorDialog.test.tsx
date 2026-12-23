/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import type { Script } from '../api/client';
import { click, flush, mount, typeInto } from '../testing/harness';
import { ScriptEditorDialog } from './ScriptEditorDialog';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111' }),
}));

const problem = (status: number, code: string, extra: Record<string, unknown> = {}) => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code, ...extra } as never });
const script: Script = { id: 's1', scope_id: 'sc', slug: 'backup', name: 'Backup', description: 'd', version: 3, created_at: '2026-12-01T00:00:00Z', created_by: 'u', latest_version_id: 'v2', latest_version_number: 2, latest_sha256: 'ab'.repeat(32), latest_interpreter: 'sh', latest_size_bytes: 10 };
const latestVersion = { id: 'v2', script_id: 's1', version_number: 2, sha256: 'ab'.repeat(32), size_bytes: 10, interpreter: 'sh', parameters: [{ name: 'mode', type: 'enum', values: ['a', 'b'], default: 'a', manual: true }], created_by: 'u', created_at: '2026-12-01T00:00:00Z', reason: 'r', revoked: false, content: 'echo old\n' };

let row: Record<string, unknown>;
let writes: Array<{ path: string; init: Record<string, any> }>;
let writeImpl: () => unknown;
beforeEach(() => {
  document.body.replaceChildren();
  writes = [];
  row = { ...script };
  writeImpl = () => ({ data: { id: 's1', version: 4 } });
  requestRaw.mockReset();
  requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
    if (init.method === 'GET' && path === '/cronhub/scripts/s1') return { data: row };
    if (init.method === 'GET' && path === '/cronhub/scripts/s1/versions/2') return { data: latestVersion };
    if (init.method === 'GET' && path === '/cronhub/scripts/s1/versions/3') return { data: { ...latestVersion, version_number: 3, content: 'echo theirs\n' } };
    writes.push({ path, init: init as never });
    return writeImpl();
  });
});

const q = (sel: string) => document.body.querySelector<HTMLInputElement & HTMLSelectElement & HTMLTextAreaElement>(sel)!;
const field = (name: string) => q(`[name="${name}"]`);
const submit = () => document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!;
const ack = () => document.body.querySelector<HTMLInputElement>('input[type="checkbox"]:not([aria-label])')!;

async function open(id: string | null) {
  await mount(<ScriptEditorDialog open scriptId={id} onClose={() => undefined} />);
  await flush();
  await flush();
}
async function fillCreate(content = 'echo hi\n') {
  await typeInto(field('slug'), 'nightly');
  await typeInto(field('name'), 'Nightly');
  await typeInto(field('content'), content);
  await typeInto(field('reason'), 'first version');
}

describe('ScriptEditorDialog create', () => {
  it('creates a script with its interpreter, source, parameters and reason', async () => {
    await open(null);
    await fillCreate();
    await typeInto(field('interpreter'), 'python3');
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent === 'script.param.add')!);
    await typeInto(q('[aria-label="script.param.nameOf"]'), 'mode');
    await typeInto(q('[aria-label="script.param.typeOf"]'), 'enum');
    await typeInto(q('[aria-label="script.param.valuesOf"]'), 'fast\nslow');
    await click(submit());
    expect(writes).toHaveLength(1);
    expect(writes[0]!.path).toBe('/cronhub/scripts');
    expect(writes[0]!.init.body).toEqual({
      slug: 'nightly', name: 'Nightly', description: undefined, interpreter: 'python3', content: 'echo hi\n', reason: 'first version',
      parameters: [{ name: 'mode', type: 'enum', values: ['fast', 'slow'] }],
    });
    expect(writes[0]!.init.idempotencyKey).toBeTruthy();
  });

  it('checks required fields and the 256 KiB bound before sending', async () => {
    await open(null);
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('cronhub:validation.slugRequired');
    expect(document.body.textContent).toContain('cronhub:validation.contentRequired');
    await fillCreate('x'.repeat(262145));
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('cronhub:validation.contentTooLarge');
  });

  it('holds a parameter with a bad name back until it is fixed', async () => {
    await open(null);
    await fillCreate();
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent === 'script.param.add')!);
    await typeInto(q('[aria-label="script.param.nameOf"]'), 'Bad Name');
    await click(submit());
    expect(writes).toHaveLength(0);
    expect(document.body.textContent).toContain('script.param.problem.name');
  });

  it('shows space-like characters of the source as a notice', async () => {
    await open(null);
    await typeInto(field('content'), 'echo hi\n');
    expect(document.body.querySelector('[data-space-marker="U+00A0"]')).not.toBeNull();
    expect(document.body.textContent).toContain('script.spaceLikeNotice');
  });
});

describe('secret guard', () => {
  it('warning tier: shows the lines, blocks the resend until the explicit acknowledgement, then resends with acknowledge_secret_warning', async () => {
    writeImpl = () => { throw problem(422, 'script_contains_secret', { tier: 'warning', lines: [2] }); };
    await open(null);
    await fillCreate('echo start\nPASSWORD=$(cat /etc/pw)\n');
    await click(submit());
    expect(writes).toHaveLength(1);
    expect(writes[0]!.init.body.acknowledge_secret_warning).toBeUndefined();
    expect(document.body.textContent).toContain('script.secretWarning');
    expect(document.body.textContent).toContain('PASSWORD=$(cat /etc/pw)');
    // Not acknowledged yet: the submit button is locked and nothing more is sent.
    expect(submit().disabled).toBe(true);
    await click(submit());
    expect(writes).toHaveLength(1);
    writeImpl = () => ({ data: { id: 's2', version: 1 } });
    await click(ack());
    expect(submit().disabled).toBe(false);
    await click(submit());
    expect(writes).toHaveLength(2);
    expect(writes[1]!.init.body.acknowledge_secret_warning).toBe(true);
    // A different payload is a new submission, so it carries its own Idempotency-Key.
    expect(writes[1]!.init.idempotencyKey).not.toBe(writes[0]!.init.idempotencyKey);
  });

  it('editing the source voids the warning and its acknowledgement', async () => {
    writeImpl = () => { throw problem(422, 'script_contains_secret', { tier: 'warning', lines: [1] }); };
    await open(null);
    await fillCreate('TOKEN=abc\n');
    await click(submit());
    await click(ack());
    await typeInto(field('content'), 'TOKEN=$(cat /etc/t)\n');
    expect(document.body.textContent).not.toContain('script.secretWarning');
    expect(submit().disabled).toBe(false);
  });

  it('blocking tier: names the line and kind, offers no acknowledgement, and never sends one', async () => {
    writeImpl = () => { throw problem(422, 'script_contains_secret', { tier: 'blocking', line: 5, kind: 'private_key' }); };
    await open(null);
    await fillCreate('a\nb\nc\nd\n-----BEGIN RSA PRIVATE KEY-----\n');
    await click(submit());
    expect(document.body.textContent).toContain('script.secretBlockedLine');
    expect(document.body.textContent).toContain('script.secretBlockedHint');
    expect(document.body.querySelector('input[type="checkbox"]:not([aria-label])')).toBeNull();
    await click(submit());
    expect(writes.every((w) => w.init.body.acknowledge_secret_warning === undefined)).toBe(true);
  });

  it('blocking tier on a parameter field names the pointer', async () => {
    writeImpl = () => { throw problem(422, 'script_contains_secret', { tier: 'blocking', pointer: '/parameters/0/default', kind: 'webkit_token' }); };
    await open(null);
    await fillCreate();
    await click(submit());
    expect(document.body.textContent).toContain('script.secretBlockedPointer');
    // The finding belongs to the parameter drafts: changing them clears it.
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent === 'script.param.add')!);
    expect(document.body.textContent).not.toContain('script.secretBlockedPointer');
  });
});

describe('field errors from the server', () => {
  it('shows a hidden-character refusal with its line number and the offending line', async () => {
    writeImpl = () => { throw problem(422, 'validation_failed', { errors: [{ pointer: '/content', code: 'invalid_format', message: 'Line 2 contains a control character, which can hide code from a reviewer' }] }); };
    await open(null);
    await fillCreate('ok\nbad line\n');
    await click(submit());
    expect(document.body.textContent).toContain('script.hiddenCharacter');
    expect(document.body.textContent).toContain('script.hiddenCharacterAction');
    expect(document.body.textContent).toContain('script.lineExcerpt');
    expect(document.body.querySelector('[data-space-marker="U+00A0"]')).not.toBeNull();
  });

  it('marks control and format characters of the offending line, not only spaces', async () => {
    writeImpl = () => { throw problem(422, 'validation_failed', { errors: [{ pointer: '/content', code: 'invalid_format', message: 'Line 1 contains an invisible or bidirectional formatting character, which can hide code from a reviewer' }] }); };
    await open(null);
    await fillCreate('a\u202Eb\u200Bc\n');
    await click(submit());
    const marks = [...document.body.querySelectorAll('[data-hidden-char="true"]')].map((e) => e.textContent);
    expect(marks).toEqual(['U+202E', 'U+200B']);
  });

  it('puts a parameter error on its own parameter', async () => {
    writeImpl = () => { throw problem(422, 'validation_failed', { errors: [{ pointer: '/parameters/0/pattern', code: 'invalid_format', message: 'bad regexp' }] }); };
    await open(null);
    await fillCreate();
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent === 'script.param.add')!);
    await typeInto(q('[aria-label="script.param.nameOf"]'), 'p');
    await click(submit());
    const alerts = [...document.body.querySelectorAll('fieldset [role="alert"]')].map((e) => e.textContent);
    expect(alerts.length).toBe(1);
  });

  it.each([
    [409, 'script_version_unchanged', 'cronhub:errors.scriptUnchanged'],
    [409, 'script_archived', 'cronhub:errors.scriptArchived'],
    [409, 'script_quota_exceeded', 'cronhub:errors.scriptQuota'],
  ])('maps %i %s to its own message', async (status, code, text) => {
    writeImpl = () => { throw problem(status, code); };
    await open(null);
    await fillCreate();
    await click(submit());
    expect(document.body.textContent).toContain(text);
  });
});

describe('ScriptEditorDialog add version', () => {
  it('starts from the latest version (source, interpreter, contract) and sends If-Match with the script version', async () => {
    await open('s1');
    expect(field('content').value).toBe('echo old\n');
    expect(field('interpreter').value).toBe('sh');
    expect(q('[aria-label="script.param.nameOf"]').value).toBe('mode');
    expect(document.body.querySelector('[name="slug"]')).toBeNull();
    await typeInto(field('content'), 'echo new\n');
    await typeInto(field('reason'), 'update');
    await click(submit());
    expect(writes).toHaveLength(1);
    expect(writes[0]!.path).toBe('/cronhub/scripts/s1/versions');
    expect(writes[0]!.init.ifMatch).toBe('"v3"');
    expect(writes[0]!.init.body).toMatchObject({ interpreter: 'sh', content: 'echo new\n', reason: 'update', parameters: [{ name: 'mode', type: 'enum', values: ['a', 'b'], default: 'a', manual: true }] });
  });

  it('412: keeps the typed text although the script row changes underneath, and does not apply the other version over it', async () => {
    writeImpl = () => { throw problem(412, 'etag_mismatch'); };
    await open('s1');
    await typeInto(field('content'), 'echo mine\n');
    await typeInto(field('reason'), 'update');
    // Somebody adds version 3 before the user saves.
    row = { ...script, version: 4, latest_version_number: 3, latest_sha256: 'cd'.repeat(32) };
    await click(submit());
    await flush();
    await flush();
    expect(field('content').value).toBe('echo mine\n');
    expect(field('reason').value).toBe('update');
    expect(document.body.querySelectorAll('[role="dialog"]').length).toBeGreaterThan(1);
  });

  it('412: after the comparison the resubmit carries the new If-Match and succeeds, still with the typed text', async () => {
    let first = true;
    writeImpl = () => {
      if (first) { first = false; throw problem(412, 'etag_mismatch'); }
      return { data: { id: 's1', version: 5 } };
    };
    await open('s1');
    await typeInto(field('content'), 'echo mine\n');
    await typeInto(field('reason'), 'update');
    row = { ...script, version: 4, latest_version_number: 3, latest_sha256: 'cd'.repeat(32) };
    await click(submit());
    await flush();
    await flush();
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent?.includes('errors.reloadLatest'))!);
    await flush();
    await click(submit());
    expect(writes).toHaveLength(2);
    expect(writes[0]!.init.ifMatch).toBe('"v3"');
    expect(writes[1]!.init.ifMatch).toBe('"v4"');
    expect(writes[1]!.init.body.content).toBe('echo mine\n');
    expect(writes[1]!.init.idempotencyKey).not.toBe(writes[0]!.init.idempotencyKey);
  });

  it('does not overwrite typing that started before the latest version arrived', async () => {
    let release!: () => void;
    const gate = new Promise<void>((r) => { release = r; });
    requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
      if (init.method === 'GET' && path === '/cronhub/scripts/s1') return { data: row };
      if (init.method === 'GET' && path === '/cronhub/scripts/s1/versions/2') { await gate; return { data: latestVersion }; }
      return { data: {} };
    });
    await mount(<ScriptEditorDialog open scriptId="s1" onClose={() => undefined} />);
    await flush();
    await typeInto(field('content'), 'echo typed first\n');
    release();
    await flush();
    await flush();
    expect(field('content').value).toBe('echo typed first\n');
  });

  it('reopening on the same script shows the latest source again, and after another version landed the new one with its parameters and If-Match', async () => {
    const { act } = await import('../testing/harness');
    const { QueryClientProvider } = await import('@tanstack/react-query');
    const m = await mount(<ScriptEditorDialog open scriptId="s1" onClose={() => undefined} />);
    await flush();
    await flush();
    expect(field('content').value).toBe('echo old\n');
    const render = async (isOpen: boolean) => {
      await act(async () => { m.root.render(<QueryClientProvider client={m.client}><ScriptEditorDialog open={isOpen} scriptId="s1" onClose={() => undefined} /></QueryClientProvider>); });
      await flush();
      await flush();
    };
    await render(false);
    expect(document.body.querySelector('[name="content"]')).toBeNull();
    await render(true);
    expect(field('content').value).toBe('echo old\n');
    expect(q('[aria-label="script.param.nameOf"]').value).toBe('mode');
    await render(false);
    // Someone adds version 3 (different source and contract) while the dialog is closed.
    row = { ...script, version: 4, latest_version_number: 3, latest_sha256: 'cd'.repeat(32) };
    requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
      if (init.method === 'GET' && path === '/cronhub/scripts/s1') return { data: row };
      if (init.method === 'GET' && path === '/cronhub/scripts/s1/versions/3') return { data: { ...latestVersion, version_number: 3, content: 'echo theirs\n', parameters: [] } };
      writes.push({ path, init: init as never });
      return { data: { id: 's1', version: 5 } };
    });
    await render(true);
    expect(field('content').value).toBe('echo theirs\n');
    expect(document.body.querySelector('[aria-label="script.param.nameOf"]')).toBeNull();
    await typeInto(field('reason'), 'on top of 3');
    await click(submit());
    expect(writes[0]!.init.ifMatch).toBe('"v4"');
    expect(writes[0]!.init.body).toMatchObject({ content: 'echo theirs\n', parameters: [] });
  });

  it('blocks submit and says so when the latest version cannot be loaded', async () => {
    requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
      if (init.method === 'GET' && path === '/cronhub/scripts/s1') return { data: row };
      if (init.method === 'GET') throw problem(500, 'internal');
      writes.push({ path, init: init as never });
      return { data: {} };
    });
    await open('s1');
    await flush();
    expect(document.body.textContent).toContain('script.loadFailed');
    expect(submit().disabled).toBe(true);
  });
});
