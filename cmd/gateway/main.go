package main

import (
	"context"
	"log/slog"
	"time"

	cartv1 "example.com/order-service/gen/cart/v1"
	catalogv1 "example.com/order-service/gen/catalog/v1"
	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/config"
	"example.com/order-service/internal/db"
	"example.com/order-service/internal/gateway"
	"example.com/order-service/internal/grpcx"
	"example.com/order-service/internal/server"
)

// @title Customer Gateway API
// @version 1.0
// @description Registration, product catalog, cart and checkout. Cart requests need a token from POST /api/v1/auth/login.
// @BasePath /
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Enter the word Bearer, a space and the access token.
func main() {
	server.Main(run)
}

func run(ctx context.Context, logger *slog.Logger) error {
	var env config.Env
	databaseConfig := db.ConfigFromEnv(&env)
	httpAddress := env.String("HTTP_ADDR", ":8081")
	catalogAddress := env.String("CATALOG_GRPC_ADDR", "localhost:9091")
	cartAddress := env.String("CART_GRPC_ADDR", "localhost:9092")
	jwtSecret := env.Required("JWT_SECRET")
	jwtTTL := env.PositiveDuration("JWT_TTL", time.Hour)
	requestTimeout := env.PositiveDuration("REQUEST_TIMEOUT", 5*time.Second)
	shutdownTimeout := env.PositiveDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
	if err := env.Err(); err != nil {
		return err
	}
	tokens, err := auth.NewTokenManager(jwtSecret, jwtTTL)
	if err != nil {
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
	cartConn, err := grpcx.Dial(cartAddress)
	if err != nil {
		return err
	}
	defer cartConn.Close()

	router := gateway.NewRouter(
		auth.NewService(auth.NewPostgresRepository(pool), tokens),
		tokens,
		catalogv1.NewCatalogServiceClient(catalogConn),
		cartv1.NewCartServiceClient(cartConn),
		logger,
		requestTimeout,
	)
	httpServer, err := server.NewHTTP(httpAddress, router)
	if err != nil {
		return err
	}

	logger.Info("starting gateway", slog.String("http_address", httpAddress))
	return server.Run(ctx, logger, shutdownTimeout, httpServer)
}
