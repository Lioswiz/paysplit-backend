package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSplitRuleEndpointsRequireUser(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()

	handler := NewSplitRuleHandler(nil)
	handler.Register(
		router.Group("/api/v1/split-rules"),
	)

	tests := []struct {
		method string
		path   string
	}{
		{"POST", "/api/v1/split-rules"},
		{"GET", "/api/v1/split-rules"},
		{"GET", "/api/v1/split-rules/test-id"},
		{"PUT", "/api/v1/split-rules/test-id"},
		{"DELETE", "/api/v1/split-rules/test-id"},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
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

func TestSplitRuleRejectsInvalidRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()

	router.Use(func(c *gin.Context) {
		c.Set("user_id",
			"11111111-1111-4111-8111-111111111111")
		c.Next()
	})

	handler := NewSplitRuleHandler(nil)
	handler.Register(
		router.Group("/api/v1/split-rules"),
	)

	tests := []struct {
		name string
		body string
	}{
		{"empty request", `{}`},
		{"malformed JSON", `{"name":`},
		{"owner injection", `{"user_id":"another-user"}`},
		{"invalid allocation", `{
			"name":"Savings",
			"destination_type":"wallet",
			"wallet_id":"22222222-2222-4222-8222-222222222222",
			"allocation_type":"percentage",
			"percentage_bps":11000,
			"priority":1
		}`},
		{"negative fixed amount", `{
			"name":"Savings",
			"destination_type":"wallet",
			"wallet_id":"22222222-2222-4222-8222-222222222222",
			"allocation_type":"fixed",
			"fixed_amount_kobo":-1000,
			"priority":1
		}`},
		{"multiple destinations", `{
			"name":"Savings",
			"destination_type":"wallet",
			"wallet_id":"22222222-2222-4222-8222-222222222222",
			"beneficiary_id":"33333333-3333-4333-8333-333333333333",
			"allocation_type":"percentage",
			"percentage_bps":2000,
			"priority":1
		}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(
				"POST",
				"/api/v1/split-rules",
				strings.NewReader(tt.body),
			)

			request.Header.Set(
				"Content-Type",
				"application/json",
			)

			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != 400 {
				t.Fatalf(
					"Expected HTTP 400, got %d",
					response.Code,
				)
			}
		})
	}
}
