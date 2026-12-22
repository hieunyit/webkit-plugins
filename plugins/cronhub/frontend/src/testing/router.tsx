/// <reference types="vitest/globals" />
// Test helper: mount a component under a real in-memory TanStack router so the shell's useUrlState/useUrlPagination run
// unmocked (filters and page_token are asserted through the router's location). Imported by tests only.
import type { ReactNode } from 'react';
import { RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router';
import { act, mount, type Mounted } from './harness';

export interface MountedRoute extends Mounted {
  /** Current query string of the router location, parsed (page_token, q, ...). */
  search: () => Record<string, unknown>;
  pathname: () => string;
}

/** Wildcard routes so any path (list tabs, detail pages) renders `ui`. */
export async function mountAt(ui: ReactNode, url: string): Promise<MountedRoute> {
  const root = createRootRoute({ component: () => <>{ui}</> });
  const splat = createRoute({ getParentRoute: () => root, path: '$', component: () => null });
  const history = createMemoryHistory({ initialEntries: [url] });
  const router = createRouter({ routeTree: root.addChildren([splat]), history });
  await router.load();
  const mounted = await mount(<RouterProvider router={router} />);
  return {
    ...mounted,
    search: () => router.state.location.search as Record<string, unknown>,
    pathname: () => router.state.location.pathname,
  };
}

export async function settle(times = 6): Promise<void> {
  for (let i = 0; i < times; i += 1) await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
}
