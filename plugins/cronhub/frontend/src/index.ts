import { defineModule } from '@hieunyit/webkit-core';

// Routes use the shell router's `$param` syntax. Every page is lazy so the plugin adds nothing to the startup bundle.
const read = { permission: 'cronhub:read' } as const;

export default defineModule({
  id: 'cronhub',
  routes: [
    { path: '/cronhub', page: () => import('./pages/RootRedirect'), ...read },
    { path: '/cronhub/dashboard', page: () => import('./pages/DashboardPage'), ...read },
    { path: '/cronhub/jobs', page: () => import('./pages/JobsPage'), ...read },
    { path: '/cronhub/jobs/$jobId', page: () => import('./pages/JobDetailPage'), ...read },
    { path: '/cronhub/executions', page: () => import('./pages/ExecutionsPage'), ...read },
    { path: '/cronhub/executions/$executionId', page: () => import('./pages/ExecutionDetailPage'), ...read },
    { path: '/cronhub/runners', page: () => import('./pages/RunnersPage'), ...read },
    { path: '/cronhub/settings', page: () => import('./pages/SettingsPage'), ...read },
    // Legacy URL from the single-page layout.
    { path: '/cronhub/runs', page: () => import('./pages/RunsRedirect'), ...read },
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
