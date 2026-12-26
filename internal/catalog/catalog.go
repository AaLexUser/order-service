package catalog

import (
	"context"
	"fmt"

	catalogv1 "example.com/order-service/gen/catalog/v1"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Product struct {
	ID    int64
	Name  string
	Price int64
}

type Repository interface {
	List(ctx context.Context) ([]Product, error)
	FindByIDs(ctx context.Context, ids []int64) ([]Product, error)
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) List(ctx context.Context) ([]Product, error) {
	return r.query(ctx, `SELECT id, name, price FROM products ORDER BY id`)
}

func (r *PostgresRepository) FindByIDs(ctx context.Context, ids []int64) ([]Product, error) {
	return r.query(ctx, `SELECT id, name, price FROM products WHERE id = ANY($1) ORDER BY id`, ids)
}

func (r *PostgresRepository) query(ctx context.Context, sql string, args ...any) ([]Product, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("select products: %w", err)
	}
	products, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Product])
	if err != nil {
		return nil, fmt.Errorf("select products: %w", err)
	}
	return products, nil
}

type Server struct {
	catalogv1.UnimplementedCatalogServiceServer
	repository Repository
}

func NewServer(repository Repository) *Server {
	return &Server{repository: repository}
}

func (s *Server) ListProducts(ctx context.Context, _ *catalogv1.ListProductsRequest) (*catalogv1.ListProductsResponse, error) {
	products, err := s.repository.List(ctx)
	if err != nil {
		return nil, err
	}
	return &catalogv1.ListProductsResponse{Products: toProto(products)}, nil
}

func (s *Server) BatchGetProducts(ctx context.Context, req *catalogv1.BatchGetProductsRequest) (*catalogv1.BatchGetProductsResponse, error) {
	products, err := s.repository.FindByIDs(ctx, req.GetIds())
	if err != nil {
		return nil, err
	}
	return &catalogv1.BatchGetProductsResponse{Products: toProto(products)}, nil
}

func toProto(products []Product) []*catalogv1.Product {
	result := make([]*catalogv1.Product, len(products))
	for i, product := range products {
		result[i] = &catalogv1.Product{Id: product.ID, Name: product.Name, Price: product.Price}
	}
	return result
}
