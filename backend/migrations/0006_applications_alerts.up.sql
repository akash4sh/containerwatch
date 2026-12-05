CREATE TABLE applications (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL,
  description text NOT NULL DEFAULT '',
  environment text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX applications_name_idx ON applications (lower(name));

CREATE TABLE application_members (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  application_id uuid NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
  host_id uuid NOT NULL REFERENCES hosts(id),
  identity_key text NOT NULL,
  name text NOT NULL,
  UNIQUE (host_id, identity_key)
);
CREATE INDEX application_members_application_idx ON application_members (application_id);

CREATE VIEW monitored_containers AS
SELECT c.*, c.document->'labels'->>'com.docker.compose.project' AS project,
  c.document->'labels'->>'com.docker.compose.service' AS service,
  CASE WHEN nullif(c.document->'labels'->>'com.docker.compose.project','') IS NOT NULL
    AND nullif(c.document->'labels'->>'com.docker.compose.service','') IS NOT NULL
    AND (c.document->'labels'->>'com.docker.compose.container-number') ~ '^[1-9][0-9]{0,9}$'
  THEN 'slot:' || jsonb_build_array(c.document->'labels'->>'com.docker.compose.project',
    c.document->'labels'->>'com.docker.compose.service',c.document->'labels'->>'com.docker.compose.container-number')::text
  ELSE 'docker:' || c.docker_id END AS identity_key,
  CASE WHEN nullif(c.document->'labels'->>'com.docker.compose.project','') IS NOT NULL
    THEN md5('compose:' || c.host_id::text || ':' || (c.document->'labels'->>'com.docker.compose.project'))::uuid END AS compose_id
FROM containers c;
CREATE INDEX containers_project_idx ON containers (host_id, (document->'labels'->>'com.docker.compose.project'));

ALTER TABLE audit_events ALTER COLUMN host_id DROP NOT NULL;
ALTER TABLE audit_events ADD COLUMN resource_id uuid;

CREATE TABLE alert_rules (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL,
  description text NOT NULL DEFAULT '',
  enabled boolean NOT NULL,
  condition text NOT NULL,
  scope_id uuid,
  comparison text NOT NULL CHECK (comparison IN ('gt','lt')),
  threshold double precision NOT NULL,
  hysteresis double precision NOT NULL CHECK (hysteresis >= 0),
  duration_seconds integer NOT NULL CHECK (duration_seconds BETWEEN 0 AND 86400),
  cooldown_seconds integer NOT NULL CHECK (cooldown_seconds BETWEEN 0 AND 86400),
  severity text NOT NULL CHECK (severity IN ('info','warning','critical')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX alert_rules_name_idx ON alert_rules (lower(name));

CREATE TABLE alerts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  rule_id uuid NOT NULL REFERENCES alert_rules(id),
  host_id uuid NOT NULL REFERENCES hosts(id),
  resource_id uuid NOT NULL,
  resource_type text NOT NULL CHECK (resource_type IN ('host','container')),
  resource_name text NOT NULL,
  title text NOT NULL,
  description text NOT NULL,
  severity text NOT NULL,
  state text NOT NULL CHECK (state IN ('firing','acknowledged','resolved')),
  triggered_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  acknowledged_at timestamptz,
  acknowledged_by uuid REFERENCES users(id) ON DELETE SET NULL,
  resolved_at timestamptz
);
CREATE UNIQUE INDEX alerts_active_idx ON alerts (rule_id, resource_id) WHERE resolved_at IS NULL;
CREATE INDEX alerts_listing_idx ON alerts ((resolved_at IS NULL), triggered_at DESC, id DESC);
CREATE INDEX alerts_cooldown_idx ON alerts (rule_id,resource_id,resolved_at DESC) WHERE resolved_at IS NOT NULL;
CREATE INDEX alerts_host_active_idx ON alerts (host_id) WHERE resolved_at IS NULL;
ALTER TABLE alert_rules ADD COLUMN deleted_at timestamptz;
DROP INDEX alert_rules_name_idx;
CREATE UNIQUE INDEX alert_rules_name_idx ON alert_rules (lower(name)) WHERE deleted_at IS NULL;

CREATE TABLE alert_transitions (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  alert_id uuid NOT NULL REFERENCES alerts(id),
  state text NOT NULL CHECK (state IN ('firing','acknowledged','resolved')),
  reason text NOT NULL,
  actor_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX alert_transitions_alert_idx ON alert_transitions (alert_id,id);

CREATE TABLE alert_observations (
  rule_id uuid NOT NULL REFERENCES alert_rules(id) ON DELETE CASCADE,
  resource_id uuid NOT NULL,
  condition_since timestamptz,
  suppressed boolean NOT NULL DEFAULT false,
  PRIMARY KEY(rule_id,resource_id)
);
