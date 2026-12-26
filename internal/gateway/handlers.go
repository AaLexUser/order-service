package gateway

import (
	"errors"
	"net/http"
	"strconv"

	cartv1 "example.com/order-service/gen/cart/v1"
	catalogv1 "example.com/order-service/gen/catalog/v1"
	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/httpx"
	"example.com/order-service/internal/order"
	"github.com/go-chi/chi/v5"
)

type CredentialsRequest struct {
	Username string `json:"username" example:"alice"`
	Password string `json:"password" example:"correct-horse"`
}

type UserResponse struct {
	ID       int64  `json:"id" example:"1"`
	Username string `json:"username" example:"alice"`
}

type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type" example:"Bearer"`
	ExpiresIn   int64  `json:"expires_in" example:"3600"`
}

type ProductResponse struct {
	ID    int64  `json:"id" example:"1"`
	Name  string `json:"name" example:"Keyboard"`
	Price int64  `json:"price" example:"150000"`
}

type SetCartItemRequest struct {
	Quantity int64 `json:"quantity" example:"2"`
}

type CartItemResponse struct {
	ProductID int64  `json:"product_id" example:"1"`
	Name      string `json:"name" example:"Keyboard"`
	Quantity  int64  `json:"quantity" example:"2"`
	Price     int64  `json:"price" example:"150000"`
}

type CartResponse struct {
	Items      []CartItemResponse `json:"items"`
	TotalPrice int64              `json:"total_price" example:"300000"`
}

// @Summary Register a user
// @Tags auth
// @Accept json
// @Produce json
// @Param request body CredentialsRequest true "Username and password"
// @Success 201 {object} UserResponse
// @Failure 400 {object} httpx.ErrorResponse
// @Failure 409 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/auth/register [post]
func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var request CredentialsRequest
	if !httpx.DecodeJSON(w, r, &request) {
		return
	}
	user, err := h.auth.Register(r.Context(), request.Username, request.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidUsername), errors.Is(err, auth.ErrInvalidPassword):
		httpx.WriteError(w, http.StatusBadRequest, err.Error(), "INVALID_ARGUMENT")
	case errors.Is(err, auth.ErrUsernameTaken):
		httpx.WriteError(w, http.StatusConflict, err.Error(), "USERNAME_TAKEN")
	case err != nil:
		httpx.WriteUnexpectedError(w, r, h.logger, err)
	default:
		httpx.WriteJSON(w, http.StatusCreated, UserResponse{ID: user.ID, Username: user.Username})
	}
}

// @Summary Get an access token
// @Tags auth
// @Accept json
// @Produce json
// @Param request body CredentialsRequest true "Username and password"
// @Success 200 {object} TokenResponse
// @Failure 400 {object} httpx.ErrorResponse
// @Failure 401 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/auth/login [post]
func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var request CredentialsRequest
	if !httpx.DecodeJSON(w, r, &request) {
		return
	}
	token, err := h.auth.Login(r.Context(), request.Username, request.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, err.Error(), "INVALID_CREDENTIALS")
	case err != nil:
		httpx.WriteUnexpectedError(w, r, h.logger, err)
	default:
		httpx.WriteJSON(w, http.StatusOK, TokenResponse{
			AccessToken: token,
			TokenType:   "Bearer",
			ExpiresIn:   int64(h.tokens.TTL().Seconds()),
		})
	}
}

// @Summary List catalog products
// @Tags catalog
// @Produce json
// @Success 200 {array} ProductResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 503 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/products [get]
func (h *Handler) listProducts(w http.ResponseWriter, r *http.Request) {
	response, err := h.catalog.ListProducts(r.Context(), &catalogv1.ListProductsRequest{})
	if err != nil {
		h.writeGRPCError(w, r, err)
		return
	}
	products := make([]ProductResponse, 0, len(response.GetProducts()))
	for _, product := range response.GetProducts() {
		products = append(products, ProductResponse{ID: product.GetId(), Name: product.GetName(), Price: product.GetPrice()})
	}
	httpx.WriteJSON(w, http.StatusOK, products)
}

// @Summary Get the cart of the current user
// @Tags cart
// @Produce json
// @Security BearerAuth
// @Success 200 {object} CartResponse
// @Failure 401 {object} httpx.ErrorResponse
// @Failure 404 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 503 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/cart [get]
func (h *Handler) getCart(w http.ResponseWriter, r *http.Request, userID int64) {
	response, err := h.cart.GetCart(r.Context(), &cartv1.GetCartRequest{UserId: userID})
	h.writeCart(w, r, response.GetCart(), err)
}

// @Summary Add a product to the cart or replace its quantity
// @Tags cart
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param product_id path int true "Product ID"
// @Param request body SetCartItemRequest true "Quantity from 1 to 1000"
// @Success 200 {object} CartResponse
// @Failure 400 {object} httpx.ErrorResponse
// @Failure 401 {object} httpx.ErrorResponse
// @Failure 404 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 503 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/cart/items/{product_id} [put]
func (h *Handler) setCartItem(w http.ResponseWriter, r *http.Request, userID int64) {
	productID, ok := parseProductID(w, r)
	if !ok {
		return
	}
	var request SetCartItemRequest
	if !httpx.DecodeJSON(w, r, &request) {
		return
	}
	response, err := h.cart.SetItem(r.Context(), &cartv1.SetItemRequest{
		UserId:    userID,
		ProductId: productID,
		Quantity:  request.Quantity,
	})
	h.writeCart(w, r, response.GetCart(), err)
}

// @Summary Remove a product from the cart
// @Tags cart
// @Produce json
// @Security BearerAuth
// @Param product_id path int true "Product ID"
// @Success 200 {object} CartResponse
// @Failure 400 {object} httpx.ErrorResponse
// @Failure 401 {object} httpx.ErrorResponse
// @Failure 404 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 503 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/cart/items/{product_id} [delete]
func (h *Handler) removeCartItem(w http.ResponseWriter, r *http.Request, userID int64) {
	productID, ok := parseProductID(w, r)
	if !ok {
		return
	}
	response, err := h.cart.RemoveItem(r.Context(), &cartv1.RemoveItemRequest{UserId: userID, ProductId: productID})
	h.writeCart(w, r, response.GetCart(), err)
}

// @Summary Create an order from the cart
// @Description Uses current catalog prices, creates the order and empties the cart. Returns 409 for an empty cart.
// @Tags cart
// @Produce json
// @Security BearerAuth
// @Success 201 {object} order.Order
// @Failure 400 {object} httpx.ErrorResponse
// @Failure 401 {object} httpx.ErrorResponse
// @Failure 404 {object} httpx.ErrorResponse
// @Failure 409 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 503 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/cart/checkout [post]
func (h *Handler) checkout(w http.ResponseWriter, r *http.Request, userID int64) {
	response, err := h.cart.Checkout(r.Context(), &cartv1.CheckoutRequest{UserId: userID})
	if err != nil {
		h.writeGRPCError(w, r, err)
		return
	}
	created := response.GetOrder()
	result := order.Order{
		ID:         created.GetId(),
		TotalPrice: created.GetTotalPrice(),
		Status:     order.Status(created.GetStatus()),
		CreatedAt:  created.GetCreatedAt().AsTime(),
	}
	for _, item := range created.GetItems() {
		result.Items = append(result.Items, order.Item{Name: item.GetName(), Quantity: int(item.GetQuantity()), Price: item.GetPrice()})
	}
	httpx.WriteJSON(w, http.StatusCreated, result)
}

func (h *Handler) writeCart(w http.ResponseWriter, r *http.Request, cart *cartv1.Cart, err error) {
	if err != nil {
		h.writeGRPCError(w, r, err)
		return
	}
	response := CartResponse{Items: make([]CartItemResponse, 0, len(cart.GetItems())), TotalPrice: cart.GetTotalPrice()}
	for _, item := range cart.GetItems() {
		response.Items = append(response.Items, CartItemResponse{
			ProductID: item.GetProductId(),
			Name:      item.GetName(),
			Quantity:  item.GetQuantity(),
			Price:     item.GetPrice(),
		})
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

func parseProductID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "product_id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid product id", "INVALID_ARGUMENT")
		return 0, false
	}
	return id, true
}
