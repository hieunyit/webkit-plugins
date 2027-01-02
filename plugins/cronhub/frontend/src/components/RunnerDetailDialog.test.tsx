/// <reference types="vitest/globals" />
import type { CatalogItem, Runner } from '../api/client';
import { click } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import { RunnerDetailDialog } from './RunnerDetailDialog';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
}));

const USER = '3f2c1d4e-8a7b-4c6d-9e0f-1a2b3c4d5e6f';
const A = 'a'.repeat(64);
const B = `b${'a'.repeat(63)}`;
const entry = (runner_id: string, task_id: string, sha256?: string): CatalogItem => ({
  runner_id, task_id, task_version: '1', policy_id: 'std', policy_version: '1', root: false, ...(sha256 ? { sha256 } : {}),
});
let items: CatalogItem[] = [];
beforeEach(() => {
  items = [];
  requestRaw.mockReset();
  requestRaw.mockImplementation(async (path: string) => (path === '/cronhub/catalog' ? { data: { items } } : { data: { items: [] } }));
});

const runner = (capabilities: string[], enrolledBy: string | null = null, enrolledByName: string | null = null): Runner => ({
  id: 'r1', scope_id: 's', env: 'dev', name: 'alpha', last_seen_at: null, version: 1, enrolled_by: enrolledBy, enrolled_by_name: enrolledByName, revoked_at: null, disabled_at: null, enabled: true, capabilities, profile: {},
});
const open = async (capabilities: string[], enrolledBy: string | null = null, enrolledByName: string | null = null) => {
  document.body.replaceChildren();
  await mountAt(<RunnerDetailDialog runner={runner(capabilities, enrolledBy, enrolledByName)} onClose={() => {}} />, '/cronhub/runners');
  await settle();
};
const model = () => document.body.querySelector('[data-testid="runner-catalog-model"]')!.textContent;
const chips = () => [...document.body.querySelectorAll('[data-testid="runner-capabilities"] li')].map((li) => li.textContent);

// Tests run without catalogs, so t() returns the key; the en/vi strings are covered by check:i18n.
describe('RunnerDetailDialog', () => {
  it.each([
    [['catalog_launcher/1', 'task_launcher/1'], 'runner.catalogModel.launcher'],
    [['catalog_launcher/1'], 'runner.catalogModel.launcher_unavailable'],
    [['task_launcher/1'], 'runner.catalogModel.in_process_launcher'],
    [['slots/1'], 'runner.catalogModel.in_process'],
  ])('shows the catalog model of %j', async (caps, text) => {
    await open(caps);
    expect(model()).toBe(text);
  });

  const registeredBy = () => document.body.querySelector('[data-testid="runner-registered-by"]')!;
  const copyButtons = (el: Element) => [...el.querySelectorAll('button')].map((b) => b.getAttribute('aria-label'));

  it('shows the name of who registered the runner, never their id', async () => {
    await open([], USER, 'Alice Admin');
    expect(registeredBy().textContent).toBe('Alice Admin');
    expect(copyButtons(registeredBy())).toEqual([]);
  });

  it('without a name says the user is unknown and keeps the id behind a Copy ID button', async () => {
    await open([], USER);
    expect(registeredBy().textContent).toBe('common.unknownUsercommon.copyId'); // the id itself is not in the text
    expect(registeredBy().textContent).not.toContain(USER);
    expect(copyButtons(registeredBy())).toEqual([`common.copyId ${USER}`]);
  });

  it('reads System for the nil id and not recorded when nobody is recorded', async () => {
    await open([], '00000000-0000-0000-0000-000000000000');
    expect(registeredBy().textContent).toBe('common.system');
    await open([]);
    expect(registeredBy().textContent).toBe('runner.registeredByUnknown');
  });

  it('keeps the runner id out of sight behind a Copy ID button', async () => {
    await open([]);
    const id = document.body.querySelector('[data-testid="runner-id"]')!;
    expect(id.textContent).toBe('common.copyId'); // label only: no id text
    expect(copyButtons(id)).toEqual(['common.copyId r1']);
  });

  it('labels known capabilities and keeps the raw name of unknown ones', async () => {
    await open(['managed_script/1', 'slots/1', 'memory_max/1', 'future_thing/2']);
    expect(chips()).toEqual(['runner.capability.managed_script', 'runner.capability.slots', 'runner.capability.memory_max', 'future_thing/2']);
  });

  it('lists a repeated capability once', async () => {
    await open(['slots/1', 'slots/1']);
    expect(chips()).toEqual(['runner.capability.slots']);
  });

  it('says so when no capabilities are reported', async () => {
    await open([]);
    expect(document.body.querySelector('[data-testid="runner-capabilities"]')).toBeNull();
    expect(document.body.textContent).toContain('runner.noCapabilities');
  });

  describe('catalog entries and executable digests', () => {
    const entries = () => [...document.body.querySelectorAll('[data-testid="runner-catalog-entry"]')];
    const drift = (el: Element) => el.querySelector('[data-testid="catalog-drift"]');

    it('shows the first 12 characters with the full value as title and the reported-by-runner label', async () => {
      items = [entry('r1', 'backup', A), entry('r2', 'other', B)];
      await open([]);
      expect(entries()).toHaveLength(1);
      const code = entries()[0]!.querySelector('code')!;
      expect(code.textContent).toBe('a'.repeat(12));
      expect(code.getAttribute('title')).toBe(A);
      expect(entries()[0]!.textContent).toContain('catalog.digestLabel');
      expect(document.body.textContent).not.toContain(A);
    });

    it('omits the digest, its label and the copy button for an entry without one', async () => {
      items = [entry('r1', 'backup')];
      await open([]);
      expect(entries()).toHaveLength(1);
      expect(entries()[0]!.querySelector('code')).toBeNull();
      expect(entries()[0]!.textContent).not.toContain('catalog.digestLabel');
      expect(entries()[0]!.querySelector('button')).toBeNull();
      expect(drift(entries()[0]!)).toBeNull();
    });

    it('copies the full digest', async () => {
      const writeText = vi.fn(async () => undefined);
      vi.stubGlobal('navigator', { clipboard: { writeText } });
      items = [entry('r1', 'backup', A)];
      await open([]);
      await click(entries()[0]!.querySelector('button')!);
      expect(writeText).toHaveBeenCalledWith(A);
      vi.unstubAllGlobals();
    });

    it('marks an entry whose digest differs from another runner for the same task version', async () => {
      items = [entry('r1', 'backup', A), entry('r2', 'backup', B), entry('r1', 'other', A), entry('r2', 'other', A)];
      await open([]);
      expect(entries()).toHaveLength(2);
      expect(drift(entries()[0]!)?.textContent).toBe('catalog.drift');
      expect(drift(entries()[0]!)?.getAttribute('title')).toBe('catalog.driftHint');
      expect(drift(entries()[1]!)).toBeNull();
    });

    it('does not flag two policies of one task version that point at different executables', async () => {
      items = [{ ...entry('r1', 'backup', A), policy_id: 'fast' }, { ...entry('r1', 'backup', B), policy_id: 'slow' }, { ...entry('r2', 'backup', A), policy_id: 'fast' }];
      await open([]);
      expect(entries()).toHaveLength(2);
      for (const e of entries()) expect(drift(e)).toBeNull();
    });

    it('labels the copy button with the entry through interpolation', async () => {
      items = [entry('r1', 'backup', A)];
      await open([]);
      expect(entries()[0]!.querySelector('button')!.getAttribute('aria-label')).toBe('catalog.copyDigestOf');
    });

    it('does not flag a runner that reports no digest against one that does', async () => {
      items = [entry('r1', 'backup', A), entry('r2', 'backup')];
      await open([]);
      expect(drift(entries()[0]!)).toBeNull();
    });

    it('renders a hostile value as text, never as markup', async () => {
      const hostile = '<img src=x onerror=alert(1)>';
      items = [entry('r1', 'backup', hostile)];
      await open([]);
      expect(document.body.querySelector('img')).toBeNull();
      expect(entries()[0]!.querySelector('code')!.textContent).toBe(hostile.slice(0, 12));
      expect(entries()[0]!.querySelector('code')!.getAttribute('title')).toBe(hostile);
    });

    it('says so when the runner advertises no entries', async () => {
      await open([]);
      expect(document.body.textContent).toContain('catalog.noEntries');
    });
  });
});
