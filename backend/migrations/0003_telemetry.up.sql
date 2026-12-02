CREATE TABLE host_telemetry (
  host_id uuid PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
  credential_id uuid NOT NULL REFERENCES agent_credentials(id),
  collected_at timestamptz NOT NULL,
  received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  inventory_at timestamptz,
  interval_seconds integer NOT NULL CHECK (interval_seconds BETWEEN 5 AND 600),
  host_metrics jsonb NOT NULL,
  docker text NOT NULL CHECK (docker IN ('available', 'unavailable')),
  docker_version text NOT NULL,
  complete boolean NOT NULL
);

CREATE TABLE containers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  host_id uuid NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
  docker_id text NOT NULL CHECK (docker_id ~ '^[a-f0-9]{64}$'),
  document jsonb NOT NULL,
  UNIQUE (host_id, docker_id)
);
