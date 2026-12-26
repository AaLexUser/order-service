package handler

import (
	"errors"
	"net/http"
	"strconv"

	"example.com/order-service/internal/httpx"
	"example.com/order-service/internal/order"
	"github.com/go-chi/chi/v5"
)

// @Summary Create a new order
// @Description Validates order items, calculates total price, sets initial status to new, and stores the order.
// @Tags orders
// @Accept json
// @Produce json
// @Param request body order.CreateOrderInput true "Order creation payload"
// @Success 201 {object} order.Order
// @Failure 400 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/orders [post]
func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var input order.CreateOrderInput
	if !httpx.DecodeJSON(w, r, &input) {
		return
	}

	created, err := h.service.Create(r.Context(), input)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, created)
}

// @Summary List all orders
// @Description Returns all stored orders in creation order.
// @Tags orders
// @Produce json
// @Success 200 {array} order.Order
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/orders [get]
func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	orders, err := h.service.List(r.Context())
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, orders)
}

// @Summary Get an order by ID
// @Description Returns a single order by its numeric identifier.
// @Tags orders
// @Produce json
// @Param id path int true "Order ID"
// @Success 200 {object} order.Order
// @Failure 400 {object} httpx.ErrorResponse
// @Failure 404 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/orders/{id} [get]
func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := parseOrderID(w, r)
	if !ok {
		return
	}

	found, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, found)
}

// @Summary Update order status
// @Description Transitions an order to a new status and appends a record to its status history.
// @Tags orders
// @Accept json
// @Produce json
// @Param id path int true "Order ID"
// @Param request body order.UpdateStatusInput true "Target status payload"
// @Success 200 {object} order.Order
// @Failure 400 {object} httpx.ErrorResponse
// @Failure 404 {object} httpx.ErrorResponse
// @Failure 409 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/orders/{id}/status [patch]
func (h *Handler) updateOrderStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseOrderID(w, r)
	if !ok {
		return
	}

	var input order.UpdateStatusInput
	if !httpx.DecodeJSON(w, r, &input) {
		return
	}

	updated, err := h.service.UpdateStatus(r.Context(), id, input.Status)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, updated)
}

// @Summary Get order status history
// @Description Returns the chronological status change history for an order.
// @Tags orders
// @Produce json
// @Param id path int true "Order ID"
// @Success 200 {array} order.StatusChange
// @Failure 400 {object} httpx.ErrorResponse
// @Failure 404 {object} httpx.ErrorResponse
// @Failure 500 {object} httpx.ErrorResponse
// @Failure 504 {object} httpx.ErrorResponse
// @Router /api/v1/orders/{id}/history [get]
func (h *Handler) getOrderHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := parseOrderID(w, r)
	if !ok {
		return
	}

	history, err := h.service.History(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, history)
}

func (h *Handler) writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var validationErr *order.ValidationError
	if errors.As(err, &validationErr) {
		httpx.WriteError(w, http.StatusBadRequest, validationErr.Message, "INVALID_ORDER")
		return
	}

	switch {
	case errors.Is(err, order.ErrInvalidStatus):
		httpx.WriteError(w, http.StatusBadRequest, "invalid order status", "INVALID_STATUS")
	case errors.Is(err, order.ErrOrderNotFound):
		httpx.WriteError(w, http.StatusNotFound, "order not found", "ORDER_NOT_FOUND")
	case errors.Is(err, order.ErrInvalidStatusTransition):
		httpx.WriteError(w, http.StatusConflict, "status transition is not allowed", "INVALID_STATUS_TRANSITION")
	default:
		httpx.WriteUnexpectedError(w, r, h.logger, err)
	}
}

func parseOrderID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid order id", "INVALID_ORDER_ID")
		return 0, false
	}
	return id, true
}
