package httpx

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	httpSwagger "github.com/swaggo/http-swagger/v2"
)

func NewRouter(logger *slog.Logger, requestTimeout time.Duration, swaggerInstance string) *chi.Mux {
	router := chi.NewRouter()
	router.Use(Logging(logger), Recovery(logger), Timeout(requestTimeout))
	router.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusNotFound, "route not found", "ROUTE_NOT_FOUND")
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusMethodNotAllowed, "method not allowed", "METHOD_NOT_ALLOWED")
	})
	router.Get("/health", health)
	router.Get("/swagger/*", httpSwagger.Handler(httpSwagger.InstanceName(swaggerInstance)))
	return router
}

// @Summary Health check
// @Description Checks whether the HTTP service is running.
// @Tags health
// @Produce json
// @Success 200 {object} httpx.HealthResponse
// @Router /health [get]
func health(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
}
