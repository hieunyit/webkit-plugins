import { useEffect } from 'react';
import { TAB_PATHS, useCronHubNavigate } from '../lib/nav';

/** Bare /cronhub: send the user to the dashboard tab. */
export function Redirect({ to }: { to: string }) {
  const go = useCronHubNavigate();
  useEffect(() => go(to, { replace: true }), [go, to]);
  return null;
}
