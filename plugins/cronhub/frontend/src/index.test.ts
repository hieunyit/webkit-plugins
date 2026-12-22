/// <reference types="vitest/globals" />
import mod from './index';

describe('cronhub module routes', () => {
  const paths = mod.routes.map((r) => r.path);

  it('exposes the hub tabs, both detail pages and the legacy URL', () => {
    expect(paths).toEqual(expect.arrayContaining([
      '/cronhub', '/cronhub/dashboard', '/cronhub/jobs', '/cronhub/jobs/$jobId',
      '/cronhub/executions', '/cronhub/executions/$executionId', '/cronhub/runners', '/cronhub/settings', '/cronhub/runs',
    ]));
  });

  it('requires cronhub:read on every route', () => {
    for (const route of mod.routes) expect(route.permission).toBe('cronhub:read');
  });

  it('keeps pages lazy', () => {
    for (const route of mod.routes) expect(typeof route.page).toBe('function');
  });
});
