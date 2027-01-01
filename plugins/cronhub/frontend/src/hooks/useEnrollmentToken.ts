import { useCallback, useEffect, useState } from 'react';
import { useAuth } from '@hieunyit/webkit-core';

/** What the install command needs besides the token: the runner, its environment, the token expiry and the flow. */
export interface EnrollmentContext {
  runnerId: string;
  env: string;
  expiresAt?: string;
  /** True when the dialog came from Re-enroll (the command then carries --reenroll). */
  reenroll: boolean;
}

/** The token lifetime the server applies (design section 2.2). The countdown runs from the reply's arrival, not from the browser clock's view of `expires_at`. */
export const ENROLLMENT_TOKEN_TTL_MS = 10 * 60_000;

/**
 * Holds a one-time enrollment token in component state only: never in the URL, web storage, a query/mutation cache
 * or a log. It is dropped when the dialog closes, when the workspace changes and when the component unmounts.
 *
 * `show('')` means the server replayed a stored response without the token (it is never replayed): the dialog then
 * says the token was already shown once instead of opening with an empty value.
 */
export function useEnrollmentToken() {
  const { scope } = useAuth();
  const [token, setToken] = useState('');
  const [replayed, setReplayed] = useState(false);
  const [context, setContext] = useState<EnrollmentContext | undefined>();
  const clear = useCallback(() => {
    setToken('');
    setReplayed(false);
    setContext(undefined);
  }, []);
  const show = useCallback((value: string, ctx?: EnrollmentContext) => {
    setToken(value);
    setReplayed(value === '');
    setContext(value === '' || !ctx ? undefined : ctx);
  }, []);
  useEffect(() => {
    setToken('');
    setReplayed(false);
    setContext(undefined);
  }, [scope]);
  return { token, replayed, context, show, clear };
}
