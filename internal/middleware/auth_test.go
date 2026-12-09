package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"paysplit/internal/integrations/supabase"
	"paysplit/internal/services/auth"

	"github.com/gin-gonic/gin"
)

func TestRequireAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name         string
		header       string
		providerCode int
		providerBody string
		expectedCode int
	}{
		{
			name:         "Missing token",
			expectedCode: 401,
		},
		{
			name:         "Malformed authorization header",
			header:       "Invalid token",
			expectedCode: 401,
		},
		{
			name:         "Empty bearer token",
			header:       "Bearer ",
			expectedCode: 401,
		},
		{
			name:         "Invalid access token",
			header:       "Bearer fake-token",
			providerCode: 401,
			expectedCode: 401,
		},
		{
			name:         "Valid authenticated user",
			header:       "Bearer test-token",
			providerCode: 200,
			providerBody: `{
				"id":"test-user",
				"email":"test@example.com",
				"role":"authenticated",
				"email_confirmed_at":"2026-12-09T10:00:00Z",
				"is_anonymous":false
			}`,
			expectedCode: 200,
		},
		{
			name:         "Unverified email",
			header:       "Bearer test-token",
			providerCode: 200,
			providerBody: `{
				"id":"test-user",
				"role":"authenticated",
				"email_confirmed_at":"",
				"is_anonymous":false
			}`,
			expectedCode: 403,
		},
		{
			name:         "Anonymous user",
			header:       "Bearer test-token",
			providerCode: 200,
			providerBody: `{
				"id":"test-user",
				"role":"authenticated",
				"email_confirmed_at":"2026-12-09T10:00:00Z",
				"is_anonymous":true
			}`,
			expectedCode: 403,
		},
		{
			name:         "Provider unavailable",
			header:       "Bearer test-token",
			providerCode: 500,
			expectedCode: 503,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			provider := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if tt.providerCode == 0 {
						t.Error("Unexpected provider request")
						w.WriteHeader(500)
						return
					}

					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tt.providerCode)
					w.Write([]byte(tt.providerBody))
				}),
			)

			defer provider.Close()

			client := supabase.NewClient(
				provider.URL,
				"test-key",
			)

			service := auth.NewService(client)

			router := gin.New()

			router.GET(
				"/protected",
				RequireAuth(service),
				func(c *gin.Context) {
					c.JSON(200, gin.H{"success": true})
				},
			)

			req := httptest.NewRequest(
				http.MethodGet,
				"/protected",
				nil,
			)

			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}

			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, req)

			if recorder.Code != tt.expectedCode {
				t.Errorf(
					"Expected status %d, received %d. Body: %s",
					tt.expectedCode,
					recorder.Code,
					recorder.Body.String(),
				)
			}
		})
	}
}
