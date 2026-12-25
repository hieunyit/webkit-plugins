/// <reference types="vitest/globals" />
import type { Runner } from '../api/client';
import { mountAt, settle } from '../testing/router';
import { RunnerDetailDialog } from './RunnerDetailDialog';

const runner = (capabilities: string[]): Runner => ({
  id: 'r1', scope_id: 's', env: 'dev', name: 'alpha', last_seen_at: null, version: 1, revoked_at: null, disabled_at: null, enabled: true, capabilities, profile: {},
});
const open = async (capabilities: string[]) => {
  document.body.replaceChildren();
  await mountAt(<RunnerDetailDialog runner={runner(capabilities)} onClose={() => {}} />, '/cronhub/runners');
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
});
