import { LogOut, Menu, PanelLeftClose, PanelLeftOpen, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { Link, NavLink, useLocation } from 'react-router-dom';
import { canAccess, sections } from '../app/navigation';
import { Brand } from '../components/Brand';
import { Notice } from '../components/ui';
import type { User } from '../features/auth/api';
import { useAuth } from '../features/auth/useAuth';
import { apiBase, describeError } from '../lib/api';

function Sidebar({
  user,
  compact = false,
  onNavigate,
}: {
  user: User;
  compact?: boolean;
  onNavigate?: () => void;
}) {
  const initials =
    user.display_name.trim().charAt(0).toUpperCase() ||
    user.email.charAt(0).toUpperCase();
  return (
    <div className={compact ? 'sidebar-content is-compact' : 'sidebar-content'}>
      <div className="sidebar-brand">
        <Link to="/overview" onClick={onNavigate}>
          <Brand compact={compact} />
        </Link>
        {onNavigate && (
          <button
            className="icon-button mobile-close"
            type="button"
            aria-label="Close navigation"
            onClick={onNavigate}
          >
            <X size={20} />
          </button>
        )}
      </div>
      <nav aria-label="Main navigation" className="nav-list">
        <p className={compact ? 'sr-only' : 'nav-label'}>Workspace</p>
        {sections
          .filter((section) => canAccess(section, user.role))
          .map(({ path, title, icon: Icon }) => (
            <NavLink
              key={path}
              to={path}
              className="nav-item"
              title={compact ? title : undefined}
              onClick={onNavigate}
            >
              <Icon size={18} strokeWidth={1.8} aria-hidden="true" />
              <span className={compact ? 'sr-only' : undefined}>{title}</span>
            </NavLink>
          ))}
      </nav>
      <div
        className="sidebar-account"
        title={compact ? user.display_name : undefined}
      >
        <div className="avatar" aria-hidden="true">
          {initials}
        </div>
        <div className={compact ? 'sr-only' : 'account-text'}>
          <strong>{user.display_name}</strong>
          <span>{user.role}</span>
        </div>
      </div>
    </div>
  );
}

export function DashboardLayout({
  children,
  user,
}: {
  children: ReactNode;
  user: User;
}) {
  const [compact, setCompact] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [signingOut, setSigningOut] = useState(false);
  const [error, setError] = useState<unknown>();
  const dialog = useRef<HTMLDialogElement>(null);
  const { pathname } = useLocation();
  const { signOut } = useAuth();
  const section = sections.find(
    ({ path }) => path === pathname || pathname.startsWith(path + '/'),
  );
  const ToggleIcon = compact ? PanelLeftOpen : PanelLeftClose;

  useEffect(() => {
    const desktop = window.matchMedia?.('(min-width: 48rem)');
    function closeOnDesktop(event: MediaQueryListEvent) {
      if (event.matches && dialog.current?.open) dialog.current.close();
    }
    desktop?.addEventListener('change', closeOnDesktop);
    return () => desktop?.removeEventListener('change', closeOnDesktop);
  }, []);

  useEffect(() => {
    if (typeof EventSource === 'undefined') return;
    const source = new EventSource(
      apiBase.replace(/\/+$/, '') + '/events/stream',
      { withCredentials: true },
    );
    source.addEventListener('infrastructure', () =>
      window.dispatchEvent(new Event('cw-infrastructure')),
    );
    return () => source.close();
  }, []);

  async function logout() {
    setError(undefined);
    setSigningOut(true);
    try {
      await signOut();
    } catch (error) {
      setError(error);
    } finally {
      setSigningOut(false);
    }
  }

  function closeNavigation() {
    dialog.current?.close();
    setMobileOpen(false);
  }

  return (
    <div className={compact ? 'app-shell app-shell-compact' : 'app-shell'}>
      <a href="#main" className="skip-link">
        Skip to content
      </a>
      <aside className="desktop-sidebar">
        <Sidebar user={user} compact={compact} />
      </aside>
      <dialog
        className="mobile-drawer"
        id="mobile-navigation"
        aria-label="Navigation"
        ref={dialog}
        onClose={() => setMobileOpen(false)}
        onClick={(event) => {
          if (event.target === event.currentTarget) closeNavigation();
        }}
      >
        <Sidebar user={user} onNavigate={closeNavigation} />
      </dialog>
      <div className="app-content">
        <header className="topbar">
          <div className="topbar-start">
            <button
              className="icon-button desktop-toggle"
              type="button"
              aria-label={compact ? 'Expand sidebar' : 'Collapse sidebar'}
              onClick={() => setCompact((value) => !value)}
            >
              <ToggleIcon size={18} aria-hidden="true" />
            </button>
            <button
              className="icon-button mobile-toggle"
              type="button"
              aria-label="Open navigation"
              aria-controls="mobile-navigation"
              aria-expanded={mobileOpen}
              onClick={() => {
                dialog.current?.showModal();
                setMobileOpen(true);
              }}
            >
              <Menu size={22} aria-hidden="true" />
            </button>
            <span className="topbar-divider" aria-hidden="true" />
            <span className="topbar-location">
              {section?.title ?? 'ContainerWatch'}
            </span>
          </div>
          <button
            className="button sign-out"
            type="button"
            disabled={signingOut}
            onClick={() => void logout()}
          >
            <LogOut size={16} aria-hidden="true" />{' '}
            {signingOut ? 'Signing out…' : 'Sign out'}
          </button>
        </header>
        <main className="content-inner" id="main" tabIndex={-1}>
          {error !== undefined && (
            <Notice error>Could not sign out. {describeError(error)}</Notice>
          )}
          {children}
        </main>
      </div>
    </div>
  );
}
