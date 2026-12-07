package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

func TestSwaggerContract(t *testing.T) {
	router := testRouter(t)
	response := sendRequest(t, router, http.MethodGet, "/swagger/doc.json", "", "")
	require.Equal(t, http.StatusOK, response.Code)
	var swagger struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name     string
				In       string
				Required bool
			}
		}
		Definitions map[string]struct {
			Required []string
		}
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &swagger))

	routes, ok := router.(chi.Routes)
	require.True(t, ok, "router exposes its registered chi routes")
	var registered []string
	require.NoError(t, chi.Walk(routes, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if path == "/swagger/*" {
			for _, path := range []string{"/swagger/", "/swagger/doc.json", "/swagger/index.html", "/swagger/{asset}"} {
				registered = append(registered, method+" "+path)
			}
			return nil
		}
		registered = append(registered, method+" "+path)
		return nil
	}))

	requiredParameters := map[string][]string{
		"POST /api/v1/orders":              {"body:body"},
		"GET /api/v1/orders/{id}":          {"path:id"},
		"GET /api/v1/orders/{id}/history":  {"path:id"},
		"PATCH /api/v1/orders/{id}/status": {"path:id", "body:body"},
		"GET /swagger/{asset}":             {"path:asset"},
	}
	var documented []string
	for path, methods := range swagger.Paths {
		for method, operation := range methods {
			key := strings.ToUpper(method) + " " + path
			documented = append(documented, key)
			var required []string
			for _, parameter := range operation.Parameters {
				if parameter.Required {
					required = append(required, parameter.In+":"+parameter.Name)
				}
			}
			require.ElementsMatch(t, requiredParameters[key], required, key)
		}
	}
	require.ElementsMatch(t, registered, documented)

	for name, required := range map[string][]string{
		"handler.errorResponse":   {"code", "error"},
		"handler.healthResponse":  {"status"},
		"handler.tokenResponse":   {"access_token", "expires_in", "token_type"},
		"order.CreateOrderInput":  {"items"},
		"order.Item":              {"name", "price", "quantity"},
		"order.Order":             {"created_at", "id", "items", "status", "total_price"},
		"order.StatusChange":      {"changed_at", "status"},
		"order.UpdateStatusInput": {"status"},
	} {
		require.ElementsMatch(t, required, swagger.Definitions[name].Required, name)
	}

	response = sendRequest(t, router, http.MethodGet, "/swagger/", "", "")
	require.Equal(t, http.StatusMovedPermanently, response.Code)
	require.Equal(t, "/swagger/index.html", response.Header().Get("Location"))
	response = sendRequest(t, router, http.MethodGet, "/swagger/index.html", "", "")
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), "Swagger UI")
	response = sendRequest(t, router, http.MethodGet, "/swagger/swagger-ui.css", "", "")
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Header().Get("Content-Type"), "text/css")
}
