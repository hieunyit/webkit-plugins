import { useEffect } from 'react';
import { TAB_PATHS, useCronHubNavigate } from '../lib/nav';

/** Legacy /cronhub/runs and bare /cronhub: keep old links and bookmarks working. */
export function Redirect({ to }: { to: string }) {
  const go = useCronHubNavigate();
  useEffect(() => go(to, { replace: true }), [go, to]);
  return null;
}

export default function RunsRedirect() {
  return <Redirect to={TAB_PATHS.executions} />;
}
