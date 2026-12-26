package handler_test

import (
	"context"
	"net"
	"testing"

	orderv1 "example.com/order-service/gen/order/v1"
	"example.com/order-service/internal/grpcx"
	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func dialOrders(t *testing.T, svc handler.OrderService) orderv1.OrderServiceClient {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpcx.NewServer(discard)
	orderv1.RegisterOrderServiceServer(server, handler.NewGRPCServer(svc))
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpcx.Dial(listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return orderv1.NewOrderServiceClient(conn)
}

func TestGRPCCreateOrder(t *testing.T) {
	client := dialOrders(t, service.NewOrderService(memory.NewOrderRepository()))
	request := &orderv1.CreateOrderRequest{
		IdempotencyKey: "checkout-1",
		Items:          []*orderv1.OrderItem{{Name: "Keyboard", Quantity: 2, Price: 150000}},
	}

	first, err := client.CreateOrder(context.Background(), request)
	require.NoError(t, err)
	assert.Equal(t, int64(300000), first.GetOrder().GetTotalPrice())
	assert.Equal(t, "new", first.GetOrder().GetStatus())

	repeated, err := client.CreateOrder(context.Background(), request)
	require.NoError(t, err)
	assert.Equal(t, first.GetOrder().GetId(), repeated.GetOrder().GetId())
}

type panickingService struct{ handler.OrderService }

func (panickingService) Create(context.Context, order.CreateOrderInput) (order.Order, error) {
	panic("password=secret")
}

func TestGRPCCreateOrderErrors(t *testing.T) {
	item := []*orderv1.OrderItem{{Name: "Keyboard", Quantity: 1, Price: 1}}
	tests := []struct {
		name        string
		service     handler.OrderService
		request     *orderv1.CreateOrderRequest
		wantCode    codes.Code
		wantMessage string
	}{
		{"no items", service.NewOrderService(memory.NewOrderRepository()), &orderv1.CreateOrderRequest{IdempotencyKey: "1"}, codes.InvalidArgument, "order must contain at least one item"},
		{"no idempotency key", service.NewOrderService(memory.NewOrderRepository()), &orderv1.CreateOrderRequest{Items: item}, codes.InvalidArgument, "idempotency_key is required"},
		{"panic", panickingService{}, &orderv1.CreateOrderRequest{IdempotencyKey: "1", Items: item}, codes.Internal, "internal server error"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := dialOrders(t, tc.service).CreateOrder(context.Background(), tc.request)
			assert.Equal(t, tc.wantCode, status.Code(err))
			assert.Equal(t, tc.wantMessage, status.Convert(err).Message())
		})
	}
}
