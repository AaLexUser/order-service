package grpcx

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"example.com/order-service/internal/requestid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const requestIDKey = "x-request-id"

func NewServer(logger *slog.Logger) *grpc.Server {
	return grpc.NewServer(grpc.UnaryInterceptor(unaryInterceptor(logger)))
}

func unaryInterceptor(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		start := time.Now()
		var received string
		if values := metadata.ValueFromIncomingContext(ctx, requestIDKey); len(values) > 0 {
			received = values[0]
		}
		id := requestid.AcceptOrGenerate(received)

		defer func() {
			if rec := recover(); rec != nil {
				err = fmt.Errorf("panic: %v", rec)
			}
			var public error
			if err != nil {
				public = publicError(err)
			}
			attrs := []any{
				slog.String("method", info.FullMethod),
				slog.String("code", status.Code(public).String()),
				slog.Duration("duration", time.Since(start)),
				slog.String("request_id", id),
			}
			if status.Code(public) == codes.Internal {
				logger.Error("grpc request", append(attrs, slog.String("error", err.Error()))...)
			} else {
				logger.Info("grpc request", attrs...)
			}
			err = public
		}()

		return handler(requestid.With(ctx, id), req)
	}
}

func publicError(err error) error {
	if s, ok := status.FromError(err); ok {
		return s.Err()
	}
	if s := status.FromContextError(err); s.Code() != codes.Unknown {
		return status.Error(s.Code(), s.Code().String())
	}
	return status.Error(codes.Internal, "internal server error")
}

// Dial creates a client connection that forwards the request ID. The connection is established lazily.
func Dial(address string) (*grpc.ClientConn, error) {
	conn, err := grpc.NewClient(address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(forwardRequestID),
	)
	if err != nil {
		return nil, fmt.Errorf("create gRPC client for %s: %w", address, err)
	}
	return conn, nil
}

func forwardRequestID(ctx context.Context, method string, req, reply any, conn *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	if id := requestid.From(ctx); id != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, requestIDKey, id)
	}
	return invoke(ctx, method, req, reply, conn, opts...)
}
