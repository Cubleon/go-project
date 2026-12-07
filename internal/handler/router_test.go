package handler_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/order"
	orderrpc "example.com/order-service/internal/rpc"
	"example.com/order-service/internal/rpc/orderpb"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

const tokenPath = "/api/v1/auth/token"

type repositoryStub struct {
	getByID func(int64) (order.Order, error)
	list    func() []order.Order
}

func (repositoryStub) Create(_ context.Context, value order.Order) (order.Order, error) {
	value.ID = 1
	return value, nil
}

func (s repositoryStub) GetByID(_ context.Context, id int64) (order.Order, error) {
	return s.getByID(id)
}

func (s repositoryStub) List(_ context.Context) ([]order.Order, error) {
	return s.list(), nil
}

func (s repositoryStub) ChangeStatus(ctx context.Context, id int64, transition func(order.Order) (order.StatusChange, error)) (order.Order, error) {
	value, err := s.GetByID(ctx, id)
	if err != nil {
		return order.Order{}, err
	}
	change, err := transition(value)
	if err != nil {
		return order.Order{}, err
	}
	value.Status = change.Status
	return value, nil
}

func testRouter(t *testing.T, repository order.Repository) http.Handler {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := grpc.NewServer()
	orders := service.NewOrderService(repository)
	orderpb.RegisterOrdersServer(server, orderrpc.NewServer(orders, logger))
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		require.NoError(t, <-done)
	})
	connection, err := grpc.NewClient("passthrough:///orders",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, connection.Close()) })
	tokens, err := auth.NewTokens(strings.Repeat("a", 32),
		auth.Credentials{Username: "admin", Password: "admin-test-password"},
		auth.Credentials{Username: "reader", Password: "reader-test-password"})
	require.NoError(t, err)
	return handler.NewRouter(orderrpc.NewClient(connection), logger, tokens)
}

func sendRequest(t *testing.T, router http.Handler, method, path, body, authorization string) *httptest.ResponseRecorder {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.NotEmpty(t, response.Header().Get("X-Request-Id"))
	return response
}

func login(t *testing.T, router http.Handler, user string) string {
	t.Helper()
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+user+"-test-password"))
	response := sendRequest(t, router, http.MethodPost, tokenPath, "", basic)
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	var token struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int    `json:"expires_in"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &token))
	require.NotEmpty(t, token.AccessToken)
	require.Equal(t, "Bearer", token.TokenType)
	require.Equal(t, 900, token.ExpiresIn)
	return token.TokenType + " " + token.AccessToken
}

func TestOrderAPI(t *testing.T) {
	const orders = "/api/v1/orders"
	var current order.Order
	listedOrders := []order.Order{}
	router := testRouter(t, repositoryStub{
		getByID: func(id int64) (order.Order, error) {
			if id != current.ID {
				return order.Order{}, order.ErrOrderNotFound
			}
			return current, nil
		},
		list: func() []order.Order { return listedOrders },
	})
	admin, reader := login(t, router, "admin"), login(t, router, "reader")
	response := sendRequest(t, router, http.MethodGet, "/health", "", "")
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"status":"ok"}`, response.Body.String())
	response = sendRequest(t, router, http.MethodGet, orders, "", reader)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `[]`, response.Body.String())

	response = sendRequest(t, router, http.MethodPost, orders, `{"items":[{"name":"Mouse","quantity":2,"price":300}]}`, admin)
	require.Equal(t, http.StatusCreated, response.Code)
	require.Equal(t, "application/json", response.Header().Get("Content-Type"))
	location := response.Header().Get("Location")
	require.Equal(t, orders+"/1", location)
	createdJSON := response.Body.String()
	require.NotContains(t, createdJSON, `"history"`)
	var created order.Order
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
	require.Equal(t, order.StatusNew, created.Status)
	require.EqualValues(t, 600, created.TotalPrice)
	require.Equal(t, []order.Item{{Name: "Mouse", Quantity: 2, Price: 300}}, created.Items)
	require.False(t, created.CreatedAt.IsZero())

	current = created
	listedOrders = []order.Order{created}
	response = sendRequest(t, router, http.MethodGet, location, "", reader)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, createdJSON, response.Body.String())
	response = sendRequest(t, router, http.MethodGet, orders, "", reader)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, "["+createdJSON+"]", response.Body.String())

	response = sendRequest(t, router, http.MethodPatch, location+"/status", `{"status":"processing"}`, admin)
	require.Equal(t, http.StatusOK, response.Code)
	var updated order.Order
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &updated))
	created.Status = order.StatusProcessing
	require.Equal(t, created, updated)
	current = updated
	current.History = []order.StatusChange{
		{Status: order.StatusNew, ChangedAt: updated.CreatedAt},
		{Status: order.StatusProcessing, ChangedAt: updated.CreatedAt.Add(time.Second)},
	}
	response = sendRequest(t, router, http.MethodGet, location+"/history", "", reader)
	require.Equal(t, http.StatusOK, response.Code)
	var history []order.StatusChange
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &history))
	require.Equal(t, current.History, history)
}

func TestOrderAPIErrors(t *testing.T) {
	const orders = "/api/v1/orders"
	const location = orders + "/1"
	router := testRouter(t, repositoryStub{
		getByID: func(id int64) (order.Order, error) {
			if id != 1 {
				return order.Order{}, order.ErrOrderNotFound
			}
			return order.Order{ID: id, Status: order.StatusNew}, nil
		},
	})
	admin := login(t, router, "admin")
	cases := []struct {
		name, method, path, body, code, message string
		status                                  int
	}{
		{"malformed JSON", http.MethodPost, orders, `{`, "INVALID_JSON", "request body must contain a valid JSON object", http.StatusBadRequest},
		{"invalid items", http.MethodPost, orders, `{"items":[]}`, "INVALID_ORDER", "invalid order", http.StatusBadRequest},
		{"invalid ID", http.MethodGet, orders + "/0", "", "INVALID_ORDER_ID", "order id must be a positive integer", http.StatusBadRequest},
		{"missing order", http.MethodGet, orders + "/999", "", "ORDER_NOT_FOUND", "order not found", http.StatusNotFound},
		{"missing history", http.MethodGet, orders + "/999/history", "", "ORDER_NOT_FOUND", "order not found", http.StatusNotFound},
		{"invalid status", http.MethodPatch, location + "/status", `{"status":"shipped"}`, "INVALID_STATUS", "invalid status", http.StatusBadRequest},
		{"invalid transition", http.MethodPatch, location + "/status", `{"status":"completed"}`, "INVALID_STATUS_TRANSITION", "status transition is not allowed", http.StatusConflict},
		{"unsupported method", http.MethodDelete, location, "", "METHOD_NOT_ALLOWED", "method not allowed", http.StatusMethodNotAllowed},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			response := sendRequest(t, router, test.method, test.path, test.body, admin)
			require.Equal(t, test.status, response.Code)
			want, err := json.Marshal(map[string]string{"code": test.code, "error": test.message})
			require.NoError(t, err)
			require.JSONEq(t, string(want), response.Body.String())
		})
	}
}

func TestAuthorization(t *testing.T) {
	const orders = "/api/v1/orders"
	router := testRouter(t, nil)
	reader := login(t, router, "reader")
	badLogin := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:wrong-password"))
	cases := []struct {
		name, method, path, authorization, code, challenge string
		status                                             int
	}{
		{"missing credentials", http.MethodPost, tokenPath, "", "INVALID_CREDENTIALS", "Basic", http.StatusUnauthorized},
		{"wrong credentials", http.MethodPost, tokenPath, badLogin, "INVALID_CREDENTIALS", "Basic", http.StatusUnauthorized},
		{"missing token", http.MethodGet, orders, "", "UNAUTHORIZED", "Bearer", http.StatusUnauthorized},
		{"invalid token", http.MethodGet, orders, "Bearer invalid", "UNAUTHORIZED", "Bearer", http.StatusUnauthorized},
		{"reader cannot create", http.MethodPost, orders, reader, "FORBIDDEN", "", http.StatusForbidden},
		{"reader cannot change status", http.MethodPatch, orders + "/1/status", reader, "FORBIDDEN", "", http.StatusForbidden},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			response := sendRequest(t, router, test.method, test.path, "", test.authorization)
			require.Equal(t, test.status, response.Code)
			require.Contains(t, response.Body.String(), `"code":"`+test.code+`"`)
			challenge := response.Header().Get("WWW-Authenticate")
			if test.challenge == "" {
				require.Empty(t, challenge)
			} else {
				require.True(t, strings.HasPrefix(challenge, test.challenge+" "))
			}
		})
	}
}
