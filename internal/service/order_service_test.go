package service_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type failingRepository struct {
	err error
}

func (r failingRepository) Create(context.Context, order.Order) (order.Order, error) {
	return order.Order{}, r.err
}

func (r failingRepository) GetByID(context.Context, int64) (order.Order, error) {
	return order.Order{}, r.err
}

func (r failingRepository) ListWithoutHistory(context.Context) ([]order.Order, error) {
	return nil, r.err
}

func (r failingRepository) UpdateStatus(context.Context, int64, order.Status, order.StatusChange) (order.Order, error) {
	return order.Order{}, r.err
}

type racingRepository struct {
	order.Repository
	concurrent order.StatusChange
}

func (r racingRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	read, err := r.Repository.GetByID(ctx, id)
	if err != nil {
		return order.Order{}, err
	}
	_, err = r.Repository.UpdateStatus(ctx, id, read.Status, r.concurrent)
	return read, err
}

func repositoryWith(t *testing.T, orders ...order.Order) order.Repository {
	t.Helper()
	repository := memory.NewOrderRepository()
	for _, value := range orders {
		_, err := repository.Create(context.Background(), value)
		require.NoError(t, err)
	}
	return repository
}

func TestOrderServiceCreate(t *testing.T) {
	tests := []struct {
		name      string
		items     []order.Item
		wantTotal int64
		wantErr   error
	}{
		{"single item", []order.Item{{Name: "Keyboard", Quantity: 1, Price: 500000}}, 500000, nil},
		{"multiple items total", []order.Item{{Name: "Keyboard", Quantity: 2, Price: 500000}, {Name: "Mouse", Quantity: 3, Price: 120000}}, 1360000, nil},
		{"nil items", nil, 0, order.ErrInvalidOrder},
		{"empty items", []order.Item{}, 0, order.ErrInvalidOrder},
		{"empty name", []order.Item{{Name: "", Quantity: 1, Price: 1000}}, 0, order.ErrInvalidOrder},
		{"whitespace name", []order.Item{{Name: "   ", Quantity: 1, Price: 1000}}, 0, order.ErrInvalidOrder},
		{"zero quantity", []order.Item{{Name: "Keyboard", Quantity: 0, Price: 1000}}, 0, order.ErrInvalidOrder},
		{"negative quantity", []order.Item{{Name: "Keyboard", Quantity: -1, Price: 1000}}, 0, order.ErrInvalidOrder},
		{"zero price", []order.Item{{Name: "Keyboard", Quantity: 1, Price: 0}}, 0, order.ErrInvalidOrder},
		{"negative price", []order.Item{{Name: "Keyboard", Quantity: 1, Price: -500}}, 0, order.ErrInvalidOrder},
		{"null character in name", []order.Item{{Name: "Key\x00board", Quantity: 1, Price: 1000}}, 0, order.ErrInvalidOrder},
		{"second item invalid", []order.Item{{Name: "Keyboard", Quantity: 1, Price: 1000}, {Name: "Mouse", Quantity: 0, Price: 1000}}, 0, order.ErrInvalidOrder},
		{"largest total", []order.Item{{Name: "Keyboard", Quantity: 1, Price: math.MaxInt64}}, math.MaxInt64, nil},
		{"item total overflow", []order.Item{{Name: "Keyboard", Quantity: 2, Price: math.MaxInt64}}, 0, order.ErrInvalidOrder},
		{"sum overflow", []order.Item{{Name: "Keyboard", Quantity: 1, Price: math.MaxInt64}, {Name: "Mouse", Quantity: 1, Price: 1}}, 0, order.ErrInvalidOrder},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repository := memory.NewOrderRepository()
			svc := service.NewOrderService(repository)

			got, err := svc.Create(context.Background(), order.CreateOrderInput{Items: tc.items})
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				stored, err := repository.ListWithoutHistory(context.Background())
				require.NoError(t, err)
				assert.Empty(t, stored)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, int64(1), got.ID)
			assert.Equal(t, tc.items, got.Items)
			assert.Equal(t, tc.wantTotal, got.TotalPrice)
			assert.Equal(t, order.StatusNew, got.Status)
			assert.False(t, got.CreatedAt.IsZero())
			require.Len(t, got.History, 1)
			assert.Equal(t, order.StatusNew, got.History[0].Status)
		})
	}
}

func TestOrderServiceGetByID(t *testing.T) {
	existing := order.Order{ID: 1, TotalPrice: 500000, Status: order.StatusNew}

	tests := []struct {
		name    string
		id      int64
		wantErr error
	}{
		{"existing order", 1, nil},
		{"missing order", 999, order.ErrOrderNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := service.NewOrderService(repositoryWith(t, existing))
			got, err := svc.GetByID(context.Background(), tc.id)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, existing.ID, got.ID)
			assert.Equal(t, existing.TotalPrice, got.TotalPrice)
		})
	}
}

func TestOrderServiceList(t *testing.T) {
	tests := []struct {
		name    string
		initial []order.Order
		wantIDs []int64
	}{
		{"empty list", nil, []int64{}},
		{"multiple orders", []order.Order{{Status: order.StatusNew}, {Status: order.StatusNew}}, []int64{1, 2}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := service.NewOrderService(repositoryWith(t, tc.initial...))

			got, err := svc.List(context.Background())
			require.NoError(t, err)
			ids := make([]int64, 0, len(got))
			for _, listed := range got {
				ids = append(ids, listed.ID)
			}
			assert.Equal(t, tc.wantIDs, ids)
		})
	}
}

func TestOrderServiceUpdateStatus(t *testing.T) {
	baseTime := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		from    order.Status
		to      order.Status
		orderID int64
		wantErr error
	}{
		{"new to processing", order.StatusNew, order.StatusProcessing, 1, nil},
		{"new to cancelled", order.StatusNew, order.StatusCancelled, 1, nil},
		{"processing to completed", order.StatusProcessing, order.StatusCompleted, 1, nil},
		{"processing to cancelled", order.StatusProcessing, order.StatusCancelled, 1, nil},
		{"new to completed disallowed", order.StatusNew, order.StatusCompleted, 1, order.ErrInvalidStatusTransition},
		{"new to new disallowed", order.StatusNew, order.StatusNew, 1, order.ErrInvalidStatusTransition},
		{"processing to new disallowed", order.StatusProcessing, order.StatusNew, 1, order.ErrInvalidStatusTransition},
		{"completed to processing disallowed", order.StatusCompleted, order.StatusProcessing, 1, order.ErrInvalidStatusTransition},
		{"completed to cancelled disallowed", order.StatusCompleted, order.StatusCancelled, 1, order.ErrInvalidStatusTransition},
		{"cancelled to processing disallowed", order.StatusCancelled, order.StatusProcessing, 1, order.ErrInvalidStatusTransition},
		{"cancelled to completed disallowed", order.StatusCancelled, order.StatusCompleted, 1, order.ErrInvalidStatusTransition},
		{"unknown status", order.StatusNew, order.Status("shipped"), 1, order.ErrInvalidStatus},
		{"missing order", order.StatusNew, order.StatusProcessing, 999, order.ErrOrderNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			initial := order.Order{
				Status:  tc.from,
				History: []order.StatusChange{{Status: tc.from, ChangedAt: baseTime}},
			}
			svc := service.NewOrderService(repositoryWith(t, initial))

			got, err := svc.UpdateStatus(context.Background(), tc.orderID, tc.to)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				unchanged, err := svc.GetByID(context.Background(), 1)
				require.NoError(t, err)
				assert.Equal(t, tc.from, unchanged.Status)
				assert.Equal(t, initial.History, unchanged.History)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tc.to, got.Status)
			require.Len(t, got.History, 2)
			assert.Equal(t, tc.to, got.History[1].Status)
			assert.False(t, got.History[1].ChangedAt.Before(got.History[0].ChangedAt))
		})
	}
}

func TestOrderServiceHistory(t *testing.T) {
	ctx := context.Background()
	svc := service.NewOrderService(memory.NewOrderRepository())

	created, err := svc.Create(ctx, order.CreateOrderInput{
		Items: []order.Item{{Name: "Keyboard", Quantity: 1, Price: 500000}},
	})
	require.NoError(t, err)

	_, err = svc.UpdateStatus(ctx, created.ID, order.StatusProcessing)
	require.NoError(t, err)
	_, err = svc.UpdateStatus(ctx, created.ID, order.StatusCompleted)
	require.NoError(t, err)

	history, err := svc.History(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, history, 3)
	assert.Equal(t, order.StatusNew, history[0].Status)
	assert.Equal(t, order.StatusProcessing, history[1].Status)
	assert.Equal(t, order.StatusCompleted, history[2].Status)
	assert.False(t, history[1].ChangedAt.Before(history[0].ChangedAt))
	assert.False(t, history[2].ChangedAt.Before(history[1].ChangedAt))

	_, err = svc.History(ctx, 999)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
}

func TestOrderServiceUpdateStatusLosesRace(t *testing.T) {
	repository := repositoryWith(t, order.Order{Status: order.StatusNew})
	svc := service.NewOrderService(racingRepository{
		Repository: repository,
		concurrent: order.StatusChange{Status: order.StatusCancelled},
	})

	_, err := svc.UpdateStatus(context.Background(), 1, order.StatusProcessing)
	require.ErrorIs(t, err, order.ErrInvalidStatusTransition)

	stored, err := repository.GetByID(context.Background(), 1)
	require.NoError(t, err)
	assert.Equal(t, order.StatusCancelled, stored.Status)
}

func TestOrderServiceReturnsRepositoryErrors(t *testing.T) {
	storageErr := errors.New("storage failure")
	svc := service.NewOrderService(failingRepository{err: storageErr})
	ctx := context.Background()

	tests := []struct {
		name string
		call func() error
	}{
		{"create", func() error {
			_, err := svc.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "Keyboard", Quantity: 1, Price: 1}}})
			return err
		}},
		{"get", func() error { _, err := svc.GetByID(ctx, 1); return err }},
		{"list", func() error { _, err := svc.List(ctx); return err }},
		{"update status", func() error { _, err := svc.UpdateStatus(ctx, 1, order.StatusProcessing); return err }},
		{"history", func() error { _, err := svc.History(ctx, 1); return err }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorIs(t, tc.call(), storageErr)
		})
	}
}
