package middleware

import (
	"net/http"

	db "paysplit/internal/database/sqlc"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

func EnsureProfile(queries *db.Queries) gin.HandlerFunc {
	return func(c *gin.Context) {

		userID := c.GetString("user_id")

		if userID == "" {
			c.AbortWithStatusJSON(
				http.StatusUnauthorized,
				gin.H{
					"error": "Authentication required",
				},
			)
			return
		}

		var id pgtype.UUID

		if err := id.Scan(userID); err != nil {
			c.AbortWithStatusJSON(
				http.StatusUnauthorized,
				gin.H{
					"error": "Invalid user identity",
				},
			)
			return
		}

		err := queries.EnsureUserProfile(
			c.Request.Context(),
			id,
		)

		if err != nil {
			c.AbortWithStatusJSON(
				http.StatusInternalServerError,
				gin.H{
					"error": "Unable to synchronize user profile",
				},
			)
			return
		}

		profile, err := queries.GetUserByID(
			c.Request.Context(),
			id,
		)

		if err != nil {
			c.AbortWithStatusJSON(
				http.StatusInternalServerError,
				gin.H{
					"error": "Unable to retrieve user profile",
				},
			)
			return
		}

		if profile.AccountStatus != "active" {
			c.AbortWithStatusJSON(
				http.StatusForbidden,
				gin.H{
					"error": "Account is not active",
				},
			)
			return
		}

		c.Set("user_profile", profile)

		c.Next()
	}
}
