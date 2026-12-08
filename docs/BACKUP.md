# Back up and restore PostgreSQL

Run these commands from the repository root with the production deployment
running. The archive contains database data, including credential hashes and
historical records. Keep it private, encrypt off-host copies, and control
access to the archive and the separate deployment secrets.

```bash
scripts/backup-db.sh containerwatch-2026-12-08.dump --env-file .env.production -p containerwatch
sha256sum containerwatch-2026-12-08.dump
```

The script uses the local PostgreSQL socket from inside the database
container, keeps the temporary archive private, verifies its archive
catalog, and publishes the result without overwriting existing backups.
Store the digest through a separate trusted channel. An archive check
does not substitute for a restore test.

## Restore into a fresh Compose project

Choose a new project name and a separate HTTPS port for verification.
Use the same application versions as the source database for the first
boot. Start only PostgreSQL and wait for its health check.

```bash
docker compose --env-file .env.recovery -f compose.production.yaml -p containerwatch-recovery up -d --wait db
scripts/restore-db.sh containerwatch-2026-12-08.dump --env-file .env.recovery -p containerwatch-recovery
docker compose --env-file .env.recovery -f compose.production.yaml -p containerwatch-recovery up -d --no-build
```

The restore script refuses a running API or non-empty target and restores
transactionally. The migration container validates and applies the schema
when the recovered platform starts. Verify readiness, administrator login,
history, alert and audit records, and agent connectivity before switching
DNS or stopping the original installation. Agents bind their credential to
the configured HTTPS origin. Recover the original hostname and TLS setup
before reconnecting existing agents, or rotate their credentials and
enroll against the new origin.

The database archive does not contain the deployment certificate, database
password file, or agent identities. Store these separately and retain
access to the corresponding versions. If credentials may have leaked,
revoke or rotate them after recovery. Test a restore periodically on a
disposable project.
