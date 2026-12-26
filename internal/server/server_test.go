package server_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"example.com/order-service/internal/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

type response struct {
	body string
	err  error
}

func startWithActiveRequest(t *testing.T, timeout time.Duration, handler http.HandlerFunc) (address string, stop func(), requested <-chan response, stopped <-chan error) {
	t.Helper()
	started := make(chan struct{})
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address = probe.Addr().String()
	require.NoError(t, probe.Close())

	httpServer, err := server.NewHTTP(address, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		handler(w, r)
	}))
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	runResult := make(chan error, 1)
	go func() { runResult <- server.Run(ctx, discard, timeout, httpServer) }()

	responses := make(chan response, 1)
	go func() {
		resp, err := http.Get("http://" + address)
		if err != nil {
			responses <- response{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		responses <- response{body: string(body), err: err}
	}()
	<-started
	return address, cancel, responses, runResult
}

func TestRunFinishesActiveRequestAndRejectsNewOnes(t *testing.T) {
	release := make(chan struct{})
	address, stop, requested, stopped := startWithActiveRequest(t, 5*time.Second, func(w http.ResponseWriter, _ *http.Request) {
		<-release
		_, _ = w.Write([]byte("done"))
	})

	stop()
	require.Eventually(t, func() bool {
		conn, err := net.Dial("tcp", address)
		if err == nil {
			_ = conn.Close()
		}
		return err != nil
	}, 2*time.Second, 10*time.Millisecond, "the server must stop accepting connections")
	select {
	case <-stopped:
		t.Fatal("the server stopped before the active request finished")
	default:
	}

	close(release)
	got := <-requested
	require.NoError(t, got.err)
	assert.Equal(t, "done", got.body)
	require.NoError(t, <-stopped)
}

func TestRunCancelsActiveRequestAfterTimeout(t *testing.T) {
	cancelled := make(chan struct{})
	_, stop, requested, stopped := startWithActiveRequest(t, 50*time.Millisecond, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		close(cancelled)
	})

	stop()

	require.ErrorIs(t, <-stopped, context.DeadlineExceeded)
	require.Error(t, (<-requested).err)
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("the request context was not cancelled")
	}
}
