package main

import (
	"context"
	"log/slog"
	"time"

	orderv1 "example.com/order-service/gen/order/v1"
	"example.com/order-service/internal/config"
	"example.com/order-service/internal/db"
	"example.com/order-service/internal/grpcx"
	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/server"
	"example.com/order-service/internal/service"
)

// @title Order Service API
// @version 2.0
// @description Backend REST API service for managing orders, statuses, and status history.
// @BasePath /
func main() {
	server.Main(run)
}

func run(ctx context.Context, logger *slog.Logger) error {
	var env config.Env
	databaseConfig := db.ConfigFromEnv(&env)
	httpAddress := env.String("HTTP_ADDR", ":8080")
	grpcAddress := env.String("GRPC_ADDR", ":9090")
	requestTimeout := env.PositiveDuration("REQUEST_TIMEOUT", 5*time.Second)
	shutdownTimeout := env.PositiveDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
	if err := env.Err(); err != nil {
		return err
	}

	pool, err := db.Connect(ctx, databaseConfig)
	if err != nil {
		return err
	}
	defer func() {
		pool.Close()
		logger.Info("database pool closed")
	}()

	orderService := service.NewOrderService(postgres.NewOrderRepository(pool))

	httpServer, err := server.NewHTTP(httpAddress, handler.NewRouter(orderService, logger, requestTimeout))
	if err != nil {
		return err
	}
	grpcHandler := grpcx.NewServer(logger)
	orderv1.RegisterOrderServiceServer(grpcHandler, handler.NewGRPCServer(orderService))
	grpcServer, err := server.NewGRPC(grpcAddress, grpcHandler)
	if err != nil {
		return err
	}

	logger.Info("starting order service", slog.String("http_address", httpAddress), slog.String("grpc_address", grpcAddress))
	return server.Run(ctx, logger, shutdownTimeout, httpServer, grpcServer)
}
