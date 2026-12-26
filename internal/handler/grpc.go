package handler

import (
	"context"
	"errors"

	orderv1 "example.com/order-service/gen/order/v1"
	"example.com/order-service/internal/order"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type GRPCServer struct {
	orderv1.UnimplementedOrderServiceServer
	service OrderService
}

func NewGRPCServer(service OrderService) *GRPCServer {
	return &GRPCServer{service: service}
}

func (s *GRPCServer) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	if req.GetIdempotencyKey() == "" {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key is required")
	}

	input := order.CreateOrderInput{IdempotencyKey: req.GetIdempotencyKey()}
	for _, item := range req.GetItems() {
		input.Items = append(input.Items, order.Item{
			Name:     item.GetName(),
			Quantity: int(item.GetQuantity()),
			Price:    item.GetPrice(),
		})
	}

	created, err := s.service.Create(ctx, input)
	var validationErr *order.ValidationError
	if errors.As(err, &validationErr) {
		return nil, status.Error(codes.InvalidArgument, validationErr.Message)
	}
	if err != nil {
		return nil, err
	}

	message := &orderv1.Order{
		Id:         created.ID,
		TotalPrice: created.TotalPrice,
		Status:     string(created.Status),
		CreatedAt:  timestamppb.New(created.CreatedAt),
	}
	for _, item := range created.Items {
		message.Items = append(message.Items, &orderv1.OrderItem{
			Name:     item.Name,
			Quantity: int64(item.Quantity),
			Price:    item.Price,
		})
	}
	return &orderv1.CreateOrderResponse{Order: message}, nil
}
