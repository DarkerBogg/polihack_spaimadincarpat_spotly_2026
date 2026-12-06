import { createContext, type ReactNode, useContext, useEffect, useMemo, useState } from 'react';
import { restoreSession, subscribeSession } from '../lib/api';
import type { Session } from '../lib/session';

type AuthContextValue = {
  session: Session | null;
  // False until the saved session has been read from storage
  ready: boolean;
};

const AuthContext = createContext<AuthContextValue>({ session: null, ready: false });

// Shares the signed-in account with every screen. Sign-in and sign-out go
// through lib/api, which notifies this provider.
export function AuthProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<Session | null>(null);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    const unsubscribe = subscribeSession(setSession);
    restoreSession().finally(() => setReady(true));
    return unsubscribe;
  }, []);

  const value = useMemo(() => ({ session, ready }), [session, ready]);
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  return useContext(AuthContext);
}
