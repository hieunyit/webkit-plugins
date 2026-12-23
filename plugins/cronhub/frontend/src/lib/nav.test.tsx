/// <reference types="vitest/globals" />
import { act } from 'react';
import { mountAt, settle } from '../testing/router';
import { useCronHubNavigate } from './nav';

function Go({ to }: { to: string }) {
  const go = useCronHubNavigate();
  return <button type="button" onClick={() => go(to)}>go</button>;
}

beforeEach(() => document.body.replaceChildren());

describe('useCronHubNavigate', () => {
  it('keeps the selected workspace (?scope=) when switching tabs, so the user does not have to pick it again', async () => {
    const m = await mountAt(<Go to="/cronhub/runners" />, '/cronhub/jobs?scope=11111111-1111-4111-8111-111111111111');
    await settle();
    await act(async () => { document.body.querySelector('button')!.click(); });
    await settle();
    expect(m.pathname()).toBe('/cronhub/runners');
    expect(m.search()).toMatchObject({ scope: '11111111-1111-4111-8111-111111111111' });
  });

  it('adds no scope parameter when no workspace is selected', async () => {
    const m = await mountAt(<Go to="/cronhub/runners" />, '/cronhub/jobs');
    await settle();
    await act(async () => { document.body.querySelector('button')!.click(); });
    await settle();
    expect(m.pathname()).toBe('/cronhub/runners');
    expect(m.search()).not.toHaveProperty('scope');
  });
});
