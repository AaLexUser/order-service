package cart

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) Get(ctx context.Context, userID int64) (Snapshot, error) {
	return get(ctx, r.pool, userID)
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func get(ctx context.Context, q querier, userID int64) (Snapshot, error) {
	// One statement reads the revision and the lines, so they always belong to the same cart state.
	rows, err := q.Query(ctx, `
		SELECT c.revision::text, i.product_id, i.quantity
		FROM carts c
		JOIN cart_items i ON i.user_id = c.user_id
		WHERE c.user_id = $1
		ORDER BY i.product_id`, userID)
	if err != nil {
		return Snapshot{}, fmt.Errorf("select cart: %w", err)
	}

	var snapshot Snapshot
	var line Line
	_, err = pgx.ForEachRow(rows, []any{&snapshot.Revision, &line.ProductID, &line.Quantity}, func() error {
		snapshot.Lines = append(snapshot.Lines, line)
		return nil
	})
	if err != nil {
		return Snapshot{}, fmt.Errorf("select cart: %w", err)
	}
	return snapshot, nil
}

func (r *PostgresRepository) SetItem(ctx context.Context, userID int64, line Line) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO carts (user_id) VALUES ($1)
			ON CONFLICT (user_id) DO UPDATE SET revision = gen_random_uuid()`, userID)
		if err != nil {
			return fmt.Errorf("update cart revision: %w", err)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO cart_items (user_id, product_id, quantity) VALUES ($1, $2, $3)
			ON CONFLICT (user_id, product_id) DO UPDATE SET quantity = EXCLUDED.quantity`,
			userID, line.ProductID, line.Quantity)
		if err != nil {
			return fmt.Errorf("upsert cart item: %w", err)
		}
		return nil
	})
}

func (r *PostgresRepository) RemoveItem(ctx context.Context, userID, productID int64) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE carts SET revision = gen_random_uuid() WHERE user_id = $1`, userID)
		if err != nil {
			return fmt.Errorf("update cart revision: %w", err)
		}
		_, err = tx.Exec(ctx, `DELETE FROM cart_items WHERE user_id = $1 AND product_id = $2`, userID, productID)
		if err != nil {
			return fmt.Errorf("delete cart item: %w", err)
		}
		return nil
	})
}

func (r *PostgresRepository) CheckoutLocked(ctx context.Context, userID int64, order func(Snapshot) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// SetItem and RemoveItem start with an update of the same row, so they wait for this lock.
		// The lines are read by the next statement, because it sees changes committed while waiting.
		locked, err := tx.Exec(ctx, `SELECT 1 FROM carts WHERE user_id = $1 FOR UPDATE`, userID)
		if err != nil {
			return fmt.Errorf("lock cart: %w", err)
		}
		if locked.RowsAffected() == 0 {
			return ErrEmptyCart
		}
		snapshot, err := get(ctx, tx, userID)
		if err != nil {
			return err
		}
		if err := order(snapshot); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cart_items WHERE user_id = $1`, userID); err != nil {
			return fmt.Errorf("delete cart items: %w", err)
		}
		return nil
	})
}
