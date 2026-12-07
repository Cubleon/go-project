package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"example.com/order-service/internal/auth"
)

type tokenResponse struct {
	AccessToken string `json:"access_token" binding:"required"`
	TokenType   string `json:"token_type" binding:"required" example:"Bearer"`
	ExpiresIn   int64  `json:"expires_in" binding:"required" example:"900"`
}

// @Summary Получить токен доступа
// @Description Передайте имя и пароль через HTTP Basic. Токен действует 15 минут.
// @Tags auth
// @Produce json
// @Security BasicAuth
// @Success 200 {object} tokenResponse
// @Header 200 {string} Cache-Control "Запрет кеширования токена (no-store)"
// @Failure 401 {object} errorResponse "Неверные или отсутствующие учётные данные"
// @Header 401 {string} WWW-Authenticate "Схема Basic"
// @Failure 500 {object} errorResponse "Внутренняя ошибка"
// @Router /api/v1/auth/token [post]
func (h *Handler) issueToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	username, password, ok := r.BasicAuth()
	if !ok {
		writeCredentialsError(w)
		return
	}
	token, err := h.tokens.Issue(username, password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeCredentialsError(w)
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "issue access token", slog.Any("error", err))
		writeInternalError(w)
		return
	}
	writeJSON(w, http.StatusOK, tokenResponse{AccessToken: token, TokenType: "Bearer", ExpiresIn: int64(auth.TokenLifetime / time.Second)})
}

func writeCredentialsError(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="orders", charset="UTF-8"`)
	writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", auth.ErrInvalidCredentials.Error())
}

func (h *Handler) authenticate(required auth.Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
			if !found || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="orders"`)
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "a bearer access token is required")
				return
			}
			role, err := h.tokens.Verify(strings.TrimSpace(token))
			if err != nil {
				w.Header().Set("WWW-Authenticate", `Bearer realm="orders", error="invalid_token"`)
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", auth.ErrInvalidToken.Error())
				return
			}
			if required == auth.RoleAdmin && role != auth.RoleAdmin {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "the admin role is required")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
