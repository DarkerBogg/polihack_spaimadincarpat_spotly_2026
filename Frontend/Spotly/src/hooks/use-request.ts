import { useCallback, useEffect, useState } from 'react';
import { type ApiError, toApiError } from '../lib/api';

type RequestState<T> = {
  data: T | undefined;
  error: ApiError | undefined;
  loading: boolean;
};

// Runs an API call when the screen mounts and whenever deps change. The
// previous data stays visible while a reload is in flight.
export function useRequest<T>(load: () => Promise<T>, deps: readonly unknown[]) {
  const [state, setState] = useState<RequestState<T>>({ data: undefined, error: undefined, loading: true });
  const [nonce, setNonce] = useState(0);

  useEffect(() => {
    let active = true;
    setState((current) => ({ ...current, error: undefined, loading: true }));
    load().then(
      (data) => active && setState({ data, error: undefined, loading: false }),
      (error) => active && setState((current) => ({ ...current, error: toApiError(error), loading: false }))
    );
    return () => {
      active = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, nonce]);

  const reload = useCallback(() => setNonce((n) => n + 1), []);
  return { ...state, reload };
}
