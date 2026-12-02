import { Box, Layers3, Server } from 'lucide-react';
import { useState } from 'react';
import type { FormEvent } from 'react';
import { Link, Navigate, Outlet, useLocation } from 'react-router-dom';
import { Brand } from '../../components/Brand';
import { Notice } from '../../components/ui';
import { describeError, isUnauthorized } from '../../lib/api';
import { useAuth } from './useAuth';

export function AuthLayout() {
  return (
    <div className="auth-layout">
      <main className="auth-main" id="main">
        <Brand />
        <div className="auth-content">
          <Outlet />
        </div>
      </main>
      <aside className="auth-art" aria-hidden="true">
        <div className="auth-topology">
          <span className="topology-node topology-server">
            <Server size={27} />
          </span>
          <span className="topology-node topology-center">
            <Box size={54} strokeWidth={1.35} />
          </span>
          <span className="topology-node topology-stack">
            <Layers3 size={27} />
          </span>
        </div>
      </aside>
    </div>
  );
}

export function LoginPage() {
  const { state, refresh, signIn } = useAuth();
  const location = useLocation();
  const redirect: unknown = location.state?.from;
  const destination =
    typeof redirect === 'string' &&
    redirect.startsWith('/') &&
    !/^\/[\\/]/.test(redirect)
      ? redirect
      : '/overview';
  const [pending, setPending] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<{
    email?: string;
    password?: string;
  }>({});
  const [formError, setFormError] = useState<unknown>();

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const email = String(form.get('email') ?? '').trim();
    const password = String(form.get('password') ?? '');
    const errors: typeof fieldErrors = {};
    if (!/^[^\s@]+@[^\s@]+$/.test(email) || email.length > 254) {
      errors.email = 'Enter a valid email address.';
    }
    if (!password || new TextEncoder().encode(password).length > 1024) {
      errors.password = password
        ? 'Password exceeds 1024 bytes.'
        : 'Enter your password.';
    }
    setFieldErrors(errors);
    setFormError(undefined);
    if (errors.email || errors.password || pending) {
      const field = errors.email
        ? 'email'
        : errors.password
          ? 'password'
          : undefined;
      if (field)
        event.currentTarget
          .querySelector<HTMLInputElement>(`#${field}`)
          ?.focus();
      return;
    }
    setPending(true);
    try {
      await signIn({ email, password });
    } catch (error) {
      setFormError(error);
    } finally {
      setPending(false);
    }
  }

  if (state.status === 'authenticated')
    return <Navigate to={destination} replace />;

  return (
    <section aria-labelledby="login-title">
      <h1 id="login-title">Sign in</h1>
      <p className="muted auth-description">
        Access your ContainerWatch workspace.
      </p>
      {state.status === 'checking' && (
        <p role="status" className="muted">
          Checking your session…
        </p>
      )}
      {state.status === 'anonymous' && state.expired && (
        <Notice>Your session expired. Sign in again to continue.</Notice>
      )}
      {state.status === 'unavailable' && (
        <Notice error>
          {describeError(state.error)}{' '}
          <button
            className="text-link"
            type="button"
            onClick={() => void refresh()}
          >
            Retry connection
          </button>
        </Notice>
      )}
      {formError !== undefined && (
        <Notice error>
          {isUnauthorized(formError)
            ? 'The email or password is incorrect.'
            : describeError(formError)}
        </Notice>
      )}
      <form className="login-form" onSubmit={submit} noValidate>
        <div className="field">
          <label htmlFor="email">Email address</label>
          <input
            id="email"
            name="email"
            type="email"
            autoComplete="username"
            placeholder="you@example.com"
            maxLength={254}
            required
            aria-invalid={Boolean(fieldErrors.email)}
            aria-describedby={fieldErrors.email ? 'email-error' : undefined}
          />
          {fieldErrors.email && (
            <span className="field-error" id="email-error">
              {fieldErrors.email}
            </span>
          )}
        </div>
        <div className="field">
          <label htmlFor="password">Password</label>
          <input
            id="password"
            name="password"
            type="password"
            autoComplete="current-password"
            maxLength={1024}
            required
            aria-invalid={Boolean(fieldErrors.password)}
            aria-describedby={
              fieldErrors.password ? 'password-error' : undefined
            }
          />
          {fieldErrors.password && (
            <span className="field-error" id="password-error">
              {fieldErrors.password}
            </span>
          )}
        </div>
        <button
          className="button button-primary"
          type="submit"
          disabled={pending || state.status === 'checking'}
        >
          {pending ? 'Signing in…' : 'Sign in'}
        </button>
      </form>
      <p className="auth-footer muted">
        First time here?{' '}
        <Link className="text-link" to="/setup">
          Set up an administrator
        </Link>
      </p>
    </section>
  );
}

export function SetupPage() {
  const { state } = useAuth();
  if (state.status === 'authenticated')
    return <Navigate to="/overview" replace />;

  return (
    <section aria-labelledby="setup-title">
      <h1 id="setup-title">Set up an administrator</h1>
      <p className="muted auth-description">
        The server operator creates the first administrator on the backend host.
      </p>
      <ol className="setup-steps">
        <li>
          From the repository’s <code>backend</code> directory, set{' '}
          <code>DATABASE_URL</code> and run{' '}
          <code>go run ./cmd/server migrate</code>.
        </li>
        <li>
          In the same shell, supply the administrator email and a unique
          password of at least 15 characters.
        </li>
      </ol>
      <pre className="setup-code">
        <code>{`read -r -p 'Email: ' BOOTSTRAP_ADMIN_EMAIL
read -r -s -p 'Password: ' BOOTSTRAP_ADMIN_PASSWORD
printf '\\n'
export BOOTSTRAP_ADMIN_EMAIL BOOTSTRAP_ADMIN_PASSWORD
go run ./cmd/server bootstrap-admin
unset BOOTSTRAP_ADMIN_EMAIL BOOTSTRAP_ADMIN_PASSWORD`}</code>
      </pre>
      <p className="muted">
        Once the command succeeds, sign in with the administrator account you
        created.
      </p>
      <Link className="button button-primary setup-return" to="/login">
        Go to sign in
      </Link>
    </section>
  );
}
