CREATE TABLE metric_history (
  host_id uuid NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
  subject_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('host', 'container')),
  resolution integer NOT NULL CHECK (resolution IN (0, 300, 3600)),
  bucket timestamptz NOT NULL,
  latest_at timestamptz NOT NULL,
  metrics jsonb NOT NULL,
  state text,
  health text,
  PRIMARY KEY (kind, subject_id, resolution, bucket)
);
CREATE INDEX metric_history_retention_idx ON metric_history (resolution, bucket);
CREATE INDEX metric_history_host_idx ON metric_history (host_id);

CREATE FUNCTION merge_metric_totals(jsonb, jsonb) RETURNS jsonb
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
  SELECT coalesce(jsonb_object_agg(coalesce(a.key, b.key), jsonb_build_array(
    coalesce((a.value->>0)::numeric, 0) + coalesce((b.value->>0)::numeric, 0),
    coalesce((a.value->>1)::bigint, 0) + coalesce((b.value->>1)::bigint, 0)
  )), '{}'::jsonb)
  FROM jsonb_each($1) a FULL JOIN jsonb_each($2) b USING (key)
$$;
