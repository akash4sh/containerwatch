import type { LucideIcon } from 'lucide-react';
import type { ReactNode } from 'react';

export function EmptyState({
  icon: Icon,
  title,
  description,
  action,
}: {
  icon: LucideIcon;
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <div className="empty-state">
      <span className="empty-icon">
        <Icon size={24} aria-hidden="true" />
      </span>
      <p className="empty-title">{title}</p>
      <p className="muted">{description}</p>
      {action}
    </div>
  );
}

export function Notice({
  children,
  error = false,
}: {
  children: ReactNode;
  error?: boolean;
}) {
  return (
    <div
      className={error ? 'notice notice-error' : 'notice'}
      role={error ? 'alert' : 'status'}
    >
      {children}
    </div>
  );
}
