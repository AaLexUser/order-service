package server

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

func Main(run func(ctx context.Context, logger *slog.Logger) error) {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal restore the default behavior, so a second Ctrl+C stops the process at once.
	context.AfterFunc(ctx, stop)

	if err := run(ctx, logger); err != nil {
		logger.Error("service failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
}
