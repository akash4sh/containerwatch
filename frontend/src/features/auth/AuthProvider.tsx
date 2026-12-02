import { useCallback, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { isUnauthorized } from '../../lib/api';
import { authApi } from './api';
import type { Credentials } from './api';
import { AuthContext } from './useAuth';
import type { AuthState } from './useAuth';

export function AuthProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<AuthState>({ status: 'checking' });
  const request = useRef<AbortController | null>(null);
  const mutating = useRef(false);
  const hadSession = useRef(false);

  const begin = useCallback(() => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    return controller.signal;
  }, []);

  const refresh = useCallback(async () => {
    if (mutating.current) return;
    const signal = begin();
    try {
      const user = await authApi.currentUser(signal);
      if (signal.aborted) return;
      hadSession.current = true;
      setState({ status: 'authenticated', user });
    } catch (error) {
      if (signal.aborted) return;
      if (isUnauthorized(error)) {
        const expired = hadSession.current;
        hadSession.current = false;
        setState((previous) =>
          previous.status === 'anonymous' && previous.expired
            ? previous
            : { status: 'anonymous', expired },
        );
      } else {
        setState({ status: 'unavailable', error });
      }
    }
  }, [begin]);

  useEffect(() => {
    void refresh();
    return () => request.current?.abort();
  }, [refresh]);

  const authenticated = state.status === 'authenticated';
  useEffect(() => {
    if (!authenticated) return;
    function recheck() {
      if (document.visibilityState !== 'hidden') void refresh();
    }
    const interval = window.setInterval(recheck, 60_000);
    window.addEventListener('focus', recheck);
    return () => {
      window.clearInterval(interval);
      window.removeEventListener('focus', recheck);
    };
  }, [authenticated, refresh]);

  async function signIn(credentials: Credentials) {
    mutating.current = true;
    const signal = begin();
    try {
      const user = await authApi.login(credentials, signal);
      if (signal.aborted) return;
      hadSession.current = true;
      setState({ status: 'authenticated', user });
    } finally {
      mutating.current = false;
    }
  }

  async function signOut() {
    mutating.current = true;
    const signal = begin();
    let expired = false;
    try {
      await authApi.logout(signal);
    } catch (error) {
      if (signal.aborted) return;
      if (!isUnauthorized(error)) throw error;
      expired = true;
    } finally {
      mutating.current = false;
    }
    if (signal.aborted) return;
    hadSession.current = false;
    setState({ status: 'anonymous', expired });
  }

  return (
    <AuthContext.Provider value={{ state, refresh, signIn, signOut }}>
      {children}
    </AuthContext.Provider>
  );
}
