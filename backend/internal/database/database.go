package database

import (
	"context"
	"errors"
	"github.com/akash4sh/containerwatch/backend/internal/config"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL configuration")
	}
	password, err := config.FileSecret("DATABASE_PASSWORD_FILE", cfg.ConnConfig.Password)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.Password = password
	cfg.MaxConns = 10
	if value := os.Getenv("DATABASE_MAX_CONNS"); value != "" {
		maximum, err := strconv.ParseInt(value, 10, 32)
		if err != nil || maximum < 2 || maximum > 50 {
			return nil, errors.New("DATABASE_MAX_CONNS must be between 2 and 50")
		}
		cfg.MaxConns = int32(maximum)
	}
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("could not configure PostgreSQL pool")
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New("could not connect to PostgreSQL")
	}
	return pool, nil
}
