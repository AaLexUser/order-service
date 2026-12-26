package cart

import (
	"context"
	"errors"

	cartv1 "example.com/order-service/gen/cart/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	cartv1.UnimplementedCartServiceServer
	service *Service
}

func NewServer(service *Service) *Server {
	return &Server{service: service}
}

func (s *Server) GetCart(ctx context.Context, req *cartv1.GetCartRequest) (*cartv1.GetCartResponse, error) {
	cart, err := s.service.Get(ctx, req.GetUserId())
	if err != nil {
		return nil, toStatus(err)
	}
	return &cartv1.GetCartResponse{Cart: toProto(cart)}, nil
}

func (s *Server) SetItem(ctx context.Context, req *cartv1.SetItemRequest) (*cartv1.SetItemResponse, error) {
	line := Line{ProductID: req.GetProductId(), Quantity: req.GetQuantity()}
	cart, err := s.service.SetItem(ctx, req.GetUserId(), line)
	if err != nil {
		return nil, toStatus(err)
	}
	return &cartv1.SetItemResponse{Cart: toProto(cart)}, nil
}

func (s *Server) RemoveItem(ctx context.Context, req *cartv1.RemoveItemRequest) (*cartv1.RemoveItemResponse, error) {
	cart, err := s.service.RemoveItem(ctx, req.GetUserId(), req.GetProductId())
	if err != nil {
		return nil, toStatus(err)
	}
	return &cartv1.RemoveItemResponse{Cart: toProto(cart)}, nil
}

func (s *Server) Checkout(ctx context.Context, req *cartv1.CheckoutRequest) (*cartv1.CheckoutResponse, error) {
	created, err := s.service.Checkout(ctx, req.GetUserId())
	if err != nil {
		return nil, toStatus(err)
	}
	return &cartv1.CheckoutResponse{Order: created}, nil
}

func toStatus(err error) error {
	switch {
	case errors.Is(err, ErrProductNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, ErrInvalidQuantity):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ErrEmptyCart):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return err
	}
}

func toProto(cart Cart) *cartv1.Cart {
	message := &cartv1.Cart{TotalPrice: cart.TotalPrice}
	for _, item := range cart.Items {
		message.Items = append(message.Items, &cartv1.CartItem{
			ProductId: item.ProductID,
			Name:      item.Name,
			Quantity:  item.Quantity,
			Price:     item.Price,
		})
	}
	return message
}
