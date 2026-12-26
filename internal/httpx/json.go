package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"example.com/order-service/internal/requestid"
)

const (
	maxBodyBytes = 1 << 20 // 1 MiB

	// 499 code for a client that disconnected before the response.
	statusClientClosedRequest = 499
)

type HealthResponse struct {
	Status string `json:"status" example:"ok"`
}

type ErrorResponse struct {
	Error string `json:"error" example:"order not found"`
	Code  string `json:"code" example:"ORDER_NOT_FOUND"`
}

func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func WriteError(w http.ResponseWriter, status int, message, code string) {
	WriteJSON(w, status, ErrorResponse{Error: message, Code: code})
}

func WriteUnexpectedError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	attrs := []any{
		slog.String("error", err.Error()),
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.String("request_id", requestid.From(r.Context())),
	}
	switch {
	case errors.Is(err, context.Canceled):
		logger.Info("request cancelled by client", attrs...)
		WriteError(w, statusClientClosedRequest, "client closed request", "CLIENT_CLOSED_REQUEST")
	case errors.Is(err, context.DeadlineExceeded):
		logger.Warn("request deadline exceeded", attrs...)
		WriteError(w, http.StatusGatewayTimeout, "request timed out", "REQUEST_TIMEOUT")
	default:
		logger.Error("internal service error", attrs...)
		writeInternalError(w)
	}
}

func writeInternalError(w http.ResponseWriter) {
	WriteError(w, http.StatusInternalServerError, "internal server error", "INTERNAL_ERROR")
}

func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	err := dec.Decode(dst)
	if err == nil && dec.Decode(&struct{}{}) == io.EOF {
		return true
	}
	WriteError(w, http.StatusBadRequest, "invalid request body", "INVALID_JSON")
	return false
}
