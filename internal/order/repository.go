package order

import "context"

type Repository interface {
	Create(ctx context.Context, value Order) (Order, error)
	GetByID(ctx context.Context, id int64) (Order, error)
	ListWithoutHistory(ctx context.Context) ([]Order, error)
	UpdateStatus(ctx context.Context, id int64, expected Status, change StatusChange) (Order, error)
}
