package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"google.golang.org/grpc"
)

type Server interface {
	Serve() error
	Shutdown(ctx context.Context) error
}

type httpServer struct {
	listener net.Listener
	server   *http.Server
}

func NewHTTP(address string, handler http.Handler) (Server, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen HTTP: %w", err)
	}
	return &httpServer{
		listener: listener,
		server: &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			IdleTimeout:       time.Minute,
		},
	}, nil
}

func (s *httpServer) Serve() error {
	if err := s.server.Serve(s.listener); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve HTTP: %w", err)
	}
	return nil
}

func (s *httpServer) Shutdown(ctx context.Context) error {
	if err := s.server.Shutdown(ctx); err != nil {
		// Close cancels the contexts of the remaining requests, which releases their database connections.
		return errors.Join(fmt.Errorf("shut down HTTP: %w", err), s.server.Close())
	}
	return nil
}

type grpcServer struct {
	listener net.Listener
	server   *grpc.Server
}

func NewGRPC(address string, server *grpc.Server) (Server, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen gRPC: %w", err)
	}
	return &grpcServer{listener: listener, server: server}, nil
}

func (s *grpcServer) Serve() error {
	if err := s.server.Serve(s.listener); err != nil {
		return fmt.Errorf("serve gRPC: %w", err)
	}
	return nil
}

func (s *grpcServer) Shutdown(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.server.GracefulStop()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		s.server.Stop()
		return fmt.Errorf("shut down gRPC: %w", ctx.Err())
	}
}

func Run(ctx context.Context, logger *slog.Logger, timeout time.Duration, servers ...Server) error {
	served := make(chan error, len(servers))
	for _, s := range servers {
		go func() { served <- s.Serve() }()
	}

	var serveErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received", slog.Duration("timeout", timeout))
	case serveErr = <-served:
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	stopped := make(chan error, len(servers))
	for _, s := range servers {
		go func() { stopped <- s.Shutdown(shutdownCtx) }()
	}
	errs := []error{serveErr}
	for range servers {
		errs = append(errs, <-stopped)
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	logger.Info("servers stopped, active requests finished")
	return nil
}
