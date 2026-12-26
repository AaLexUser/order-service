package main

import (
	"context"
	"log/slog"
	"time"

	catalogv1 "example.com/order-service/gen/catalog/v1"
	"example.com/order-service/internal/catalog"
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
	grpcAddress := env.String("GRPC_ADDR", ":9091")
	shutdownTimeout := env.PositiveDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
	if err := env.Err(); err != nil {
		return err
	}

	pool, err := db.Connect(ctx, databaseConfig)
	if err != nil {
		return err
	}
	defer pool.Close()

	grpcHandler := grpcx.NewServer(logger)
	catalogv1.RegisterCatalogServiceServer(grpcHandler, catalog.NewServer(catalog.NewPostgresRepository(pool)))
	grpcServer, err := server.NewGRPC(grpcAddress, grpcHandler)
	if err != nil {
		return err
	}

	logger.Info("starting catalog service", slog.String("grpc_address", grpcAddress))
	return server.Run(ctx, logger, shutdownTimeout, grpcServer)
}
