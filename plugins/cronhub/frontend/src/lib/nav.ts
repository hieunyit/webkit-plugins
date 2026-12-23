import { useCallback } from 'react';
import { useCanGoBack, useLocation, useNavigate, useParams, useRouter, useSearch } from '@tanstack/react-router';

export const TAB_IDS = ['dashboard', 'incidents', 'jobs', 'scripts', 'executions', 'calendar', 'runners', 'settings'] as const;
export type TabId = (typeof TAB_IDS)[number];

export const TAB_PATHS: Record<TabId, string> = {
  dashboard: '/cronhub/dashboard',
  incidents: '/cronhub/incidents',
  jobs: '/cronhub/jobs',
  scripts: '/cronhub/scripts',
  executions: '/cronhub/executions',
  calendar: '/cronhub/calendar',
  runners: '/cronhub/runners',
  settings: '/cronhub/settings',
};

export const jobPath = (jobId: string) => `/cronhub/jobs/${encodeURIComponent(jobId)}`;
export const scriptPath = (scriptId: string) => `/cronhub/scripts/${encodeURIComponent(scriptId)}`;
export const executionPath = (executionId: string) => `/cronhub/executions/${encodeURIComponent(executionId)}`;

/**
 * Navigation inside the plugin. Only plugin-owned paths are ever passed, never external URLs.
 * The selected workspace lives in the `?scope=` URL parameter (the shell syncs it both ways), so it is carried over:
 * without it every tab or row navigation would drop the workspace and the user would have to pick it again.
 * `search` adds list filters of the target page (the Home counters open the matching list).
 */
export function useCronHubNavigate() {
  const navigate = useNavigate();
  const raw = (useSearch({ strict: false }) as { scope?: unknown }).scope;
  const scope = typeof raw === 'string' && raw !== '' ? raw : undefined;
  return useCallback(
    (to: string, options?: { replace?: boolean; search?: Record<string, string> }) =>
      void navigate({ to, replace: options?.replace, search: { ...options?.search, ...(scope ? { scope } : {}) } as never }),
    [navigate, scope],
  );
}

export function useRouteParam(name: 'jobId' | 'executionId' | 'scriptId'): string {
  const params = useParams({ strict: false }) as Record<string, string | undefined>;
  return params[name] ?? '';
}

export function useCurrentPath(): string {
  return useLocation().pathname;
}

/**
 * Back button for detail pages: returns to the previous entry (the list with its filters and search in the URL)
 * when the user came from inside the app, otherwise to the list's default URL.
 */
export function useBackToList(fallback: string) {
  const router = useRouter();
  const canGoBack = useCanGoBack();
  const go = useCronHubNavigate();
  return useCallback(() => (canGoBack ? router.history.back() : go(fallback)), [canGoBack, router, go, fallback]);
}
