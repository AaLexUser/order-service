package memory

import (
	"context"
	"slices"
	"sync"

	"example.com/order-service/internal/order"
)

type OrderRepository struct {
	mu     sync.Mutex
	orders []order.Order
}

func NewOrderRepository() *OrderRepository {
	return &OrderRepository{}
}

func (r *OrderRepository) Create(_ context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if value.IdempotencyKey != "" {
		for _, existing := range r.orders {
			if existing.IdempotencyKey == value.IdempotencyKey {
				return clone(existing), nil
			}
		}
	}

	value.ID = int64(len(r.orders)) + 1
	r.orders = append(r.orders, clone(value))
	return value, nil
}

func (r *OrderRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if stored := r.find(id); stored != nil {
		return clone(*stored), nil
	}
	return order.Order{}, order.ErrOrderNotFound
}

func (r *OrderRepository) ListWithoutHistory(_ context.Context) ([]order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	result := make([]order.Order, 0, len(r.orders))
	for _, stored := range r.orders {
		listed := clone(stored)
		listed.History = nil
		result = append(result, listed)
	}
	return result, nil
}

func (r *OrderRepository) UpdateStatus(_ context.Context, id int64, expected order.Status, change order.StatusChange) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	stored := r.find(id)
	if stored == nil || stored.Status != expected {
		return order.Order{}, order.ErrInvalidStatusTransition
	}
	stored.Status = change.Status
	stored.History = append(stored.History, change)
	return clone(*stored), nil
}

func (r *OrderRepository) find(id int64) *order.Order {
	if id < 1 || id > int64(len(r.orders)) {
		return nil
	}
	return &r.orders[id-1]
}

func clone(value order.Order) order.Order {
	value.Items = slices.Clone(value.Items)
	value.History = slices.Clone(value.History)
	return value
}
