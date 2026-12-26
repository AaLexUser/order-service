package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const keyboardOrder = `{"items":[{"name":"Keyboard","quantity":2,"price":150000}]}`

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func newAPI() http.Handler {
	return handler.NewRouter(service.NewOrderService(memory.NewOrderRepository()), discard, time.Second)
}

func send(api http.Handler, method, path, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	api.ServeHTTP(recorder, httptest.NewRequest(method, path, strings.NewReader(body)))
	return recorder
}

func decode[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	assert.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
	var value T
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &value), recorder.Body.String())
	return value
}

func TestOrderLifecycle(t *testing.T) {
	api := newAPI()

	created := send(api, http.MethodPost, "/api/v1/orders", keyboardOrder)
	require.Equal(t, http.StatusCreated, created.Code)
	body := decode[map[string]any](t, created)
	createdAt, ok := body["created_at"].(string)
	require.True(t, ok)
	_, err := time.Parse(time.RFC3339Nano, createdAt)
	require.NoError(t, err)
	want := map[string]any{
		"id":          float64(1),
		"items":       []any{map[string]any{"name": "Keyboard", "quantity": float64(2), "price": float64(150000)}},
		"total_price": float64(300000),
		"status":      "new",
		"created_at":  createdAt,
	}
	assert.Equal(t, want, body)

	found := send(api, http.MethodGet, "/api/v1/orders/1", "")
	require.Equal(t, http.StatusOK, found.Code)
	assert.Equal(t, want, decode[map[string]any](t, found))

	list := send(api, http.MethodGet, "/api/v1/orders", "")
	require.Equal(t, http.StatusOK, list.Code)
	assert.Equal(t, []map[string]any{want}, decode[[]map[string]any](t, list))

	for _, status := range []string{"processing", "completed"} {
		updated := send(api, http.MethodPatch, "/api/v1/orders/1/status", `{"status":"`+status+`"}`)
		require.Equal(t, http.StatusOK, updated.Code)
		want["status"] = status
		assert.Equal(t, want, decode[map[string]any](t, updated))
	}

	assertHistory := func() {
		history := send(api, http.MethodGet, "/api/v1/orders/1/history", "")
		require.Equal(t, http.StatusOK, history.Code)
		var statuses []string
		for _, change := range decode[[]map[string]string](t, history) {
			assert.NotEmpty(t, change["changed_at"])
			assert.Len(t, change, 2)
			statuses = append(statuses, change["status"])
		}
		assert.Equal(t, []string{"new", "processing", "completed"}, statuses)
	}
	assertHistory()

	rejected := send(api, http.MethodPatch, "/api/v1/orders/1/status", `{"status":"cancelled"}`)
	require.Equal(t, http.StatusConflict, rejected.Code)
	assert.JSONEq(t, `{"error":"status transition is not allowed","code":"INVALID_STATUS_TRANSITION"}`, rejected.Body.String())
	assertHistory()
}

func TestSuccessfulResponsesWithoutOrders(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{"health", "/health", `{"status":"ok"}`},
		{"empty list is an array", "/api/v1/orders", `[]`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			response := send(newAPI(), http.MethodGet, tc.path, "")
			assert.Equal(t, http.StatusOK, response.Code)
			assert.JSONEq(t, tc.want, response.Body.String())
		})
	}
}

func TestErrorResponses(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantCode   string
		wantError  string
	}{
		{"malformed JSON", http.MethodPost, "/api/v1/orders", `{"items":`, 400, "INVALID_JSON", "invalid request body"},
		{"empty body", http.MethodPost, "/api/v1/orders", ``, 400, "INVALID_JSON", "invalid request body"},
		{"wrong field type", http.MethodPost, "/api/v1/orders", `{"items":[{"name":"Keyboard","quantity":"2","price":1}]}`, 400, "INVALID_JSON", "invalid request body"},
		{"two JSON values", http.MethodPost, "/api/v1/orders", keyboardOrder + keyboardOrder, 400, "INVALID_JSON", "invalid request body"},
		{"body over limit", http.MethodPost, "/api/v1/orders", `{"items":[{"name":"` + strings.Repeat("a", 1<<20) + `"}]}`, 400, "INVALID_JSON", "invalid request body"},
		{"no items", http.MethodPost, "/api/v1/orders", `{"items":[]}`, 400, "INVALID_ORDER", "order must contain at least one item"},
		{"empty name", http.MethodPost, "/api/v1/orders", `{"items":[{"name":" ","quantity":1,"price":1}]}`, 400, "INVALID_ORDER", "item name must not be empty"},
		{"zero quantity", http.MethodPost, "/api/v1/orders", `{"items":[{"name":"Keyboard","quantity":0,"price":1}]}`, 400, "INVALID_ORDER", "item quantity must be greater than zero"},
		{"negative price", http.MethodPost, "/api/v1/orders", `{"items":[{"name":"Keyboard","quantity":1,"price":-1}]}`, 400, "INVALID_ORDER", "item price must be greater than zero"},
		{"get with text ID", http.MethodGet, "/api/v1/orders/abc", ``, 400, "INVALID_ORDER_ID", "invalid order id"},
		{"history with zero ID", http.MethodGet, "/api/v1/orders/0/history", ``, 400, "INVALID_ORDER_ID", "invalid order id"},
		{"update with negative ID", http.MethodPatch, "/api/v1/orders/-1/status", `{"status":"processing"}`, 400, "INVALID_ORDER_ID", "invalid order id"},
		{"update with malformed JSON", http.MethodPatch, "/api/v1/orders/1/status", `{`, 400, "INVALID_JSON", "invalid request body"},
		{"update to unknown status", http.MethodPatch, "/api/v1/orders/1/status", `{"status":"shipped"}`, 400, "INVALID_STATUS", "invalid order status"},
		{"get missing order", http.MethodGet, "/api/v1/orders/999", ``, 404, "ORDER_NOT_FOUND", "order not found"},
		{"history of missing order", http.MethodGet, "/api/v1/orders/999/history", ``, 404, "ORDER_NOT_FOUND", "order not found"},
		{"update missing order", http.MethodPatch, "/api/v1/orders/999/status", `{"status":"processing"}`, 404, "ORDER_NOT_FOUND", "order not found"},
		{"skip processing", http.MethodPatch, "/api/v1/orders/1/status", `{"status":"completed"}`, 409, "INVALID_STATUS_TRANSITION", "status transition is not allowed"},
		{"unknown route", http.MethodGet, "/api/v1/unknown", ``, 404, "ROUTE_NOT_FOUND", "route not found"},
		{"wrong method", http.MethodDelete, "/api/v1/orders", ``, 405, "METHOD_NOT_ALLOWED", "method not allowed"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := newAPI()
			require.Equal(t, http.StatusCreated, send(api, http.MethodPost, "/api/v1/orders", keyboardOrder).Code)

			response := send(api, tc.method, tc.path, tc.body)

			assert.Equal(t, tc.wantStatus, response.Code)
			assert.Equal(t, map[string]string{"error": tc.wantError, "code": tc.wantCode}, decode[map[string]string](t, response))
		})
	}
}

type brokenService struct {
	handler.OrderService
	list func(ctx context.Context) ([]order.Order, error)
}

func (s brokenService) List(ctx context.Context) ([]order.Order, error) {
	return s.list(ctx)
}

func TestUnexpectedFailuresHideDetails(t *testing.T) {
	tests := []struct {
		name       string
		list       func(ctx context.Context) ([]order.Order, error)
		wantStatus int
		wantCode   string
	}{
		{"storage error", func(context.Context) ([]order.Order, error) {
			return nil, errors.New("password=secret host=db")
		}, http.StatusInternalServerError, "INTERNAL_ERROR"},
		{"panic", func(context.Context) ([]order.Order, error) {
			panic("password=secret host=db")
		}, http.StatusInternalServerError, "INTERNAL_ERROR"},
		{"deadline of the request context", func(ctx context.Context) ([]order.Order, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}, http.StatusGatewayTimeout, "REQUEST_TIMEOUT"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := handler.NewRouter(brokenService{list: tc.list}, discard, 20*time.Millisecond)

			response := send(api, http.MethodGet, "/api/v1/orders", "")

			assert.Equal(t, tc.wantStatus, response.Code)
			assert.Equal(t, tc.wantCode, decode[map[string]string](t, response)["code"])
			assert.NotContains(t, response.Body.String(), "secret")
		})
	}
}

func TestSwaggerDescribesEveryRoute(t *testing.T) {
	api := newAPI()
	require.Equal(t, http.StatusOK, send(api, http.MethodGet, "/swagger/index.html", "").Code)

	response := send(api, http.MethodGet, "/swagger/doc.json", "")
	require.Equal(t, http.StatusOK, response.Code)
	var spec struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &spec))

	var operations []string
	for path, methods := range spec.Paths {
		for method := range methods {
			operations = append(operations, method+" "+path)
		}
	}
	assert.ElementsMatch(t, []string{
		"get /health",
		"post /api/v1/orders",
		"get /api/v1/orders",
		"get /api/v1/orders/{id}",
		"patch /api/v1/orders/{id}/status",
		"get /api/v1/orders/{id}/history",
	}, operations)
}
