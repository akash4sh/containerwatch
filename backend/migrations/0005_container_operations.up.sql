ALTER TABLE audit_events
  ADD COLUMN container_id uuid,
  ADD COLUMN request_id text,
  ADD COLUMN reason text;
