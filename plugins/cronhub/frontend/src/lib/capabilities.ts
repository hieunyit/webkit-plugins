// Execution capabilities a runner reports (Runner.capabilities) and the catalog execution model they imply
// (ADR runner-privilege 2.5 and 3.1). catalog_launcher/1 says the catalog model is "launcher"; task_launcher/1 says the
// launcher is reachable. Pure helpers: the labels live in labels.ts.
import type { Runner } from '../api/client';

export const CATALOG_LAUNCHER_CAPABILITY = 'catalog_launcher/1';
export const TASK_LAUNCHER_CAPABILITY = 'task_launcher/1';

/** The four states of the ADR 2.5 table. */
export type CatalogModel = 'launcher' | 'launcher_unavailable' | 'in_process_launcher' | 'in_process';

export function catalogModel(runner: Pick<Runner, 'capabilities'>): CatalogModel {
  const caps = runner.capabilities ?? [];
  const catalog = caps.includes(CATALOG_LAUNCHER_CAPABILITY);
  const reachable = caps.includes(TASK_LAUNCHER_CAPABILITY);
  if (catalog) return reachable ? 'launcher' : 'launcher_unavailable';
  return reachable ? 'in_process_launcher' : 'in_process';
}

/** Launcher model with no reachable launcher: catalog jobs cannot run on this machine, so the list warns. */
export const launcherUnavailable = (runner: Pick<Runner, 'capabilities'>): boolean => catalogModel(runner) === 'launcher_unavailable';
