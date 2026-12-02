import {
  Bell,
  Boxes,
  ClipboardList,
  Container,
  LayoutDashboard,
  Server,
  Settings,
} from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import type { Role } from '../features/auth/api';

type Section = {
  path: string;
  title: string;
  icon: LucideIcon;
  description: string;
  empty: string;
  roles?: readonly Role[];
};

export const sections: readonly Section[] = [
  {
    path: '/overview',
    title: 'Overview',
    icon: LayoutDashboard,
    description: 'Infrastructure health and recent activity at a glance.',
    empty: '',
  },
  {
    path: '/hosts',
    title: 'Hosts',
    icon: Server,
    description: 'Docker hosts and their connection status.',
    empty: 'Host enrollment will make registered hosts available here.',
  },
  {
    path: '/containers',
    title: 'Containers',
    icon: Container,
    description: 'Container inventory across your Docker hosts.',
    empty: 'Container inventory will appear after host telemetry is connected.',
  },
  {
    path: '/applications',
    title: 'Applications',
    icon: Boxes,
    description: 'Docker Compose projects across your infrastructure.',
    empty:
      'Compose projects will appear when application grouping is available.',
  },
  {
    path: '/alerts',
    title: 'Alerts',
    icon: Bell,
    description: 'Alert rules and infrastructure notifications.',
    empty: 'Alert events will appear once alert evaluation is available.',
  },
  {
    path: '/activity',
    title: 'Audit logs',
    icon: ClipboardList,
    description: 'Security and administrative events for your workspace.',
    empty: 'Audit records will appear once audit logging is available.',
    roles: ['admin'],
  },
  {
    path: '/settings',
    title: 'Settings',
    icon: Settings,
    description: 'Workspace configuration and access management.',
    empty:
      'Settings controls will appear when workspace management is available.',
    roles: ['admin'],
  },
];

export function canAccess(section: Section, role: Role): boolean {
  return section.roles === undefined || section.roles.includes(role);
}
