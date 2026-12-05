import { FileQuestion, ShieldAlert } from 'lucide-react';
import {
  Link,
  Navigate,
  Outlet,
  Route,
  Routes,
  useLocation,
  useParams,
} from 'react-router-dom';
import { EmptyState, Notice } from '../components/ui';
import { AuthLayout, LoginPage, SetupPage } from '../features/auth/AuthPages';
import { useAuth } from '../features/auth/useAuth';
import { AuditPage, HostDetail, HostsPage } from '../features/hosts/Hosts';
import {
  ContainerDetail,
  ContainersPage,
} from '../features/telemetry/Telemetry';
import { Overview } from '../features/overview/Overview';
import { DashboardLayout } from '../layouts/DashboardLayout';
import { describeError } from '../lib/api';
import { canAccess, sections } from './navigation';

import {
  Applications,
  ApplicationDetails,
} from '../features/workspace/Applications';
import { Alerts, AlertDetails, Rules } from '../features/workspace/Alerts';

function ProtectedLayout() {
  const { state, refresh } = useAuth();
  const location = useLocation();

  if (state.status === 'checking') {
    return (
      <main className="screen-state">
        <p role="status">Checking your session…</p>
      </main>
    );
  }
  if (state.status === 'unavailable') {
    return (
      <main className="screen-state">
        <div className="panel screen-panel">
          <h1>Connection unavailable</h1>
          <Notice error>{describeError(state.error)}</Notice>
          <button
            className="button button-primary"
            onClick={() => void refresh()}
          >
            Retry connection
          </button>
          <Link className="text-link" to="/setup">
            Administrator setup
          </Link>
        </div>
      </main>
    );
  }
  if (state.status === 'anonymous') {
    const from = location.pathname + location.search + location.hash;
    return <Navigate to="/login" replace state={{ from }} />;
  }
  return (
    <DashboardLayout user={state.user}>
      <Outlet />
    </DashboardLayout>
  );
}

function SectionPage({ section }: { section: (typeof sections)[number] }) {
  const { state } = useAuth();
  if (state.status !== 'authenticated') return null;
  if (!canAccess(section, state.user.role)) {
    return (
      <div className="dashboard-page">
        <h1>Access restricted</h1>
        <div className="panel">
          <EmptyState
            icon={ShieldAlert}
            title="Administrator access required"
            description="Your account does not have access to this section."
            action={
              <Link className="button" to="/overview">
                Back to overview
              </Link>
            }
          />
        </div>
      </div>
    );
  }
  if (section.path === '/hosts')
    return <HostsPage admin={state.user.role === 'admin'} />;
  if (section.path === '/containers') return <ContainersPage />;
  if (section.path === '/applications')
    return <Applications admin={state.user.role === 'admin'} />;
  if (section.path === '/alerts')
    return <Alerts admin={state.user.role === 'admin'} />;
  if (section.path === '/activity') return <AuditPage />;
  if (section.path === '/overview') return <Overview role={state.user.role} />;
  return (
    <div className="dashboard-page">
      <div className="page-heading">
        <h1>{section.title}</h1>
        <p className="muted">{section.description}</p>
      </div>
      <div className="panel">
        <EmptyState
          icon={section.icon}
          title={`${section.title} unavailable`}
          description={section.empty}
        />
      </div>
    </div>
  );
}

function HostDetailRoute() {
  const { state } = useAuth();
  const { hostID } = useParams();
  return state.status === 'authenticated' ? (
    <HostDetail key={hostID} admin={state.user.role === 'admin'} />
  ) : null;
}

function WorkspaceDetail({
  kind,
}: {
  kind: 'application' | 'alert' | 'rules';
}) {
  const { state } = useAuth();
  if (state.status !== 'authenticated') return null;
  const role = state.user.role;
  if (kind === 'rules')
    return role === 'admin' ? <Rules /> : <Navigate replace to="/alerts" />;
  return kind === 'alert' ? (
    <AlertDetails role={role} />
  ) : (
    <ApplicationDetails admin={role === 'admin'} />
  );
}

function NotFound() {
  return (
    <div className="dashboard-page">
      <h1>Page not found</h1>
      <div className="panel">
        <EmptyState
          icon={FileQuestion}
          title="This page is unavailable"
          description="Use the sidebar to find an available section."
          action={
            <Link className="button" to="/overview">
              Back to overview
            </Link>
          }
        />
      </div>
    </div>
  );
}

export function App() {
  return (
    <Routes>
      <Route element={<AuthLayout />}>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/setup" element={<SetupPage />} />
      </Route>
      <Route element={<ProtectedLayout />}>
        <Route index element={<Navigate to="/overview" replace />} />
        {sections.map((section) => (
          <Route
            key={section.path}
            path={section.path}
            element={<SectionPage section={section} />}
          />
        ))}
        <Route path="/containers/:containerID" element={<ContainerDetail />} />
        <Route
          path="/applications/:id"
          element={<WorkspaceDetail kind="application" />}
        />
        <Route
          path="/alerts/rules"
          element={<WorkspaceDetail kind="rules" />}
        />
        <Route path="/alerts/:id" element={<WorkspaceDetail kind="alert" />} />
        <Route path="/hosts/:hostID" element={<HostDetailRoute />} />
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  );
}
