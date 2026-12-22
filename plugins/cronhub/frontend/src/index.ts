import { defineModule } from '@hieunyit/webkit-core';

export default defineModule({
  id: 'cronhub',
  routes: [
    {
      path: '/cronhub',
      page: () => import('./host/CronHubStatusPage'),
      permission: 'cronhub:read',
    },
    {
      path: '/cronhub/jobs',
      page: () => import('./host/CronHubStatusPage'),
      permission: 'cronhub:read',
    },
    ...(['runners', 'runs', 'settings'] as const).map((name) => ({
      path: `/cronhub/${name}`,
      page: () => import('./host/CronHubStatusPage'),
      permission: 'cronhub:read',
    })),
  ],
  nav: [
    {
      section: 'main',
      label: 'nav.cronhub',
      icon: 'server',
      to: '/cronhub',
      permission: 'cronhub:read',
      order: 80,
    },
  ],
  i18n: {
    vi: () => import('../i18n/vi.json'),
    en: () => import('../i18n/en.json'),
  },
});
