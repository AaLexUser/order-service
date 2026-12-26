package service

import (
	"context"
	"math"
	"strings"
	"time"

	"example.com/order-service/internal/order"
)

type OrderService struct {
	repository order.Repository
}

func NewOrderService(repository order.Repository) *OrderService {
	return &OrderService{repository: repository}
}

func (s *OrderService) Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error) {
	if len(input.Items) == 0 {
		return order.Order{}, &order.ValidationError{Message: "order must contain at least one item"}
	}

	var totalPrice int64
	for _, item := range input.Items {
		if strings.TrimSpace(item.Name) == "" {
			return order.Order{}, &order.ValidationError{Message: "item name must not be empty"}
		}
		if strings.ContainsRune(item.Name, 0) {
			return order.Order{}, &order.ValidationError{Message: "item name must not contain null characters"}
		}
		if item.Quantity <= 0 {
			return order.Order{}, &order.ValidationError{Message: "item quantity must be greater than zero"}
		}
		if item.Price <= 0 {
			return order.Order{}, &order.ValidationError{Message: "item price must be greater than zero"}
		}
		if item.Price > (math.MaxInt64-totalPrice)/int64(item.Quantity) {
			return order.Order{}, &order.ValidationError{Message: "order total is too large"}
		}
		totalPrice += item.Price * int64(item.Quantity)
	}

	createdAt := now()
	newOrder := order.Order{
		Items:      input.Items,
		TotalPrice: totalPrice,
		Status:     order.StatusNew,
		CreatedAt:  createdAt,
		History: []order.StatusChange{
			{
				Status:    order.StatusNew,
				ChangedAt: createdAt,
			},
		},
		IdempotencyKey: input.IdempotencyKey,
	}

	return s.repository.Create(ctx, newOrder)
}

func (s *OrderService) GetByID(ctx context.Context, id int64) (order.Order, error) {
	return s.repository.GetByID(ctx, id)
}

func (s *OrderService) List(ctx context.Context) ([]order.Order, error) {
	return s.repository.ListWithoutHistory(ctx)
}

func (s *OrderService) UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error) {
	if !order.IsKnownStatus(status) {
		return order.Order{}, order.ErrInvalidStatus
	}

	current, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return order.Order{}, err
	}

	if !order.IsValidTransition(current.Status, status) {
		return order.Order{}, order.ErrInvalidStatusTransition
	}

	return s.repository.UpdateStatus(ctx, id, current.Status, order.StatusChange{
		Status:    status,
		ChangedAt: now(),
	})
}

func (s *OrderService) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	current, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	return current.History, nil
}

// now has the microsecond precision of a PostgreSQL timestamp, so the response to
// a write and a later read of the same order show the same time.
func now() time.Time {
	return time.Now().UTC().Truncate(time.Microsecond)
}
