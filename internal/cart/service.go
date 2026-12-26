package cart

import (
	"context"
	"errors"

	catalogv1 "example.com/order-service/gen/catalog/v1"
	orderv1 "example.com/order-service/gen/order/v1"
)

const MaxQuantity = 1000

var (
	ErrProductNotFound = errors.New("product not found")
	ErrInvalidQuantity = errors.New("quantity must be between 1 and 1000")
	ErrEmptyCart       = errors.New("cart is empty")
)

type Line struct {
	ProductID int64
	Quantity  int64
}

type Snapshot struct {
	Lines    []Line
	Revision string
}

type Item struct {
	Line
	Name  string
	Price int64
}

type Cart struct {
	Items      []Item
	TotalPrice int64
}

type Repository interface {
	Get(ctx context.Context, userID int64) (Snapshot, error)
	SetItem(ctx context.Context, userID int64, line Line) error
	RemoveItem(ctx context.Context, userID, productID int64) error
	CheckoutLocked(ctx context.Context, userID int64, order func(Snapshot) error) error
}

type Service struct {
	repository Repository
	catalog    catalogv1.CatalogServiceClient
	orders     orderv1.OrderServiceClient
}

func NewService(repository Repository, catalog catalogv1.CatalogServiceClient, orders orderv1.OrderServiceClient) *Service {
	return &Service{repository: repository, catalog: catalog, orders: orders}
}

func (s *Service) Get(ctx context.Context, userID int64) (Cart, error) {
	snapshot, err := s.repository.Get(ctx, userID)
	if err != nil {
		return Cart{}, err
	}
	return s.price(ctx, snapshot.Lines)
}

func (s *Service) SetItem(ctx context.Context, userID int64, line Line) (Cart, error) {
	if line.Quantity < 1 || line.Quantity > MaxQuantity {
		return Cart{}, ErrInvalidQuantity
	}
	if _, err := s.price(ctx, []Line{line}); err != nil {
		return Cart{}, err
	}
	if err := s.repository.SetItem(ctx, userID, line); err != nil {
		return Cart{}, err
	}
	return s.Get(ctx, userID)
}

func (s *Service) RemoveItem(ctx context.Context, userID, productID int64) (Cart, error) {
	if err := s.repository.RemoveItem(ctx, userID, productID); err != nil {
		return Cart{}, err
	}
	return s.Get(ctx, userID)
}

func (s *Service) Checkout(ctx context.Context, userID int64) (*orderv1.Order, error) {
	var created *orderv1.Order
	err := s.repository.CheckoutLocked(ctx, userID, func(snapshot Snapshot) error {
		var err error
		created, err = s.createOrder(ctx, snapshot)
		return err
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (s *Service) createOrder(ctx context.Context, snapshot Snapshot) (*orderv1.Order, error) {
	if len(snapshot.Lines) == 0 {
		return nil, ErrEmptyCart
	}
	cart, err := s.price(ctx, snapshot.Lines)
	if err != nil {
		return nil, err
	}

	request := &orderv1.CreateOrderRequest{IdempotencyKey: snapshot.Revision}
	for _, item := range cart.Items {
		request.Items = append(request.Items, &orderv1.OrderItem{
			Name:     item.Name,
			Quantity: item.Quantity,
			Price:    item.Price,
		})
	}
	response, err := s.orders.CreateOrder(ctx, request)
	if err != nil {
		return nil, err
	}
	return response.GetOrder(), nil
}

func (s *Service) price(ctx context.Context, lines []Line) (Cart, error) {
	if len(lines) == 0 {
		return Cart{}, nil
	}

	ids := make([]int64, len(lines))
	for i, line := range lines {
		ids[i] = line.ProductID
	}
	response, err := s.catalog.BatchGetProducts(ctx, &catalogv1.BatchGetProductsRequest{Ids: ids})
	if err != nil {
		return Cart{}, err
	}
	products := make(map[int64]*catalogv1.Product, len(lines))
	for _, product := range response.GetProducts() {
		products[product.GetId()] = product
	}

	var cart Cart
	for _, line := range lines {
		product, ok := products[line.ProductID]
		if !ok {
			return Cart{}, ErrProductNotFound
		}
		cart.Items = append(cart.Items, Item{Line: line, Name: product.GetName(), Price: product.GetPrice()})
		cart.TotalPrice += product.GetPrice() * line.Quantity
	}
	return cart, nil
}
