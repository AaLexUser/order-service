package main

import (
	"context"
	"log/slog"
	"time"

	cartv1 "example.com/order-service/gen/cart/v1"
	catalogv1 "example.com/order-service/gen/catalog/v1"
	orderv1 "example.com/order-service/gen/order/v1"
	"example.com/order-service/internal/cart"
	"example.com/order-service/internal/config"
	"example.com/order-service/internal/db"
	"example.com/order-service/internal/grpcx"
	"example.com/order-service/internal/server"
)

func main() {
	server.Main(run)
}

func run(ctx context.Context, logger *slog.Logger) error {
	var env config.Env
	databaseConfig := db.ConfigFromEnv(&env)
	grpcAddress := env.String("GRPC_ADDR", ":9092")
	catalogAddress := env.String("CATALOG_GRPC_ADDR", "localhost:9091")
	orderAddress := env.String("ORDER_GRPC_ADDR", "localhost:9090")
	shutdownTimeout := env.PositiveDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
	if err := env.Err(); err != nil {
		return err
	}

	pool, err := db.Connect(ctx, databaseConfig)
	if err != nil {
		return err
	}
	defer pool.Close()

	catalogConn, err := grpcx.Dial(catalogAddress)
	if err != nil {
		return err
	}
	defer catalogConn.Close()
	orderConn, err := grpcx.Dial(orderAddress)
	if err != nil {
		return err
	}
	defer orderConn.Close()

	cartService := cart.NewService(
		cart.NewPostgresRepository(pool),
		catalogv1.NewCatalogServiceClient(catalogConn),
		orderv1.NewOrderServiceClient(orderConn),
	)
	grpcHandler := grpcx.NewServer(logger)
	cartv1.RegisterCartServiceServer(grpcHandler, cart.NewServer(cartService))
	grpcServer, err := server.NewGRPC(grpcAddress, grpcHandler)
	if err != nil {
		return err
	}

	logger.Info("starting cart service", slog.String("grpc_address", grpcAddress))
	return server.Run(ctx, logger, shutdownTimeout, grpcServer)
}
