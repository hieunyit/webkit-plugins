import { useCallback, useEffect, useState } from 'react';
import { useAuth } from '@hieunyit/webkit-core';

/**
 * Holds a one-time enrollment token in component state only: never in the URL, web storage, a query/mutation cache
 * or a log. It is dropped when the dialog closes, when the workspace changes and when the component unmounts.
 */
export function useEnrollmentToken() {
  const { scope } = useAuth();
  const [token, setToken] = useState('');
  const clear = useCallback(() => setToken(''), []);
  useEffect(() => {
    setToken('');
  }, [scope]);
  return { token, show: setToken, clear };
}
