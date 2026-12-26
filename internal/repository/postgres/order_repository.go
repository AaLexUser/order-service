package postgres

import (
	"context"
	"errors"
	"fmt"

	"example.com/order-service/internal/order"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type OrderRepository struct {
	pool *pgxpool.Pool
}

func NewOrderRepository(pool *pgxpool.Pool) *OrderRepository {
	return &OrderRepository{pool: pool}
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (r *OrderRepository) Create(ctx context.Context, value order.Order) (order.Order, error) {
	// BeginFunc commits if the callback returns nil and rolls back otherwise.
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO orders (status, total_price, created_at, idempotency_key)
			VALUES ($1, $2, $3, NULLIF($4, ''))
			ON CONFLICT (idempotency_key) DO NOTHING
			RETURNING id`,
			value.Status, value.TotalPrice, value.CreatedAt, value.IdempotencyKey,
		).Scan(&value.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			value, err = getByIdempotencyKey(ctx, tx, value.IdempotencyKey)
			return err
		}
		if err != nil {
			return fmt.Errorf("insert order: %w", err)
		}

		_, err = tx.CopyFrom(ctx,
			pgx.Identifier{"order_items"},
			[]string{"order_id", "position", "name", "quantity", "price"},
			pgx.CopyFromSlice(len(value.Items), func(i int) ([]any, error) {
				item := value.Items[i]
				return []any{value.ID, i + 1, item.Name, item.Quantity, item.Price}, nil
			}),
		)
		if err != nil {
			return fmt.Errorf("insert order items: %w", err)
		}

		for _, change := range value.History {
			if err := insertStatusChange(ctx, tx, value.ID, change); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return order.Order{}, err
	}
	return value, nil
}

func (r *OrderRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	return getByID(ctx, r.pool, id)
}

func (r *OrderRepository) ListWithoutHistory(ctx context.Context) ([]order.Order, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, status, total_price, created_at FROM orders ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("select orders: %w", err)
	}
	orders, err := pgx.CollectRows(rows, scanOrder)
	if err != nil {
		return nil, fmt.Errorf("select orders: %w", err)
	}

	ids := make([]int64, len(orders))
	for i := range orders {
		ids[i] = orders[i].ID
	}
	items, err := itemsByOrder(ctx, r.pool, ids)
	if err != nil {
		return nil, err
	}
	for i := range orders {
		orders[i].Items = items[orders[i].ID]
	}
	return orders, nil
}

func (r *OrderRepository) UpdateStatus(ctx context.Context, id int64, expected order.Status, change order.StatusChange) (order.Order, error) {
	var updated order.Order
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// The condition on the old status rejects the update if a concurrent request changed it first.
		tag, err := tx.Exec(ctx,
			`UPDATE orders SET status = $1 WHERE id = $2 AND status = $3`,
			change.Status, id, expected,
		)
		if err != nil {
			return fmt.Errorf("update order status: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return order.ErrInvalidStatusTransition
		}
		if err := insertStatusChange(ctx, tx, id, change); err != nil {
			return err
		}
		updated, err = getByID(ctx, tx, id)
		return err
	})
	if err != nil {
		return order.Order{}, err
	}
	return updated, nil
}

func insertStatusChange(ctx context.Context, tx pgx.Tx, orderID int64, change order.StatusChange) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO order_status_history (order_id, status, changed_at) VALUES ($1, $2, $3)`,
		orderID, change.Status, change.ChangedAt,
	)
	if err != nil {
		return fmt.Errorf("insert status change: %w", err)
	}
	return nil
}

func getByIdempotencyKey(ctx context.Context, q querier, key string) (order.Order, error) {
	var id int64
	if err := q.QueryRow(ctx, `SELECT id FROM orders WHERE idempotency_key = $1`, key).Scan(&id); err != nil {
		return order.Order{}, fmt.Errorf("select order by idempotency key: %w", err)
	}
	return getByID(ctx, q, id)
}

func getByID(ctx context.Context, q querier, id int64) (order.Order, error) {
	rows, err := q.Query(ctx, `SELECT id, status, total_price, created_at FROM orders WHERE id = $1`, id)
	if err != nil {
		return order.Order{}, fmt.Errorf("select order: %w", err)
	}
	found, err := pgx.CollectExactlyOneRow(rows, scanOrder)
	if errors.Is(err, pgx.ErrNoRows) {
		return order.Order{}, order.ErrOrderNotFound
	}
	if err != nil {
		return order.Order{}, fmt.Errorf("select order: %w", err)
	}

	items, err := itemsByOrder(ctx, q, []int64{id})
	if err != nil {
		return order.Order{}, err
	}
	found.Items = items[id]

	rows, err = q.Query(ctx, `SELECT status, changed_at FROM order_status_history WHERE order_id = $1 ORDER BY id`, id)
	if err != nil {
		return order.Order{}, fmt.Errorf("select status history: %w", err)
	}
	found.History, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (order.StatusChange, error) {
		var change order.StatusChange
		err := row.Scan(&change.Status, &change.ChangedAt)
		change.ChangedAt = change.ChangedAt.UTC()
		return change, err
	})
	if err != nil {
		return order.Order{}, fmt.Errorf("select status history: %w", err)
	}
	return found, nil
}

func scanOrder(row pgx.CollectableRow) (order.Order, error) {
	var value order.Order
	err := row.Scan(&value.ID, &value.Status, &value.TotalPrice, &value.CreatedAt)
	value.CreatedAt = value.CreatedAt.UTC()
	return value, err
}

func itemsByOrder(ctx context.Context, q querier, orderIDs []int64) (map[int64][]order.Item, error) {
	rows, err := q.Query(ctx, `
		SELECT order_id, name, quantity, price
		FROM order_items
		WHERE order_id = ANY($1)
		ORDER BY order_id, position`, orderIDs)
	if err != nil {
		return nil, fmt.Errorf("select order items: %w", err)
	}

	result := make(map[int64][]order.Item, len(orderIDs))
	var orderID int64
	var item order.Item
	_, err = pgx.ForEachRow(rows, []any{&orderID, &item.Name, &item.Quantity, &item.Price}, func() error {
		result[orderID] = append(result[orderID], item)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("select order items: %w", err)
	}
	return result, nil
}
