package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"example.com/order-service/internal/order"
	"github.com/go-chi/chi/v5/middleware"
)

type errorResponse struct {
	Error string `json:"error" binding:"required"` // Описание ошибки.
	Code  string `json:"code" binding:"required"`  // Машиночитаемый код ошибки.
}

func (h *Handler) writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, order.ErrInvalidOrder):
		writeError(w, http.StatusBadRequest, "INVALID_ORDER", order.ErrInvalidOrder.Error())
	case errors.Is(err, order.ErrInvalidStatus):
		writeError(w, http.StatusBadRequest, "INVALID_STATUS", order.ErrInvalidStatus.Error())
	case errors.Is(err, order.ErrOrderNotFound):
		writeError(w, http.StatusNotFound, "ORDER_NOT_FOUND", order.ErrOrderNotFound.Error())
	case errors.Is(err, order.ErrInvalidStatusTransition):
		writeError(w, http.StatusConflict, "INVALID_STATUS_TRANSITION", order.ErrInvalidStatusTransition.Error())
	default:
		h.logger.ErrorContext(r.Context(), "order service error",
			slog.String("request_id", middleware.GetReqID(r.Context())), slog.Any("error", err))
		writeInternalError(w)
	}
}

func writeInternalError(w http.ResponseWriter) {
	writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorResponse{Error: message, Code: code})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
