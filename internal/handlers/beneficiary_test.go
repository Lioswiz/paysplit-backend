package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	db "paysplit/internal/database/sqlc"
)

func TestBeneficiaryEndpointsRequireUser(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()

	handler := NewBeneficiaryHandler(nil)
	handler.Register(
		router.Group("/api/v1/beneficiaries"),
	)

	tests := []struct {
		method string
		path   string
	}{
		{"POST", "/api/v1/beneficiaries"},
		{"GET", "/api/v1/beneficiaries"},
		{"GET", "/api/v1/beneficiaries/test-id"},
		{"PATCH", "/api/v1/beneficiaries/test-id"},
		{"DELETE", "/api/v1/beneficiaries/test-id"},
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

func TestBeneficiaryRejectsInvalidRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()

	router.Use(func(c *gin.Context) {
		c.Set("user_id", "941a83b5-2184-406a-bbe7-14c10b0874b4")
		c.Next()
	})

	handler := NewBeneficiaryHandler(nil)
	handler.Register(
		router.Group("/api/v1/beneficiaries"),
	)

	tests := []struct {
		name string
		body string
	}{
		{
			"empty details",
			`{}`,
		},
		{
			"self verification attempt",
			`{"is_verified":true}`,
		},
		{
			"recipient code injection",
			`{"recipient_code":"fake-recipient"}`,
		},
		{
			"invalid account number",
			`{"name":"Family Support","bank_name":"Zenith Bank","bank_code":"057","account_name":"Sandbox Test Account","account_number":"12345"}`,
		},
		{
			"malformed JSON",
			`{"name":`,
		},
		{
			"owner injection attempt",
			`{"user_id":"another-user"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(
				"POST",
				"/api/v1/beneficiaries",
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

func TestBeneficiaryResponseMasksAccount(t *testing.T) {
	result := beneficiaryResponse(db.Beneficiary{
		AccountNumber: "1000000001",
	})

	if result["account_number_masked"] != "******0001" {
		t.Fatal("Account number was not masked correctly")
	}

	if _, exists := result["account_number"]; exists {
		t.Fatal("Full account number exposed")
	}

	if _, exists := result["recipient_code"]; exists {
		t.Fatal("Internal recipient code exposed")
	}
}
