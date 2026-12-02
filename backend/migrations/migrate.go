// Package migrations applies the embedded PostgreSQL schema in version order.
package migrations

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed *.up.sql
var files embed.FS

type migration struct {
	version  int
	sql      string
	checksum string
}

func load() ([]migration, error) {
	names, err := fs.Glob(files, "*.up.sql")
	if err != nil {
		return nil, err
	}
	list := make([]migration, 0, len(names))
	for _, name := range names {
		prefix, _, _ := strings.Cut(name, "_")
		version, err := strconv.Atoi(prefix)
		if err != nil || version != len(list)+1 {
			return nil, fmt.Errorf("nonsequential migration file %s", name)
		}
		sql, err := files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(sql)
		list = append(list, migration{version, string(sql), hex.EncodeToString(sum[:])})
	}
	return list, nil
}

func Verify(ctx context.Context, pool *pgxpool.Pool) error {
	list, err := load()
	if err != nil {
		return err
	}
	applied, err := readApplied(ctx, pool)
	if err != nil {
		return err
	}
	if err := validateApplied(list, applied); err != nil {
		return err
	}
	if len(applied) != len(list) {
		return fmt.Errorf("database schema is behind; run the migrate command")
	}
	return nil
}

func Apply(ctx context.Context, pool *pgxpool.Pool) error {
	list, err := load()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Serialize migration commands across replicas within this database.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(1129796692, 1)"); err != nil {
			return fmt.Errorf("acquire migration lock: %w", err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version integer PRIMARY KEY, checksum text NOT NULL,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
			return fmt.Errorf("create migration ledger: %w", err)
		}
		applied, err := readApplied(ctx, tx)
		if err != nil {
			return err
		}
		if err := validateApplied(list, applied); err != nil {
			return err
		}
		for _, m := range list[len(applied):] {
			if _, err := tx.Exec(ctx, m.sql); err != nil {
				return fmt.Errorf("execute migration %04d: %w", m.version, err)
			}
			if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)", m.version, m.checksum); err != nil {
				return fmt.Errorf("record migration %04d: %w", m.version, err)
			}
		}
		return nil
	})
}

type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func readApplied(ctx context.Context, db querier) ([]migration, error) {
	rows, err := db.Query(ctx, "SELECT version, checksum FROM schema_migrations ORDER BY version")
	if err != nil {
		return nil, fmt.Errorf("read database migration ledger: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (migration, error) {
		var m migration
		err := row.Scan(&m.version, &m.checksum)
		return m, err
	})
}

func validateApplied(list, applied []migration) error {
	for i, m := range applied {
		if i >= len(list) || m.version != list[i].version || m.checksum != list[i].checksum {
			return fmt.Errorf("unexpected migration history at version %04d", m.version)
		}
	}
	return nil
}
