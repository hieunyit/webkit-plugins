import { useCallback, useEffect, useState } from 'react';
import { useAuth } from '@hieunyit/webkit-core';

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
  const clear = useCallback(() => {
    setToken('');
    setReplayed(false);
  }, []);
  const show = useCallback((value: string) => {
    setToken(value);
    setReplayed(value === '');
  }, []);
  useEffect(() => {
    setToken('');
    setReplayed(false);
  }, [scope]);
  return { token, replayed, show, clear };
}
