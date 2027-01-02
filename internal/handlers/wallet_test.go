package handlers

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestWalletEndpointsRequireUser(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()

	handler := NewWalletHandler(nil)
	handler.Register(
		router.Group("/api/v1/wallets"),
	)

	tests := []struct {
		method string
		path   string
	}{
		{"POST", "/api/v1/wallets"},
		{"GET", "/api/v1/wallets"},
		{"GET", "/api/v1/wallets/test-id"},
		{"PATCH", "/api/v1/wallets/test-id"},
		{"DELETE", "/api/v1/wallets/test-id"},
		{"GET", "/api/v1/wallets/test-id/balance"},
		{"GET", "/api/v1/wallets/test-id/transactions"},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			request := httptest.NewRequest(
				tt.method, tt.path, nil,
			)

			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != 401 {
				t.Fatalf(
					"Expected HTTP 401, got %d",
					response.Code,
				)
			}
		})
	}
}
