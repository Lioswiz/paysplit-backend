package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSalaryPreviewRequiresAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()

	handler := NewSplitRuleHandler(nil)

	handler.Register(
		router.Group("/api/v1/split-rules"),
	)

	request := httptest.NewRequest(
		"POST",
		"/api/v1/split-rules/preview",
		strings.NewReader(`{"income_kobo":60000000}`),
	)

	request.Header.Set(
		"Content-Type",
		"application/json",
	)

	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != 401 {
		t.Fatalf(
			"Expected HTTP 401, got %d",
			response.Code,
		)
	}
}

func TestSalaryPreviewRejectsInvalidIncome(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()

	router.Use(func(c *gin.Context) {
		c.Set(
			"user_id",
			"11111111-1111-4111-8111-111111111111",
		)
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
		{"zero income", `{"income_kobo":0}`},
		{"negative income", `{"income_kobo":-1000}`},
		{"missing income", `{}`},
		{"decimal income", `{"income_kobo":100.50}`},
		{"string income", `{"income_kobo":"60000000"}`},
		{"integer overflow", `{"income_kobo":9223372036854775808}`},
		{"malformed JSON", `{"income_kobo":`},
		{"owner injection", `{
			"income_kobo":60000000,
			"user_id":"another-user"
		}`},
		{"execution injection", `{
			"income_kobo":60000000,
			"execute":true
		}`},
		{"trailing JSON", `{"income_kobo":60000000}{}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(
				"POST",
				"/api/v1/split-rules/preview",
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
