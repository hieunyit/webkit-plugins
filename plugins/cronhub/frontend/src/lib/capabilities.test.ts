/// <reference types="vitest/globals" />
import { catalogModel, launcherUnavailable } from './capabilities';

const caps = (...c: string[]) => ({ capabilities: c });

describe('catalogModel (ADR runner-privilege 2.5)', () => {
  it('catalog_launcher + task_launcher is the healthy launcher model', () => {
    expect(catalogModel(caps('catalog_launcher/1', 'task_launcher/1', 'slots/1'))).toBe('launcher');
    expect(launcherUnavailable(caps('catalog_launcher/1', 'task_launcher/1'))).toBe(false);
  });
  it('catalog_launcher alone is the launcher model with the launcher unavailable', () => {
    expect(catalogModel(caps('catalog_launcher/1'))).toBe('launcher_unavailable');
    expect(launcherUnavailable(caps('catalog_launcher/1'))).toBe(true);
  });
  it('task_launcher alone is the in-process catalog with a launcher for scripts and root', () => {
    expect(catalogModel(caps('task_launcher/1'))).toBe('in_process_launcher');
    expect(launcherUnavailable(caps('task_launcher/1'))).toBe(false);
  });
  it('neither is in-process, also for an old runner without the field', () => {
    expect(catalogModel(caps('managed_script/1'))).toBe('in_process');
    expect(catalogModel(caps())).toBe('in_process');
    expect(catalogModel({} as { capabilities: string[] })).toBe('in_process');
  });
});
