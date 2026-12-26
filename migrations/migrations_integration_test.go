package migrations_test

import (
	"context"
	"testing"

	"example.com/order-service/internal/db/testdb"
	"example.com/order-service/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrationsUpDownUpOnEmptyDatabase(t *testing.T) {
	tests := []struct {
		service string
		tables  []string
	}{
		{"orders", []string{"order_items", "order_status_history", "orders"}},
		{"catalog", []string{"products"}},
		{"cart", []string{"cart_items", "carts"}},
		{"gateway", []string{"users"}},
	}

	for _, tc := range tests {
		t.Run(tc.service, func(t *testing.T) {
			databaseURL := testdb.CreateEmpty(t)
			m, err := migrations.New(tc.service, databaseURL)
			require.NoError(t, err)
			defer m.Close()

			require.NoError(t, m.Up())
			assert.Equal(t, tc.tables, tables(t, databaseURL))

			require.NoError(t, m.Down())
			assert.Empty(t, tables(t, databaseURL))

			require.NoError(t, m.Up())
			assert.Equal(t, tc.tables, tables(t, databaseURL))
		})
	}
}

func TestMigrationsOfOneServiceIgnoreVersionsOfAnother(t *testing.T) {
	databaseURL := testdb.CreateEmpty(t)
	for _, service := range []string{"orders", "catalog"} {
		m, err := migrations.New(service, databaseURL)
		require.NoError(t, err)
		require.NoError(t, m.Up())
		_, _ = m.Close()
	}
	assert.Contains(t, tables(t, databaseURL), "products")
}

func TestNewRejectsUnknownService(t *testing.T) {
	_, err := migrations.New("unknown", "postgres://localhost/unused")
	require.ErrorContains(t, err, `service "unknown"`)
}

func tables(t *testing.T, databaseURL string) []string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, databaseURL)
	require.NoError(t, err)
	defer conn.Close(ctx)

	rows, err := conn.Query(ctx, `
		SELECT tablename::text FROM pg_tables
		WHERE schemaname = 'public' AND tablename NOT LIKE '%schema_migrations'
		ORDER BY tablename`)
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return names
}
