package handler

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	_ "example.com/order-service/docs"
	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/order"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	httpSwagger "github.com/swaggo/http-swagger/v2"
)

const ordersPath = "/api/v1/orders"

type OrderService interface {
	Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error)
	GetByID(ctx context.Context, id int64) (order.Order, error)
	List(ctx context.Context) ([]order.Order, error)
	UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error)
	History(ctx context.Context, id int64) ([]order.StatusChange, error)
}

type Handler struct {
	service OrderService
	logger  *slog.Logger
	tokens  *auth.Tokens
}

func NewRouter(service OrderService, logger *slog.Logger, tokens *auth.Tokens) http.Handler {
	h := &Handler{service: service, logger: logger, tokens: tokens}
	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(requestLoggingMiddleware(logger))
	router.Use(recoveryMiddleware(logger))

	router.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "ROUTE_NOT_FOUND", "route not found")
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPatch} {
			if router.Match(chi.NewRouteContext(), method, r.URL.EscapedPath()) {
				w.Header().Add("Allow", method)
			}
		}
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	})
	router.Get("/health", h.health)
	router.Post("/api/v1/auth/token", h.issueToken)
	reader := router.With(h.authenticate(auth.RoleReader))
	admin := router.With(h.authenticate(auth.RoleAdmin))
	admin.Post(ordersPath, h.createOrder)
	reader.Get(ordersPath, h.listOrders)
	reader.Get(ordersPath+"/{id}", h.getOrder)
	admin.Patch(ordersPath+"/{id}/status", h.updateStatus)
	reader.Get(ordersPath+"/{id}/history", h.orderHistory)

	// @Summary Перейти к Swagger UI
	// @Tags swagger
	// @Success 301 "Перенаправление на /swagger/index.html"
	// @Header 301 {string} Location "Адрес страницы Swagger UI"
	// @Router /swagger/ [get]

	// @Summary Открыть страницу Swagger UI
	// @Tags swagger
	// @Produce html
	// @Success 200 {string} string "HTML-страница"
	// @Router /swagger/index.html [get]

	// @Summary Получить спецификацию Swagger
	// @Tags swagger
	// @Produce json,plain
	// @Success 200 {object} object "Спецификация Swagger 2.0"
	// @Failure 500 {string} string "Спецификация недоступна"
	// @Router /swagger/doc.json [get]

	// @Summary Загрузить статический ресурс Swagger UI
	// @Tags swagger
	// @Produce html,plain,text/css,application/javascript,application/json,image/png,application/octet-stream
	// @Param asset path string true "Имя файла Swagger UI" example(swagger-ui.css)
	// @Success 200 {file} file
	// @Success 206 {file} file "Часть файла по заголовку Range"
	// @Failure 404 {string} string "Файл не найден"
	// @Failure 416 {string} string "Диапазон за пределами файла"
	// @Failure 500 {string} string "Не удалось прочитать файл"
	// @Router /swagger/{asset} [get]
	router.Get("/swagger/*", httpSwagger.Handler(httpSwagger.URL("/swagger/doc.json")))

	return router
}

type healthResponse struct {
	Status string `json:"status" binding:"required" example:"ok"`
}

// @Summary Проверить доступность сервиса
// @Tags health
// @Produce json
// @Success 200 {object} healthResponse
// @Failure 500 {object} errorResponse "Внутренняя ошибка"
// @Router /health [get]
func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}

// @Summary Создать заказ
// @Description Рассчитывает общую стоимость и присваивает заказу статус new.
// @Tags orders
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param body body order.CreateOrderInput true "Непустой список items. Для каждой позиции укажите непустое название (name), положительное количество (quantity) и положительную цену (price)."
// @Success 201 {object} order.Order
// @Header 201 {string} Location "Путь к созданному заказу"
// @Failure 400 {object} errorResponse "Некорректный JSON или невалидные позиции"
// @Failure 401 {object} errorResponse "Требуется действительный токен"
// @Header 401 {string} WWW-Authenticate "Схема Bearer"
// @Failure 403 {object} errorResponse "Требуется роль admin"
// @Failure 500 {object} errorResponse "Внутренняя ошибка"
// @Router /api/v1/orders [post]
func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var input order.CreateOrderInput
	if !decodeJSON(w, r, &input) {
		return
	}
	value, err := h.service.Create(r.Context(), input)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Location", ordersPath+"/"+strconv.FormatInt(value.ID, 10))
	writeJSON(w, http.StatusCreated, value)
}

// @Summary Получить список заказов в порядке создания
// @Tags orders
// @Security BearerAuth
// @Produce json
// @Success 200 {array} order.Order
// @Failure 401 {object} errorResponse "Требуется действительный токен"
// @Header 401 {string} WWW-Authenticate "Схема Bearer"
// @Failure 500 {object} errorResponse "Внутренняя ошибка"
// @Router /api/v1/orders [get]
func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	values, err := h.service.List(r.Context())
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, values)
}

// @Summary Получить заказ по идентификатору
// @Tags orders
// @Security BearerAuth
// @Produce json
// @Param id path int64 true "Идентификатор заказа" minimum(1)
// @Success 200 {object} order.Order
// @Failure 400 {object} errorResponse "Некорректный идентификатор"
// @Failure 401 {object} errorResponse "Требуется действительный токен"
// @Header 401 {string} WWW-Authenticate "Схема Bearer"
// @Failure 404 {object} errorResponse "Заказ не найден"
// @Failure 500 {object} errorResponse "Внутренняя ошибка"
// @Router /api/v1/orders/{id} [get]
func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := readOrderID(w, r)
	if !ok {
		return
	}
	value, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

// @Summary Изменить статус заказа
// @Description Из new можно перейти в processing или cancelled, из processing — в completed или cancelled.
// @Tags orders
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param id path int64 true "Идентификатор заказа" minimum(1)
// @Param body body order.UpdateStatusInput true "Новый статус заказа в обязательном поле status"
// @Success 200 {object} order.Order
// @Failure 400 {object} errorResponse "Некорректный идентификатор, JSON или статус"
// @Failure 401 {object} errorResponse "Требуется действительный токен"
// @Header 401 {string} WWW-Authenticate "Схема Bearer"
// @Failure 403 {object} errorResponse "Требуется роль admin"
// @Failure 404 {object} errorResponse "Заказ не найден"
// @Failure 409 {object} errorResponse "Переход в указанный статус недопустим"
// @Failure 500 {object} errorResponse "Внутренняя ошибка"
// @Router /api/v1/orders/{id}/status [patch]
func (h *Handler) updateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := readOrderID(w, r)
	if !ok {
		return
	}
	var input order.UpdateStatusInput
	if !decodeJSON(w, r, &input) {
		return
	}
	value, err := h.service.UpdateStatus(r.Context(), id, input.Status)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

// @Summary Получить историю статусов в хронологическом порядке
// @Description Первая запись создаётся вместе с заказом и содержит статус new.
// @Tags orders
// @Security BearerAuth
// @Produce json
// @Param id path int64 true "Идентификатор заказа" minimum(1)
// @Success 200 {array} order.StatusChange
// @Failure 400 {object} errorResponse "Некорректный идентификатор"
// @Failure 401 {object} errorResponse "Требуется действительный токен"
// @Header 401 {string} WWW-Authenticate "Схема Bearer"
// @Failure 404 {object} errorResponse "Заказ не найден"
// @Failure 500 {object} errorResponse "Внутренняя ошибка"
// @Router /api/v1/orders/{id}/history [get]
func (h *Handler) orderHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := readOrderID(w, r)
	if !ok {
		return
	}
	history, err := h.service.History(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, history)
}

func readOrderID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ORDER_ID", "order id must be a positive integer")
		return 0, false
	}
	return id, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, input any) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(input) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "request body must contain a valid JSON object")
		return false
	}
	return true
}
