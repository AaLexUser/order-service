package httpx_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/order-service/internal/httpx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoggingWritesRequiredFields(t *testing.T) {
	tests := []struct {
		name     string
		received string
		keep     bool
	}{
		{"client request ID", "demo-1", true},
		{"missing request ID", "", false},
		{"request ID that gRPC metadata cannot carry", "идентификатор", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			router := httpx.NewRouter(slog.New(slog.NewJSONHandler(&output, nil)), time.Second, "swagger")
			request := httptest.NewRequest(http.MethodGet, "/health", nil)
			request.Header.Set("X-Request-ID", tc.received)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			var record map[string]any
			require.NoError(t, json.Unmarshal(output.Bytes(), &record))
			assert.Equal(t, "GET", record["method"])
			assert.Equal(t, "/health", record["path"])
			assert.EqualValues(t, 200, record["status"])
			assert.Contains(t, record, "duration")
			assert.NotEmpty(t, record["request_id"])
			assert.Equal(t, recorder.Header().Get("X-Request-ID"), record["request_id"])
			assert.Equal(t, tc.keep, record["request_id"] == tc.received)
		})
	}
}
