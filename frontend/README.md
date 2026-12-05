# Frontend development

Use Node.js 22.13 or newer in the 22.x line, or Node.js 24 or newer. Install
the locked dependencies from the repository root.

```sh
cd frontend
npm ci
npm run dev
```

Open `http://localhost:5173`. For a dedicated local backend, follow the
[PostgreSQL, migration, and administrator setup guide](../backend/README.md).
Start the Go API with these settings in its shell.

```sh
export APP_ENV=development
export APP_BASE_URL=http://localhost:5173
export HTTP_ADDR=127.0.0.1:8080
go run ./cmd/server serve
```

Keep `DATABASE_URL` configured in the backend shell. Use the exact browser
origin in `APP_BASE_URL`, including the scheme, host, and port. The
`/setup` page guides the server operator through the one-time
`bootstrap-admin` command. Use that account to sign in.

## Configuration and authentication

| Variable                    | Default                 | Scope                                                                                           |
| --------------------------- | ----------------------- | ----------------------------------------------------------------------------------------------- |
| `VITE_API_BASE_URL`         | `/api/v1`               | Public build-time same-origin API prefix. Coordinate any alternate prefix with the proxy.       |
| `CONTAINERWATCH_API_TARGET` | `http://127.0.0.1:8080` | Go API upstream for the Vite dev and preview proxy. Production routing uses your reverse proxy. |

Copy [.env.example](.env.example) to `.env.local` in this directory to
override defaults. Keep secrets out of all frontend environment variables.
Use the Vite proxy for development and production preview. It forwards
`/api/*` to Go and preserves the browser's `Origin` header. Go verifies
that origin on login and logout. Production uses verified HTTPS and the
backend's host-only Secure, HttpOnly session cookie.

The client sends `credentials: 'include'` and reads the current account
from `/api/v1/auth/me`. It rechecks authenticated sessions on focus and
periodically while visible. The API revokes the session on logout. The
frontend keeps returned account details in React state. The browser
manages the cookie.

Audit logs and Settings are administrator sections. Operators and viewers
can access the other dashboard routes. These navigation rules present
the appropriate UI, while server-side authorization governs API access.

## Checks

From this directory, run:

```sh
npm run format:check
npm run typecheck
npm run lint
npm test
npm run build
```

For a same-origin test of the compiled output, stop the Vite dev server and
run `npm run preview`. It uses the same port and proxy by default.
An end-to-end smoke check uses an empty PostgreSQL database, applies the
migration, and opens a protected browser route. Follow the setup page, run
bootstrap in the backend shell, and sign in. Reload the overview to
check session restoration, then sign out and verify the protected route
redirects to login. Stop the API and reload a protected URL to exercise
the connection error. Restart the API and use **Retry connection**.

## Central deployment integration

The current deployment directory reserves the full Docker Compose setup for
Milestone 8. The frontend build can run in a Node build stage and copy only
`dist/` into a static-serving stage. Route the SPA and API through a single
HTTPS entry point and use SPA fallback for non-API routes such as
`/overview` and `/settings`. Preserve the incoming browser origin for API
requests. Configure Go with the same public `APP_BASE_URL`.

For example, a Caddy web entry point on the same private network as the Go
service can use:

```caddyfile
watch.example.com {
  @api path /api/* /healthz /readyz
  handle @api {
    reverse_proxy backend:8080
  }
  handle {
    root * /srv/containerwatch-frontend
    try_files {path} /index.html
    file_server
  }
}
```

Copy the contents of `dist/` into `/srv/containerwatch-frontend` for this
example. Configure the Go listener on its private container network. Vite's
preview server is for local verification.

## Container details

The Container Details page reads bounded log excerpts from the same
origin as the API. Live follow uses a dedicated SSE response and closes
when paused or when the viewer leaves. Existing infrastructure SSE
continues to trigger inventory and dashboard refreshes.

The backend exposes lifecycle actions only when centrally enabled.
Administrator and operator sessions get confirmation controls, and
viewers can read logs. See the [container operations guide](../docs/CONTAINER_OPERATIONS.md)
for local verification, limits, and role permissions.
