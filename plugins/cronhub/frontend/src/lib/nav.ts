import { useCallback } from 'react';
import { useCanGoBack, useLocation, useNavigate, useParams, useRouter } from '@tanstack/react-router';

export const TAB_IDS = ['dashboard', 'jobs', 'executions', 'runners', 'settings'] as const;
export type TabId = (typeof TAB_IDS)[number];

export const TAB_PATHS: Record<TabId, string> = {
  dashboard: '/cronhub/dashboard',
  jobs: '/cronhub/jobs',
  executions: '/cronhub/executions',
  runners: '/cronhub/runners',
  settings: '/cronhub/settings',
};

export const jobPath = (jobId: string) => `/cronhub/jobs/${encodeURIComponent(jobId)}`;
export const executionPath = (executionId: string) => `/cronhub/executions/${encodeURIComponent(executionId)}`;

/** Navigation inside the plugin. Only plugin-owned paths are ever passed, never external URLs. */
export function useCronHubNavigate() {
  const navigate = useNavigate();
  return useCallback((to: string, options?: { replace?: boolean }) => void navigate({ to, replace: options?.replace }), [navigate]);
}

export function useRouteParam(name: 'jobId' | 'executionId'): string {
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
