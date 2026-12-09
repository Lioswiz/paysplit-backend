package middleware

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"paysplit/internal/integrations/supabase"
	"paysplit/internal/services/auth"

	"github.com/gin-gonic/gin"
)

type AuthenticatedUser struct {
	ID               string `json:"id"`
	Email            string `json:"email"`
	Role             string `json:"role"`
	EmailConfirmedAt string `json:"email_confirmed_at"`
	IsAnonymous      bool   `json:"is_anonymous"`
}

func RequireAuth(service *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {

		c.Header("Cache-Control", "no-store")

		header := c.GetHeader("Authorization")
		parts := strings.Fields(header)

		if len(parts) != 2 ||
			!strings.EqualFold(parts[0], "Bearer") {

			c.AbortWithStatusJSON(
				http.StatusUnauthorized,
				gin.H{
					"error": "Valid Bearer token required",
				},
			)
			return
		}

		token := parts[1]

		result, err := service.GetUser(
			c.Request.Context(),
			token,
		)

		if err != nil {
			var apiErr *supabase.APIError

			if errors.As(err, &apiErr) &&
				(apiErr.StatusCode == 401 ||
					apiErr.StatusCode == 403) {

				c.AbortWithStatusJSON(
					http.StatusUnauthorized,
					gin.H{
						"error": "Invalid or expired access token",
					},
				)
				return
			}

			c.AbortWithStatusJSON(
				http.StatusServiceUnavailable,
				gin.H{
					"error": "Authentication service unavailable",
				},
			)
			return
		}

		var user AuthenticatedUser

		if err := json.Unmarshal(result, &user); err != nil ||
			user.ID == "" {

			c.AbortWithStatusJSON(
				http.StatusUnauthorized,
				gin.H{
					"error": "Unable to verify user identity",
				},
			)
			return
		}

		if user.Role != "authenticated" ||
			user.IsAnonymous ||
			user.EmailConfirmedAt == "" {

			c.AbortWithStatusJSON(
				http.StatusForbidden,
				gin.H{
					"error": "Verified account required",
				},
			)
			return
		}

		c.Set("user_id", user.ID)
		c.Set("user_email", user.Email)
		c.Set("authenticated_user", user)

		c.Next()
	}
}
