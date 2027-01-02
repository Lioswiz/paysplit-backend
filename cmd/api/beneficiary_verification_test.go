package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestBeneficiaryVerificationRegistration(t *testing.T) {

	gin.SetMode(gin.TestMode)

	cases := []struct {
		name    string
		enabled string
		mode    string
		baseURL string
		secret  string
	}{
		{
			"disabled",
			"0",
			"sandbox",
			"",
			"",
		},
		{
			"missing_switch",
			"",
			"sandbox",
			"",
			"",
		},
		{
			"invalid_switch",
			"true",
			"sandbox",
			"",
			"",
		},
		{
			"live_mode_rejected",
			"1",
			"live",
			"https://example.invalid",
			"live_sk_synthetic",
		},
		{
			"invalid_base_url",
			"1",
			"sandbox",
			"https://example.invalid",
			"sandbox_sk_synthetic",
		},
		{
			"missing_secret",
			"1",
			"sandbox",
			"https://sandbox-api-d.squadco.com",
			"",
		},
		{
			"missing_database_pool",
			"1",
			"sandbox",
			"https://sandbox-api-d.squadco.com",
			"sandbox_sk_synthetic",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			t.Setenv(
				"ENABLE_SANDBOX_BENEFICIARY_VERIFICATION",
				tc.enabled,
			)

			t.Setenv("SQUAD_MODE", tc.mode)
			t.Setenv("SQUAD_BASE_URL", tc.baseURL)
			t.Setenv("SQUAD_SECRET_KEY", tc.secret)

			router := gin.New()

			routes := router.Group(
				"/api/v1/beneficiaries",
			)

			routes.Use(func(c *gin.Context) {
				c.Set(
					"user_id",
					"00000000-0000-4000-8000-000000000001",
				)
				c.Next()
			})

			registerBeneficiaryVerification(
				routes,
				nil,
			)

			requests := []struct {
				method string
				path   string
			}{
				{
					"POST",
					"/api/v1/beneficiaries/00000000-0000-4000-8000-000000000002/verify",
				},
				{
					"GET",
					"/api/v1/beneficiaries/00000000-0000-4000-8000-000000000002/verifications",
				},
			}

			for _, request := range requests {

				req := httptest.NewRequest(
					request.method,
					request.path,
					nil,
				)

				response := httptest.NewRecorder()

				router.ServeHTTP(response, req)

				if response.Code != http.StatusServiceUnavailable {
					t.Fatalf(
						"Expected HTTP 503, got %d",
						response.Code,
					)
				}

				body := response.Body.String()

				if strings.Contains(body, "sandbox_sk_") ||
					strings.Contains(body, "live_sk_") {

					t.Fatal("Provider credentials exposed")
				}
			}
		})
	}
}

func TestBeneficiaryVerificationRegistrationRequiresUser(
	t *testing.T,
) {

	gin.SetMode(gin.TestMode)

	t.Setenv(
		"ENABLE_SANDBOX_BENEFICIARY_VERIFICATION",
		"0",
	)

	router := gin.New()

	registerBeneficiaryVerification(
		router.Group("/api/v1/beneficiaries"),
		nil,
	)

	for _, request := range []struct {
		method string
		path   string
	}{
		{
			"POST",
			"/api/v1/beneficiaries/00000000-0000-4000-8000-000000000002/verify",
		},
		{
			"GET",
			"/api/v1/beneficiaries/00000000-0000-4000-8000-000000000002/verifications",
		},
	} {

		req := httptest.NewRequest(
			request.method,
			request.path,
			nil,
		)

		response := httptest.NewRecorder()

		router.ServeHTTP(response, req)

		if response.Code != http.StatusUnauthorized {
			t.Fatalf(
				"Expected HTTP 401, got %d",
				response.Code,
			)
		}
	}
}
