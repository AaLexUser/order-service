package db_test

import (
	"context"
	"net"
	"testing"
	"time"

	"example.com/order-service/internal/config"
	"example.com/order-service/internal/db"
	"example.com/order-service/internal/db/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var variables = []string{"DB_MAX_CONNS", "DB_CONNECT_TIMEOUT", "DB_MAX_CONN_LIFETIME", "DB_MAX_CONN_IDLE_TIME"}

func TestConfigFromEnvUsesDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://db")
	for _, name := range variables {
		t.Setenv(name, "")
	}

	var env config.Env
	got := db.ConfigFromEnv(&env)

	require.NoError(t, env.Err())
	assert.Equal(t, db.Config{
		URL:             "postgres://db",
		MaxConns:        10,
		ConnectTimeout:  5 * time.Second,
		MaxConnLifetime: 30 * time.Minute,
		MaxConnIdleTime: 5 * time.Minute,
	}, got)
}

func TestConfigFromEnvReportsEveryInvalidValue(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://db")
	for _, name := range variables {
		t.Setenv(name, "0")
	}

	var env config.Env
	db.ConfigFromEnv(&env)

	for _, name := range variables {
		assert.ErrorContains(t, env.Err(), name)
	}
}

func TestConnectStopsWaitingAfterConnectTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = db.Connect(ctx, db.Config{
		URL:             "postgres://app@" + listener.Addr().String() + "/orders?sslmode=disable",
		MaxConns:        1,
		ConnectTimeout:  50 * time.Millisecond,
		MaxConnLifetime: time.Minute,
		MaxConnIdleTime: time.Minute,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, ctx.Err(), "Connect must use its own timeout")
}

func TestPostgresPoolUsesEnvironment(t *testing.T) {
	t.Setenv("DATABASE_URL", testdb.CreateEmpty(t))
	t.Setenv("DB_MAX_CONNS", "3")
	t.Setenv("DB_CONNECT_TIMEOUT", "7s")
	t.Setenv("DB_MAX_CONN_LIFETIME", "20m")
	t.Setenv("DB_MAX_CONN_IDLE_TIME", "2m")
	var env config.Env
	cfg := db.ConfigFromEnv(&env)
	require.NoError(t, env.Err())
	assert.Equal(t, 7*time.Second, cfg.ConnectTimeout)

	pool, err := db.Connect(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	assert.EqualValues(t, 3, pool.Config().MaxConns)
	assert.Equal(t, 20*time.Minute, pool.Config().MaxConnLifetime)
	assert.Equal(t, 2*time.Minute, pool.Config().MaxConnIdleTime)
}
