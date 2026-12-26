package gateway_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	cartv1 "example.com/order-service/gen/cart/v1"
	catalogv1 "example.com/order-service/gen/catalog/v1"
	orderv1 "example.com/order-service/gen/order/v1"
	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/gateway"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type memoryUsers map[string]auth.User

func (m memoryUsers) Create(_ context.Context, username, hash string) (auth.User, error) {
	if _, exists := m[username]; exists {
		return auth.User{}, auth.ErrUsernameTaken
	}
	m[username] = auth.User{ID: int64(len(m) + 1), Username: username, PasswordHash: hash}
	return m[username], nil
}

func (m memoryUsers) FindByUsername(_ context.Context, username string) (auth.User, error) {
	user, exists := m[username]
	if !exists {
		return auth.User{}, auth.ErrUserNotFound
	}
	return user, nil
}

type fakeCatalog struct {
	catalogv1.CatalogServiceClient
}

func (fakeCatalog) ListProducts(context.Context, *catalogv1.ListProductsRequest, ...grpc.CallOption) (*catalogv1.ListProductsResponse, error) {
	return &catalogv1.ListProductsResponse{Products: []*catalogv1.Product{{Id: 1, Name: "Keyboard", Price: 150000}}}, nil
}

type fakeCart struct {
	cartv1.CartServiceClient
	err    error
	userID int64
}

func (c *fakeCart) GetCart(_ context.Context, req *cartv1.GetCartRequest, _ ...grpc.CallOption) (*cartv1.GetCartResponse, error) {
	c.userID = req.GetUserId()
	return &cartv1.GetCartResponse{Cart: &cartv1.Cart{}}, c.err
}

func (c *fakeCart) SetItem(_ context.Context, req *cartv1.SetItemRequest, _ ...grpc.CallOption) (*cartv1.SetItemResponse, error) {
	item := &cartv1.CartItem{ProductId: req.GetProductId(), Name: "Keyboard", Quantity: req.GetQuantity(), Price: 150000}
	return &cartv1.SetItemResponse{Cart: &cartv1.Cart{Items: []*cartv1.CartItem{item}, TotalPrice: 150000 * req.GetQuantity()}}, c.err
}

func (c *fakeCart) Checkout(context.Context, *cartv1.CheckoutRequest, ...grpc.CallOption) (*cartv1.CheckoutResponse, error) {
	return &cartv1.CheckoutResponse{Order: &orderv1.Order{
		Id:         5,
		Items:      []*orderv1.OrderItem{{Name: "Keyboard", Quantity: 2, Price: 150000}},
		TotalPrice: 300000,
		Status:     "new",
		CreatedAt:  timestamppb.New(time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)),
	}}, c.err
}

func newGateway(t *testing.T, cart *fakeCart) (http.Handler, *auth.TokenManager) {
	t.Helper()
	tokens, err := auth.NewTokenManager("unit-test-secret-with-32-characters", time.Hour)
	require.NoError(t, err)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return gateway.NewRouter(auth.NewService(memoryUsers{}, tokens), tokens, fakeCatalog{}, cart, logger, 5*time.Second), tokens
}

func send(api http.Handler, method, path, body, authorization string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", authorization)
	recorder := httptest.NewRecorder()
	api.ServeHTTP(recorder, request)
	return recorder
}

func TestRegisterLoginAndUseCart(t *testing.T) {
	cart := &fakeCart{}
	api, _ := newGateway(t, cart)
	const credentials = `{"username":"alice","password":"correct-horse"}`

	registered := send(api, http.MethodPost, "/api/v1/auth/register", credentials, "")
	require.Equal(t, http.StatusCreated, registered.Code)
	assert.JSONEq(t, `{"id":1,"username":"alice"}`, registered.Body.String())

	loggedIn := send(api, http.MethodPost, "/api/v1/auth/login", credentials, "")
	require.Equal(t, http.StatusOK, loggedIn.Code)
	var token struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int    `json:"expires_in"`
	}
	require.NoError(t, json.Unmarshal(loggedIn.Body.Bytes(), &token))
	assert.Equal(t, "Bearer", token.TokenType)
	assert.Equal(t, 3600, token.ExpiresIn)

	got := send(api, http.MethodGet, "/api/v1/cart", "", "Bearer "+token.AccessToken)
	require.Equal(t, http.StatusOK, got.Code)
	assert.JSONEq(t, `{"items":[],"total_price":0}`, got.Body.String())
	assert.Equal(t, int64(1), cart.userID)
}

func TestResponses(t *testing.T) {
	const credentials = `{"username":"alice","password":"correct-horse"}`
	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		anonymous  bool
		cartErr    error
		wantStatus int
		wantBody   string
	}{
		{"products are public", http.MethodGet, "/api/v1/products", "", true, nil, 200, `[{"id":1,"name":"Keyboard","price":150000}]`},
		{"set item", http.MethodPut, "/api/v1/cart/items/1", `{"quantity":2}`, false, nil, 200, `{"items":[{"product_id":1,"name":"Keyboard","quantity":2,"price":150000}],"total_price":300000}`},
		{"checkout uses the order contract", http.MethodPost, "/api/v1/cart/checkout", "", false, nil, 201, `{"id":5,"items":[{"name":"Keyboard","quantity":2,"price":150000}],"total_price":300000,"status":"new","created_at":"2026-12-26T10:00:00Z"}`},
		{"cart without token", http.MethodGet, "/api/v1/cart", "", true, nil, 401, `{"error":"valid bearer token is required","code":"UNAUTHORIZED"}`},
		{"checkout without token", http.MethodPost, "/api/v1/cart/checkout", "", true, nil, 401, `{"error":"valid bearer token is required","code":"UNAUTHORIZED"}`},
		{"invalid product ID", http.MethodPut, "/api/v1/cart/items/abc", `{"quantity":2}`, false, nil, 400, `{"error":"invalid product id","code":"INVALID_ARGUMENT"}`},
		{"short password", http.MethodPost, "/api/v1/auth/register", `{"username":"bob","password":"short"}`, true, nil, 400, `{"error":"password must contain 8 to 72 bytes","code":"INVALID_ARGUMENT"}`},
		{"taken username", http.MethodPost, "/api/v1/auth/register", credentials, true, nil, 409, `{"error":"username is already taken","code":"USERNAME_TAKEN"}`},
		{"wrong password", http.MethodPost, "/api/v1/auth/login", `{"username":"alice","password":"wrong-password"}`, true, nil, 401, `{"error":"invalid username or password","code":"INVALID_CREDENTIALS"}`},
		{"invalid quantity", http.MethodPut, "/api/v1/cart/items/1", `{"quantity":0}`, false, status.Error(codes.InvalidArgument, "quantity must be between 1 and 1000"), 400, `{"error":"quantity must be between 1 and 1000","code":"INVALID_ARGUMENT"}`},
		{"unknown product", http.MethodPut, "/api/v1/cart/items/9", `{"quantity":1}`, false, status.Error(codes.NotFound, "product not found"), 404, `{"error":"product not found","code":"NOT_FOUND"}`},
		{"empty cart", http.MethodPost, "/api/v1/cart/checkout", "", false, status.Error(codes.FailedPrecondition, "cart is empty"), 409, `{"error":"cart is empty","code":"FAILED_PRECONDITION"}`},
		{"cart service is down", http.MethodGet, "/api/v1/cart", "", false, status.Error(codes.Unavailable, "dial tcp 10.0.0.5"), 503, `{"error":"service is temporarily unavailable","code":"SERVICE_UNAVAILABLE"}`},
		{"cart service is slow", http.MethodGet, "/api/v1/cart", "", false, status.Error(codes.DeadlineExceeded, "deadline"), 504, `{"error":"request timed out","code":"REQUEST_TIMEOUT"}`},
		{"internal error", http.MethodGet, "/api/v1/cart", "", false, status.Error(codes.Internal, "secret"), 500, `{"error":"internal server error","code":"INTERNAL_ERROR"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api, tokens := newGateway(t, &fakeCart{err: tc.cartErr})
			require.Equal(t, http.StatusCreated, send(api, http.MethodPost, "/api/v1/auth/register", credentials, "").Code)
			authorization := ""
			if !tc.anonymous {
				token, err := tokens.Issue(1)
				require.NoError(t, err)
				authorization = "Bearer " + token
			}

			response := send(api, tc.method, tc.path, tc.body, authorization)

			assert.Equal(t, tc.wantStatus, response.Code)
			assert.JSONEq(t, tc.wantBody, response.Body.String())
		})
	}
}

func TestSwaggerIsAvailable(t *testing.T) {
	api, _ := newGateway(t, &fakeCart{})
	assert.Equal(t, http.StatusOK, send(api, http.MethodGet, "/swagger/index.html", "", "").Code)

	response := send(api, http.MethodGet, "/swagger/doc.json", "", "")
	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), "/api/v1/cart/checkout")
}
