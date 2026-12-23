import { defineModule } from '@hieunyit/webkit-core';

// Routes use the shell router's `$param` syntax. Every page is lazy so the plugin adds nothing to the startup bundle.
// Routes and the menu entry are `public` (every signed-in user): CronHub roles are bound to a workspace, and core can
// only answer `cronhub:read` for a workspace once one is selected, so a route or menu check without a workspace would
// hide CronHub from exactly the users the plugin is for. Access is decided per workspace by the page (CronHubShell) and
// enforced by the API.
const read = { public: true } as const;

export default defineModule({
  id: 'cronhub',
  routes: [
    { path: '/cronhub', page: () => import('./pages/RootRedirect'), ...read },
    { path: '/cronhub/dashboard', page: () => import('./pages/DashboardPage'), ...read },
    { path: '/cronhub/incidents', page: () => import('./pages/IncidentsPage'), ...read },
    { path: '/cronhub/jobs', page: () => import('./pages/JobsPage'), ...read },
    { path: '/cronhub/jobs/$jobId', page: () => import('./pages/JobDetailPage'), ...read },
    { path: '/cronhub/scripts', page: () => import('./pages/ScriptsPage'), ...read },
    { path: '/cronhub/scripts/$scriptId', page: () => import('./pages/ScriptDetailPage'), ...read },
    { path: '/cronhub/executions', page: () => import('./pages/ExecutionsPage'), ...read },
    { path: '/cronhub/executions/$executionId', page: () => import('./pages/ExecutionDetailPage'), ...read },
    { path: '/cronhub/calendar', page: () => import('./pages/CalendarPage'), ...read },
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
      public: true,
      order: 80,
    },
  ],
  i18n: {
    vi: () => import('../i18n/vi.json'),
    en: () => import('../i18n/en.json'),
  },
});
