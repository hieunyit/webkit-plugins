import { defineModule } from '@hieunyit/webkit-core';

export { CronHub } from './CronHub';
export { DiscoveryDenied } from './model';
export type { Discovery, DiscoveryReader, Execution, HistoryRevision, Job, OperationsDemo, Preview, RevisionSpec, RevisionWorkspaceData, Runner, Schedule } from './model';

export default defineModule({
  id: 'cronhub',
  routes: [
    {
      path: '/cronhub/jobs',
      page: () => import('./host/CronHubStatusPage'),
      permission: 'cronhub:read',
    },
  ],
  nav: [
    {
      section: 'main',
      label: 'nav.cronhub',
      icon: 'server',
      to: '/cronhub/jobs',
      permission: 'cronhub:read',
      order: 80,
    },
  ],
  i18n: {
    vi: () => import('./locales/vi.json'),
    en: () => import('./locales/en.json'),
  },
});
