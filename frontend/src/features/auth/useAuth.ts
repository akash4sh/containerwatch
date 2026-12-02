import { createContext, useContext } from 'react';
import type { Credentials, User } from './api';

export type AuthState =
  | { status: 'checking' }
  | { status: 'anonymous'; expired: boolean }
  | { status: 'authenticated'; user: User }
  | { status: 'unavailable'; error: unknown };

type AuthContextValue = {
  state: AuthState;
  refresh: () => Promise<void>;
  signIn: (credentials: Credentials) => Promise<void>;
  signOut: () => Promise<void>;
};

export const AuthContext = createContext<AuthContextValue | null>(null);

export function useAuth() {
  const auth = useContext(AuthContext);
  if (!auth) throw new Error('useAuth requires AuthProvider');
  return auth;
}
