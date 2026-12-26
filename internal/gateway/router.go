package gateway

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	gatewaydocs "example.com/order-service/docs/gateway"
	cartv1 "example.com/order-service/gen/cart/v1"
	catalogv1 "example.com/order-service/gen/catalog/v1"
	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/httpx"
	"example.com/order-service/internal/requestid"
	"github.com/go-chi/chi/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Handler struct {
	auth    *auth.Service
	tokens  *auth.TokenManager
	catalog catalogv1.CatalogServiceClient
	cart    cartv1.CartServiceClient
	logger  *slog.Logger
}

func NewRouter(
	authService *auth.Service,
	tokens *auth.TokenManager,
	catalog catalogv1.CatalogServiceClient,
	cart cartv1.CartServiceClient,
	logger *slog.Logger,
	requestTimeout time.Duration,
) http.Handler {
	h := &Handler{auth: authService, tokens: tokens, catalog: catalog, cart: cart, logger: logger}
	router := httpx.NewRouter(logger, requestTimeout, gatewaydocs.SwaggerInfogateway.InstanceName())
	router.Post("/api/v1/auth/register", h.register)
	router.Post("/api/v1/auth/login", h.login)
	router.Get("/api/v1/products", h.listProducts)
	router.Route("/api/v1/cart", func(r chi.Router) {
		r.Get("/", h.authenticated(h.getCart))
		r.Put("/items/{product_id}", h.authenticated(h.setCartItem))
		r.Delete("/items/{product_id}", h.authenticated(h.removeCartItem))
		r.Post("/checkout", h.authenticated(h.checkout))
	})
	return router
}

type customerHandler func(w http.ResponseWriter, r *http.Request, userID int64)

func (h *Handler) authenticated(next customerHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		userID, err := h.tokens.Verify(token)
		if !strings.EqualFold(scheme, "Bearer") || err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			httpx.WriteError(w, http.StatusUnauthorized, "valid bearer token is required", "UNAUTHORIZED")
			return
		}
		next(w, r, userID)
	}
}

func (h *Handler) writeGRPCError(w http.ResponseWriter, r *http.Request, err error) {
	message := status.Convert(err).Message()
	switch status.Code(err) {
	case codes.InvalidArgument:
		httpx.WriteError(w, http.StatusBadRequest, message, "INVALID_ARGUMENT")
	case codes.NotFound:
		httpx.WriteError(w, http.StatusNotFound, message, "NOT_FOUND")
	case codes.FailedPrecondition:
		httpx.WriteError(w, http.StatusConflict, message, "FAILED_PRECONDITION")
	case codes.Unavailable:
		h.logger.Error("upstream service unavailable", slog.String("error", err.Error()), slog.String("request_id", requestid.From(r.Context())))
		httpx.WriteError(w, http.StatusServiceUnavailable, "service is temporarily unavailable", "SERVICE_UNAVAILABLE")
	case codes.DeadlineExceeded:
		httpx.WriteUnexpectedError(w, r, h.logger, context.DeadlineExceeded)
	case codes.Canceled:
		httpx.WriteUnexpectedError(w, r, h.logger, context.Canceled)
	default:
		httpx.WriteUnexpectedError(w, r, h.logger, err)
	}
}
