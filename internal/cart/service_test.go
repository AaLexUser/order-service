package cart_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"testing"

	catalogv1 "example.com/order-service/gen/catalog/v1"
	orderv1 "example.com/order-service/gen/order/v1"
	"example.com/order-service/internal/cart"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const userID = 7

type fakeRepository struct {
	lines         map[int64]int64
	revision      int
	errAfterOrder error
}

func (r *fakeRepository) Get(context.Context, int64) (cart.Snapshot, error) {
	snapshot := cart.Snapshot{Revision: strconv.Itoa(r.revision)}
	for _, id := range slices.Sorted(maps.Keys(r.lines)) {
		snapshot.Lines = append(snapshot.Lines, cart.Line{ProductID: id, Quantity: r.lines[id]})
	}
	return snapshot, nil
}

func (r *fakeRepository) SetItem(_ context.Context, _ int64, line cart.Line) error {
	r.lines[line.ProductID] = line.Quantity
	r.revision++
	return nil
}

func (r *fakeRepository) RemoveItem(_ context.Context, _, productID int64) error {
	delete(r.lines, productID)
	r.revision++
	return nil
}

func (r *fakeRepository) CheckoutLocked(ctx context.Context, userID int64, order func(cart.Snapshot) error) error {
	snapshot, _ := r.Get(ctx, userID)
	if err := order(snapshot); err != nil {
		return err
	}
	if r.errAfterOrder != nil {
		return r.errAfterOrder
	}
	clear(r.lines)
	return nil
}

type fakeCatalog struct {
	catalogv1.CatalogServiceClient
	products []*catalogv1.Product
}

func (c fakeCatalog) BatchGetProducts(_ context.Context, req *catalogv1.BatchGetProductsRequest, _ ...grpc.CallOption) (*catalogv1.BatchGetProductsResponse, error) {
	response := &catalogv1.BatchGetProductsResponse{}
	for _, product := range c.products {
		if slices.Contains(req.GetIds(), product.GetId()) {
			response.Products = append(response.Products, product)
		}
	}
	return response, nil
}

type fakeOrders struct {
	created map[string]*orderv1.Order
	err     error
}

func (o *fakeOrders) CreateOrder(_ context.Context, req *orderv1.CreateOrderRequest, _ ...grpc.CallOption) (*orderv1.CreateOrderResponse, error) {
	if o.err != nil {
		return nil, o.err
	}
	if o.created[req.GetIdempotencyKey()] == nil {
		o.created[req.GetIdempotencyKey()] = &orderv1.Order{Id: int64(len(o.created) + 1), Items: req.GetItems()}
	}
	return &orderv1.CreateOrderResponse{Order: o.created[req.GetIdempotencyKey()]}, nil
}

func newService(lines map[int64]int64) (*cart.Service, *fakeRepository, *fakeOrders) {
	repository := &fakeRepository{lines: lines}
	orders := &fakeOrders{created: map[string]*orderv1.Order{}}
	products := fakeCatalog{products: []*catalogv1.Product{
		{Id: 1, Name: "Keyboard", Price: 150000},
		{Id: 2, Name: "Mouse", Price: 70000},
	}}
	return cart.NewService(repository, products, orders), repository, orders
}

func TestSetItem(t *testing.T) {
	tests := []struct {
		name      string
		line      cart.Line
		wantErr   error
		wantTotal int64
	}{
		{"new product", cart.Line{ProductID: 2, Quantity: 3}, nil, 360000},
		{"replace quantity", cart.Line{ProductID: 1, Quantity: 5}, nil, 750000},
		{"largest quantity", cart.Line{ProductID: 1, Quantity: cart.MaxQuantity}, nil, 150000000},
		{"zero quantity", cart.Line{ProductID: 1, Quantity: 0}, cart.ErrInvalidQuantity, 0},
		{"too many", cart.Line{ProductID: 1, Quantity: cart.MaxQuantity + 1}, cart.ErrInvalidQuantity, 0},
		{"unknown product", cart.Line{ProductID: 99, Quantity: 1}, cart.ErrProductNotFound, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, repository, _ := newService(map[int64]int64{1: 1})

			got, err := svc.SetItem(context.Background(), userID, tc.line)

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				assert.Equal(t, map[int64]int64{1: 1}, repository.lines)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantTotal, got.TotalPrice)
		})
	}
}

func TestCheckoutCreatesOrderAndEmptiesCart(t *testing.T) {
	svc, repository, orders := newService(map[int64]int64{1: 2, 2: 1})

	created, err := svc.Checkout(context.Background(), userID)

	require.NoError(t, err)
	require.Len(t, created.GetItems(), 2)
	assert.Equal(t, "Keyboard", created.GetItems()[0].GetName())
	assert.Equal(t, int64(2), created.GetItems()[0].GetQuantity())
	assert.Equal(t, int64(150000), created.GetItems()[0].GetPrice())
	assert.Empty(t, repository.lines)
	assert.Len(t, orders.created, 1)

	_, err = svc.Checkout(context.Background(), userID)
	require.ErrorIs(t, err, cart.ErrEmptyCart)
}

func TestCheckoutKeepsCartWhenOrderFails(t *testing.T) {
	svc, repository, orders := newService(map[int64]int64{1: 2})
	orders.err = status.Error(codes.Unavailable, "order service is down")

	_, err := svc.Checkout(context.Background(), userID)

	require.Equal(t, codes.Unavailable, status.Code(err))
	assert.Equal(t, map[int64]int64{1: 2}, repository.lines)
}

func TestCheckoutRetryDoesNotDuplicateOrder(t *testing.T) {
	svc, repository, orders := newService(map[int64]int64{1: 2})
	repository.errAfterOrder = errors.New("database connection lost")

	_, err := svc.Checkout(context.Background(), userID)
	require.Error(t, err)
	require.Len(t, orders.created, 1)

	repository.errAfterOrder = nil
	created, err := svc.Checkout(context.Background(), userID)
	require.NoError(t, err)
	assert.Equal(t, int64(1), created.GetId())
	assert.Len(t, orders.created, 1)
	assert.Empty(t, repository.lines)
}
