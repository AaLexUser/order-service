package cart_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/order-service/internal/cart"
	"example.com/order-service/internal/db/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostgresRepository(t *testing.T) {
	repository := cart.NewPostgresRepository(testdb.Connect(t, "cart"))
	ctx := context.Background()
	get := func(userID int64) cart.Snapshot {
		snapshot, err := repository.Get(ctx, userID)
		require.NoError(t, err)
		return snapshot
	}

	assert.Empty(t, get(1).Lines)

	require.NoError(t, repository.SetItem(ctx, 1, cart.Line{ProductID: 20, Quantity: 1}))
	first := get(1)
	require.NoError(t, repository.SetItem(ctx, 1, cart.Line{ProductID: 10, Quantity: 2}))
	require.NoError(t, repository.SetItem(ctx, 1, cart.Line{ProductID: 20, Quantity: 3}))
	require.NoError(t, repository.SetItem(ctx, 2, cart.Line{ProductID: 10, Quantity: 9}))
	current := get(1)
	assert.Equal(t, []cart.Line{{ProductID: 10, Quantity: 2}, {ProductID: 20, Quantity: 3}}, current.Lines)
	assert.NotEqual(t, first.Revision, current.Revision)

	require.NoError(t, repository.RemoveItem(ctx, 1, 10))
	assert.Equal(t, []cart.Line{{ProductID: 20, Quantity: 3}}, get(1).Lines)
	assert.NotEqual(t, current.Revision, get(1).Revision)
	assert.Equal(t, []cart.Line{{ProductID: 10, Quantity: 9}}, get(2).Lines, "carts of other users must not change")
}

func TestPostgresCheckoutKeepsCartWhenOrderFails(t *testing.T) {
	repository := cart.NewPostgresRepository(testdb.Connect(t, "cart"))
	ctx := context.Background()
	require.NoError(t, repository.SetItem(ctx, 1, cart.Line{ProductID: 10, Quantity: 2}))
	before, err := repository.Get(ctx, 1)
	require.NoError(t, err)
	orderErr := errors.New("order service is down")

	err = repository.CheckoutLocked(ctx, 1, func(cart.Snapshot) error { return orderErr })

	require.ErrorIs(t, err, orderErr)
	after, err := repository.Get(ctx, 1)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestPostgresCheckoutKeepsItemAddedDuringCheckout(t *testing.T) {
	repository := cart.NewPostgresRepository(testdb.Connect(t, "cart"))
	ctx := context.Background()
	ordered := cart.Line{ProductID: 10, Quantity: 2}
	added := cart.Line{ProductID: 20, Quantity: 1}
	require.NoError(t, repository.SetItem(ctx, 1, ordered))

	concurrent := make(chan error, 1)
	err := repository.CheckoutLocked(ctx, 1, func(snapshot cart.Snapshot) error {
		assert.Equal(t, []cart.Line{ordered}, snapshot.Lines)
		go func() { concurrent <- repository.SetItem(ctx, 1, added) }()
		select {
		case err := <-concurrent:
			t.Errorf("the cart changed during checkout, SetItem returned %v", err)
		case <-time.After(200 * time.Millisecond):
		}
		return nil
	})

	require.NoError(t, err)
	require.NoError(t, <-concurrent)
	after, err := repository.Get(ctx, 1)
	require.NoError(t, err)
	assert.Equal(t, []cart.Line{added}, after.Lines)
}

func TestPostgresCheckoutWithoutCartToLockCreatesNoOrder(t *testing.T) {
	repository := cart.NewPostgresRepository(testdb.Connect(t, "cart"))

	err := repository.CheckoutLocked(context.Background(), 1, func(cart.Snapshot) error {
		t.Error("order must not be created without a locked cart")
		return nil
	})

	require.ErrorIs(t, err, cart.ErrEmptyCart)
}
