import { api } from '../../lib/api';

export type Role = 'admin' | 'operator' | 'viewer';
export type User = {
  id: string;
  email: string;
  display_name: string;
  role: Role;
};
export type Credentials = { email: string; password: string };

function user(value: unknown): User {
  if (
    typeof value !== 'object' ||
    value === null ||
    !('id' in value) ||
    typeof value.id !== 'string' ||
    !('email' in value) ||
    typeof value.email !== 'string' ||
    !('display_name' in value) ||
    typeof value.display_name !== 'string' ||
    !('role' in value) ||
    (value.role !== 'admin' &&
      value.role !== 'operator' &&
      value.role !== 'viewer')
  ) {
    throw new Error('Invalid user');
  }
  return {
    id: value.id,
    email: value.email,
    display_name: value.display_name,
    role: value.role,
  };
}

export const authApi = {
  currentUser: (signal?: AbortSignal) => api('/auth/me', user, { signal }),
  login: (credentials: Credentials, signal?: AbortSignal) =>
    api('/auth/login', user, { method: 'POST', body: credentials, signal }),
  logout: (signal?: AbortSignal) =>
    api(
      '/auth/logout',
      (value) => {
        if (value !== undefined) throw new Error('Expected an empty response');
      },
      { method: 'POST', signal },
    ),
};
