package db

import (
	"context"
	"fmt"
	"time"

	"example.com/order-service/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	URL             string
	MaxConns        int32
	ConnectTimeout  time.Duration
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

func ConfigFromEnv(env *config.Env) Config {
	return Config{
		URL:             env.Required("DATABASE_URL"),
		MaxConns:        env.PositiveInt32("DB_MAX_CONNS", 10),
		ConnectTimeout:  env.PositiveDuration("DB_CONNECT_TIMEOUT", 5*time.Second),
		MaxConnLifetime: env.PositiveDuration("DB_MAX_CONN_LIFETIME", 30*time.Minute),
		MaxConnIdleTime: env.PositiveDuration("DB_MAX_CONN_IDLE_TIME", 5*time.Minute),
	}
}

func Connect(ctx context.Context, cfg Config) (*pgxpool.Pool, error) {
	poolConfig, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	poolConfig.MaxConns = cfg.MaxConns
	poolConfig.MaxConnLifetime = cfg.MaxConnLifetime
	poolConfig.MaxConnIdleTime = cfg.MaxConnIdleTime

	ctx, cancel := context.WithTimeout(ctx, cfg.ConnectTimeout)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}
