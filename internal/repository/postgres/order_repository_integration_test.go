package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"example.com/order-service/internal/db/testdb"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/service"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var createdAt = time.Date(2026, 12, 26, 10, 0, 0, 123456000, time.UTC)

func newOrder() order.Order {
	return order.Order{
		Items: []order.Item{
			{Name: "Мышь", Quantity: 1, Price: 70000},
			{Name: "Keyboard", Quantity: 2, Price: 150000},
		},
		TotalPrice: 370000,
		Status:     order.StatusNew,
		CreatedAt:  createdAt,
		History:    []order.StatusChange{{Status: order.StatusNew, ChangedAt: createdAt}},
	}
}

func rowCounts(t *testing.T, pool *pgxpool.Pool) [3]int {
	t.Helper()
	var counts [3]int
	err := pool.QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM orders),
		       (SELECT count(*) FROM order_items),
		       (SELECT count(*) FROM order_status_history)`,
	).Scan(&counts[0], &counts[1], &counts[2])
	require.NoError(t, err)
	return counts
}

func breakHistoryInsert(t *testing.T, pool *pgxpool.Pool, status order.Status) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`ALTER TABLE order_status_history ADD CONSTRAINT injected_failure CHECK (status <> '`+string(status)+`')`)
	require.NoError(t, err)
}

func TestCreateStoresOrderWithItemsAndHistory(t *testing.T) {
	pool := testdb.Connect(t, "orders")
	repository := postgres.NewOrderRepository(pool)
	ctx := context.Background()

	created, err := repository.Create(ctx, newOrder())
	require.NoError(t, err)
	require.Positive(t, created.ID)

	want := newOrder()
	want.ID = created.ID
	assert.Equal(t, want, created)

	stored, err := repository.GetByID(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, want, stored)
	assert.Equal(t, [3]int{1, 2, 1}, rowCounts(t, pool))
}

func TestCreateRollsBackWhenItemInsertFails(t *testing.T) {
	pool := testdb.Connect(t, "orders")
	repository := postgres.NewOrderRepository(pool)

	invalid := newOrder()
	invalid.Items[1].Quantity = 0
	_, err := repository.Create(context.Background(), invalid)

	require.ErrorContains(t, err, "order_items_quantity_check")
	assert.Equal(t, [3]int{0, 0, 0}, rowCounts(t, pool))
}

func TestCreateRollsBackWhenHistoryInsertFails(t *testing.T) {
	pool := testdb.Connect(t, "orders")
	repository := postgres.NewOrderRepository(pool)
	breakHistoryInsert(t, pool, order.StatusNew)

	_, err := repository.Create(context.Background(), newOrder())

	require.ErrorContains(t, err, "injected_failure")
	assert.Equal(t, [3]int{0, 0, 0}, rowCounts(t, pool))
}

func TestCreateWithSameIdempotencyKeyReturnsFirstOrder(t *testing.T) {
	pool := testdb.Connect(t, "orders")
	repository := postgres.NewOrderRepository(pool)
	value := newOrder()
	value.IdempotencyKey = "checkout-1"

	const attempts = 5
	ids := make([]int64, attempts)
	errs := make([]error, attempts)
	var wg sync.WaitGroup
	for i := range attempts {
		wg.Go(func() {
			created, err := repository.Create(context.Background(), value)
			ids[i], errs[i] = created.ID, err
		})
	}
	wg.Wait()

	for i := range attempts {
		require.NoError(t, errs[i])
		assert.Equal(t, ids[0], ids[i])
	}
	assert.Equal(t, [3]int{1, 2, 1}, rowCounts(t, pool))
}

func TestGetByIDReturnsNotFound(t *testing.T) {
	repository := postgres.NewOrderRepository(testdb.Connect(t, "orders"))

	_, err := repository.GetByID(context.Background(), 999)

	require.ErrorIs(t, err, order.ErrOrderNotFound)
}

func TestListReturnsOrdersWithTheirItems(t *testing.T) {
	repository := postgres.NewOrderRepository(testdb.Connect(t, "orders"))
	ctx := context.Background()

	empty, err := repository.ListWithoutHistory(ctx)
	require.NoError(t, err)
	require.NotNil(t, empty)
	assert.Empty(t, empty)

	first, err := repository.Create(ctx, newOrder())
	require.NoError(t, err)
	other := newOrder()
	other.Items = []order.Item{{Name: "Monitor", Quantity: 1, Price: 1990000}}
	other.TotalPrice = 1990000
	second, err := repository.Create(ctx, other)
	require.NoError(t, err)

	listed, err := repository.ListWithoutHistory(ctx)
	require.NoError(t, err)
	first.History, second.History = nil, nil
	assert.Equal(t, []order.Order{first, second}, listed)
}

func TestUpdateStatusStoresStatusAndHistoryTogether(t *testing.T) {
	repository := postgres.NewOrderRepository(testdb.Connect(t, "orders"))
	ctx := context.Background()
	created, err := repository.Create(ctx, newOrder())
	require.NoError(t, err)

	change := order.StatusChange{Status: order.StatusProcessing, ChangedAt: createdAt.Add(time.Minute)}
	updated, err := repository.UpdateStatus(ctx, created.ID, order.StatusNew, change)
	require.NoError(t, err)

	want := created
	want.Status = order.StatusProcessing
	want.History = append(want.History, change)
	assert.Equal(t, want, updated)

	stored, err := repository.GetByID(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, want, stored)
}

func TestUpdateStatusRollsBackWhenHistoryInsertFails(t *testing.T) {
	pool := testdb.Connect(t, "orders")
	repository := postgres.NewOrderRepository(pool)
	ctx := context.Background()
	created, err := repository.Create(ctx, newOrder())
	require.NoError(t, err)
	breakHistoryInsert(t, pool, order.StatusProcessing)

	_, err = repository.UpdateStatus(ctx, created.ID, order.StatusNew,
		order.StatusChange{Status: order.StatusProcessing, ChangedAt: createdAt})

	require.ErrorContains(t, err, "injected_failure")
	stored, err := repository.GetByID(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, created, stored)
}

func TestConcurrentStatusChangesApplyOnlyOne(t *testing.T) {
	repository := postgres.NewOrderRepository(testdb.Connect(t, "orders"))
	ctx := context.Background()
	created, err := repository.Create(ctx, newOrder())
	require.NoError(t, err)

	targets := []order.Status{order.StatusProcessing, order.StatusCancelled, order.StatusProcessing, order.StatusCancelled}
	errs := make([]error, len(targets))
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Go(func() {
			_, errs[i] = repository.UpdateStatus(ctx, created.ID, order.StatusNew,
				order.StatusChange{Status: target, ChangedAt: createdAt})
		})
	}
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
			continue
		}
		require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
	}
	assert.Equal(t, 1, succeeded)

	stored, err := repository.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, stored.History, 2)
	assert.Equal(t, stored.Status, stored.History[1].Status)
}

func TestContextDeadlineStopsBlockedTransaction(t *testing.T) {
	pool := testdb.Connect(t, "orders")
	repository := postgres.NewOrderRepository(pool)
	ctx := context.Background()
	created, err := repository.Create(ctx, newOrder())
	require.NoError(t, err)

	blocker, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = blocker.Rollback(ctx) }()
	_, err = blocker.Exec(ctx, `SELECT 1 FROM orders WHERE id = $1 FOR UPDATE`, created.ID)
	require.NoError(t, err)

	limited, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	_, err = repository.UpdateStatus(limited, created.ID, order.StatusNew,
		order.StatusChange{Status: order.StatusProcessing, ChangedAt: createdAt})
	require.ErrorIs(t, err, context.DeadlineExceeded)

	require.NoError(t, blocker.Rollback(ctx))
	stored, err := repository.GetByID(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, created, stored)
}

// The response to a write must equal a later read. Go time has nanoseconds and PostgreSQL has microseconds.
func TestServiceTimestampsSurviveStorage(t *testing.T) {
	svc := service.NewOrderService(postgres.NewOrderRepository(testdb.Connect(t, "orders")))
	ctx := context.Background()

	created, err := svc.Create(ctx, order.CreateOrderInput{Items: newOrder().Items})
	require.NoError(t, err)
	stored, err := svc.GetByID(ctx, created.ID)
	require.NoError(t, err)

	assert.Equal(t, created, stored)
}
