package testdb

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/db"
	"example.com/order-service/migrations"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func CreateEmpty(t *testing.T) string {
	t.Helper()
	adminURL := os.Getenv("TEST_DATABASE_URL")
	if adminURL == "" {
		t.Skip("TEST_DATABASE_URL is not set, skipping integration test")
	}
	parsed, err := url.Parse(adminURL)
	require.NoError(t, err)

	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	execute(t, adminURL, "CREATE DATABASE "+name)
	t.Cleanup(func() { execute(t, adminURL, "DROP DATABASE "+name+" WITH (FORCE)") })

	parsed.Path = "/" + name
	return parsed.String()
}

func Connect(t *testing.T, service string) *pgxpool.Pool {
	t.Helper()
	databaseURL := CreateEmpty(t)

	m, err := migrations.New(service, databaseURL)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	sourceErr, databaseErr := m.Close()
	require.NoError(t, sourceErr)
	require.NoError(t, databaseErr)

	pool, err := db.Connect(context.Background(), db.Config{
		URL:             databaseURL,
		MaxConns:        10,
		ConnectTimeout:  5 * time.Second,
		MaxConnLifetime: time.Hour,
		MaxConnIdleTime: time.Hour,
	})
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func execute(t *testing.T, databaseURL, sql string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, databaseURL)
	require.NoError(t, err)
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql)
	require.NoError(t, err)
}
