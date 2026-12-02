CREATE TABLE hosts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  display_name text NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 100),
  hostname text,
  os text,
  architecture text,
  agent_version text,
  agent_health text CHECK (agent_health = 'ok'),
  registered_at timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz
);
CREATE INDEX hosts_listing_idx ON hosts (registered_at DESC, id DESC);

CREATE TABLE enrollment_tokens (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  host_id uuid NOT NULL REFERENCES hosts(id),
  token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
  created_by uuid NOT NULL REFERENCES users(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
  consumed_at timestamptz,
  revoked_at timestamptz
);
CREATE UNIQUE INDEX enrollment_one_pending_idx ON enrollment_tokens (host_id)
  WHERE consumed_at IS NULL AND revoked_at IS NULL;
CREATE INDEX enrollment_host_idx ON enrollment_tokens (host_id);

CREATE TABLE agent_credentials (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  host_id uuid NOT NULL REFERENCES hosts(id),
  credential_hash bytea NOT NULL UNIQUE CHECK (octet_length(credential_hash) = 32),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
  revoked_at timestamptz
);
CREATE UNIQUE INDEX agent_one_active_idx ON agent_credentials (host_id) WHERE revoked_at IS NULL;
CREATE INDEX agent_credential_host_idx ON agent_credentials (host_id);

CREATE TABLE audit_events (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  actor_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
  host_id uuid NOT NULL REFERENCES hosts(id),
  event_type text NOT NULL,
  outcome text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_events_listing_idx ON audit_events (created_at DESC, id DESC);
