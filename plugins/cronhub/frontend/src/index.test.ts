/// <reference types="vitest/globals" />
import mod from './index';

describe('cronhub module routes', () => {
  const paths = mod.routes.map((r) => r.path);

  it('exposes the hub tabs, both detail pages and the legacy URL', () => {
    expect(paths).toEqual(expect.arrayContaining([
      '/cronhub', '/cronhub/dashboard', '/cronhub/jobs', '/cronhub/jobs/$jobId', '/cronhub/scripts', '/cronhub/scripts/$scriptId',
      '/cronhub/executions', '/cronhub/executions/$executionId', '/cronhub/calendar', '/cronhub/runners', '/cronhub/settings', '/cronhub/runs',
    ]));
  });

  it('opens routes and the menu entry to every signed-in user: access is decided per workspace by the page', () => {
    // A workspace-bound role has no system-wide cronhub:read, so a route/menu permission would hide CronHub from it.
    for (const route of mod.routes) {
      expect(route.public).toBe(true);
      expect(route.permission).toBeUndefined();
    }
    for (const item of mod.nav) {
      expect(item.public).toBe(true);
      expect(item.permission).toBeUndefined();
    }
  });

  it('keeps pages lazy', () => {
    for (const route of mod.routes) expect(typeof route.page).toBe('function');
  });
});
